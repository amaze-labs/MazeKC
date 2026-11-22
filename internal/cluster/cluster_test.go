// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/version"
	discoveryfake "k8s.io/client-go/discovery/fake"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	clocktesting "k8s.io/utils/clock/testing"

	"github.com/amaze-labs/MazeKC/internal/config"
)

var (
	podsGVR    = schema.GroupVersionResource{Version: "v1", Resource: "pods"}
	widgetsGVR = schema.GroupVersionResource{Group: "example.com", Version: "v1", Resource: "widgets"}
)

// eventually polls cond every 10 ms until it holds or d elapses.
func eventually(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out after %s waiting for %s", d, what)
}

func widget(ns, name string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetAPIVersion("example.com/v1")
	u.SetKind("Widget")
	u.SetNamespace(ns)
	u.SetName(name)
	return u
}

func fakeDiscovery(lists ...*metav1.APIResourceList) *discoveryfake.FakeDiscovery {
	return &discoveryfake.FakeDiscovery{Fake: &k8stesting.Fake{Resources: lists}}
}

func lw(names ...string) []metav1.APIResource {
	out := make([]metav1.APIResource, 0, len(names))
	for _, n := range names {
		out = append(out, metav1.APIResource{Name: n, Namespaced: true, Kind: n, Verbs: metav1.Verbs{"get", "list", "watch"}})
	}
	return out
}

func newWidgetCluster(t *testing.T, objs ...runtime.Object) (*Cluster, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{widgetsGVR: "WidgetList"}, objs...)
	disc := fakeDiscovery(&metav1.APIResourceList{GroupVersion: "example.com/v1", APIResources: lw("widgets")})
	return newClusterForTest("homelab", kubefake.NewClientset(), dyn, disc), dyn
}

// startWidgetCluster is newWidgetCluster with a fake clock, started; it stops
// when the test ends.
func startWidgetCluster(t *testing.T, objs ...runtime.Object) (*Cluster, *dynamicfake.FakeDynamicClient, *clocktesting.FakePassiveClock) {
	t.Helper()
	c, dyn := newWidgetCluster(t, objs...)
	clk := clocktesting.NewFakePassiveClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	c.clock = clk
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	c.Start(ctx)
	return c, dyn, clk
}

func TestBusDropsWhenFull(t *testing.T) {
	b := NewBus()
	sub := b.Subscribe()
	ch, unsubscribe := sub.C, sub.Close
	done := make(chan struct{})
	go func() {
		for i := 0; i < 300; i++ {
			b.Publish(Change{Cluster: "homelab", GVR: podsGVR, Namespace: "photo-ml"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Publish blocked on a full subscriber")
	}
	n := 0
	for len(ch) > 0 {
		<-ch
		n++
	}
	if n != subscriberBuffer {
		t.Fatalf("received %d changes, want %d", n, subscriberBuffer)
	}
	// A dropped change is not covered by the next one (it may be another
	// kind): the subscriber learns that it missed some, once.
	if !sub.Overflowed() {
		t.Fatal("drops not reported")
	}
	if sub.Overflowed() {
		t.Fatal("overflow not cleared once reported")
	}
	b.Publish(Change{Cluster: "homelab", Summary: true})
	if sub.Overflowed() {
		t.Fatal("overflow reported with room in the buffer")
	}
	<-ch
	unsubscribe()
	unsubscribe()                                        // idempotent
	b.Publish(Change{Cluster: "homelab", Summary: true}) // no panic after unsubscribe
	if _, ok := <-ch; ok {
		t.Fatal("channel still open after unsubscribe")
	}
}

func TestTransformDropsManagedFields(t *testing.T) {
	mf := []metav1.ManagedFieldsEntry{{Manager: "kubectl", Operation: metav1.ManagedFieldsOperationApply}}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web-0", ManagedFields: mf}}
	out, err := dropManagedFields(pod)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.(*corev1.Pod).ManagedFields; got != nil {
		t.Fatalf("typed managedFields kept: %v", got)
	}
	u := widget("edge", "w1")
	u.SetManagedFields(mf)
	out, err = dropManagedFields(u)
	if err != nil {
		t.Fatal(err)
	}
	if _, found, _ := unstructured.NestedFieldNoCopy(out.(*unstructured.Unstructured).Object, "metadata", "managedFields"); found {
		t.Fatal("unstructured managedFields kept")
	}
	if out, err := dropManagedFields("not an object"); err != nil || out != "not an object" {
		t.Fatalf("non-object changed: %v %v", out, err)
	}
}

func TestTriageListSetsGVK(t *testing.T) {
	kube := kubefake.NewClientset(
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "trainer-0",
			ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "kubectl", Operation: metav1.ManagedFieldsOperationApply}}}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "edge", Name: "gateway-0"}},
		&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "trainer"}},
	)
	c := newClusterForTest("homelab", kube, dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), fakeDiscovery())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.Start(ctx)
	eventually(t, 5*time.Second, "triage sync", func() bool { return c.Health().Synced })

	objs, live, err := c.List(ctx, podsGVR, "photo-ml")
	if err != nil || !live || len(objs) != 1 {
		t.Fatalf("List = %d objs, live %v, err %v", len(objs), live, err)
	}
	if gvk := objs[0].GetObjectKind().GroupVersionKind(); gvk != (schema.GroupVersionKind{Version: "v1", Kind: "Pod"}) {
		t.Fatalf("gvk = %v", gvk)
	}
	all, _, _ := c.List(ctx, podsGVR, "")
	if len(all) != 2 {
		t.Fatalf("all namespaces: %d pods, want 2", len(all))
	}
	deps, _, err := c.List(ctx, schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}, "photo-ml")
	if err != nil || len(deps) != 1 {
		t.Fatalf("deployments: %d, %v", len(deps), err)
	}
	if gvk := deps[0].GetObjectKind().GroupVersionKind(); gvk.Kind != "Deployment" || gvk.Group != "apps" {
		t.Fatalf("deployment gvk = %v", gvk)
	}
	// The cache itself is untouched: listers still hand out objects without TypeMeta.
	cached, err := c.Triage().Pods().Pods("photo-ml").Get("trainer-0")
	if err != nil {
		t.Fatal(err)
	}
	if cached.Kind != "" || cached.ManagedFields != nil {
		t.Fatalf("cache object mutated or kept managedFields: kind %q", cached.Kind)
	}
	obj, err := c.GetObject(ctx, podsGVR, "edge", "gateway-0")
	if err != nil || obj.GetObjectKind().GroupVersionKind().Kind != "Pod" {
		t.Fatalf("GetObject = %v, %v", obj, err)
	}
	if _, err := c.GetObject(ctx, podsGVR, "edge", "missing"); !apierrors.IsNotFound(err) {
		t.Fatalf("missing pod err = %v, want NotFound", err)
	}
	if !c.IsTriage(podsGVR) || c.IsTriage(widgetsGVR) {
		t.Fatal("IsTriage wrong")
	}
}

func TestOnDemandLeaseReaped(t *testing.T) {
	c, _, clk := startWidgetCluster(t, widget("edge", "w1"), widget("photo-ml", "w2"))
	ctx := context.Background()

	objs, live, err := c.List(ctx, widgetsGVR, "edge")
	if err != nil || !live || len(objs) != 1 || objs[0].(*unstructured.Unstructured).GetName() != "w1" {
		t.Fatalf("List = %v, live %v, err %v", objs, live, err)
	}
	l := c.ondemand.get(widgetsGVR)
	if l == nil {
		t.Fatal("no on-demand informer after List")
	}
	clk.SetTime(clk.Now().Add(LeaseIdle - time.Second))
	c.ondemand.reap()
	if c.ondemand.get(widgetsGVR) == nil {
		t.Fatal("informer reaped before LeaseIdle")
	}
	clk.SetTime(clk.Now().Add(2 * time.Second))
	c.ondemand.reap()
	if c.ondemand.get(widgetsGVR) != nil {
		t.Fatal("informer still leased after LeaseIdle")
	}
	eventually(t, 2*time.Second, "informer stop", l.inf.IsStopped)
}

func TestOnDemandLeaseRenewedByList(t *testing.T) {
	c, _, clk := startWidgetCluster(t, widget("edge", "w1"))
	ctx := context.Background()

	if _, _, err := c.List(ctx, widgetsGVR, ""); err != nil {
		t.Fatal(err)
	}
	clk.SetTime(clk.Now().Add(4 * time.Minute))
	if _, _, err := c.List(ctx, widgetsGVR, "edge"); err != nil {
		t.Fatal(err)
	}
	clk.SetTime(clk.Now().Add(4 * time.Minute)) // 8 min since the first List, 4 since the second
	c.ondemand.reap()
	if c.ondemand.get(widgetsGVR) == nil {
		t.Fatal("List did not renew the lease")
	}
	if _, err := c.GetObject(ctx, widgetsGVR, "edge", "w1"); err != nil {
		t.Fatal(err)
	}
	clk.SetTime(clk.Now().Add(4 * time.Minute))
	c.ondemand.reap()
	if c.ondemand.get(widgetsGVR) == nil {
		t.Fatal("GetObject did not renew the lease")
	}
	clk.SetTime(clk.Now().Add(LeaseIdle + time.Second))
	c.ondemand.reap()
	if c.ondemand.get(widgetsGVR) != nil {
		t.Fatal("idle informer not reaped")
	}
}

func TestKindsCategories(t *testing.T) {
	core := &metav1.APIResourceList{GroupVersion: "v1", APIResources: append(lw("pods", "events", "secrets", "persistentvolumeclaims", "nodes", "componentstatuses"),
		metav1.APIResource{Name: "pods/log", Namespaced: true, Kind: "Pod", Verbs: metav1.Verbs{"get"}},
		metav1.APIResource{Name: "pods/status", Namespaced: true, Kind: "Pod", Verbs: metav1.Verbs{"get", "list", "watch"}},
		metav1.APIResource{Name: "bindings", Namespaced: true, Kind: "Binding", Verbs: metav1.Verbs{"create"}},
		metav1.APIResource{Name: "serviceaccounts", Namespaced: true, Kind: "ServiceAccount", Verbs: metav1.Verbs{"get", "list"}},
	)}
	disc := fakeDiscovery(core,
		&metav1.APIResourceList{GroupVersion: "networking.k8s.io/v1", APIResources: lw("ingresses")},
		&metav1.APIResourceList{GroupVersion: "events.k8s.io/v1", APIResources: lw("events")},
		&metav1.APIResourceList{GroupVersion: "gateway.networking.k8s.io/v1", APIResources: lw("httproutes")},
		&metav1.APIResourceList{GroupVersion: "example.com/v1", APIResources: lw("widgets")},
		&metav1.APIResourceList{GroupVersion: "example.com/v1beta1", APIResources: lw("widgets")},
		&metav1.APIResourceList{GroupVersion: "metrics.k8s.io/v1beta1", APIResources: lw("nodes", "pods")},
	)
	c := newClusterForTest("homelab", kubefake.NewClientset(), dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), disc)
	kinds, err := c.Kinds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Kind{}
	for _, k := range kinds {
		key := k.Group + "/" + k.Resource
		if _, dup := got[key]; dup {
			t.Fatalf("%s listed twice (only the preferred version belongs)", key)
		}
		got[key] = k
	}
	want := map[string]string{
		"/pods": CategoryWorkloads, "networking.k8s.io/ingresses": CategoryNetwork, "/secrets": CategoryConfig,
		"/persistentvolumeclaims": CategoryStorage, "/nodes": CategoryCluster, "example.com/widgets": CategoryCustom,
		"gateway.networking.k8s.io/httproutes": CategoryNetwork,
	}
	for key, cat := range want {
		k, ok := got[key]
		if !ok {
			t.Errorf("%s missing", key)
			continue
		}
		if k.Category != cat {
			t.Errorf("%s category = %q, want %q", key, k.Category, cat)
		}
	}
	if got["example.com/widgets"].Version != "v1" {
		t.Errorf("widgets version = %q, want preferred v1", got["example.com/widgets"].Version)
	}
	for _, key := range []string{"/events", "events.k8s.io/events", "/pods/log", "/pods/status", "/bindings", "/componentstatuses", "/serviceaccounts", "metrics.k8s.io/nodes", "metrics.k8s.io/pods"} {
		if _, ok := got[key]; ok {
			t.Errorf("%s should be excluded", key)
		}
	}
	k, err := c.Resolve(context.Background(), "example.com", "v1", "widgets")
	if err != nil || k.Kind != "widgets" || !k.Namespaced || k.Category != CategoryCustom {
		t.Fatalf("Resolve widgets = %+v, %v", k, err)
	}
	if k, err := c.Resolve(context.Background(), "core", "v1", "pods"); err != nil || k.Category != CategoryWorkloads {
		t.Fatalf("Resolve core/pods = %+v, %v", k, err)
	}
	if _, err := c.Resolve(context.Background(), "example.com", "v1", "gadgets"); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("Resolve unknown err = %v, want ErrUnknownKind", err)
	}
}

func forbidden(resource string) k8stesting.ReactionFunc {
	return func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: resource}, "", errors.New("no access"))
	}
}

func TestForbiddenInformerMarksKind(t *testing.T) {
	t.Run("on-demand", func(t *testing.T) {
		c, dyn, _ := startWidgetCluster(t, widget("edge", "w1"))
		dyn.PrependReactor("list", "widgets", forbidden("widgets"))
		start := time.Now()
		_, _, err := c.List(context.Background(), widgetsGVR, "")
		if !errors.Is(err, ErrForbidden) {
			t.Fatalf("List err = %v, want ErrForbidden", err)
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("forbidden List waited for the sync timeout")
		}
		if !c.Forbidden(widgetsGVR) {
			t.Fatal("Forbidden(widgets) = false")
		}
		if c.ondemand.get(widgetsGVR) != nil {
			t.Fatal("forbidden informer left running")
		}
	})
	t.Run("triage", func(t *testing.T) {
		kube := kubefake.NewClientset()
		kube.PrependReactor("list", "pods", forbidden("pods"))
		c := newClusterForTest("homelab", kube, dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), fakeDiscovery())
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c.Start(ctx)
		eventually(t, 5*time.Second, "Forbidden(pods)", func() bool { return c.Forbidden(podsGVR) })
		if _, _, err := c.List(ctx, podsGVR, ""); !errors.Is(err, ErrForbidden) {
			t.Fatalf("List pods err = %v, want ErrForbidden", err)
		}
		// A forbidden kind does not hold the rest of the triage set hostage.
		eventually(t, 5*time.Second, "synced despite forbidden pods", func() bool { return c.Health().Synced })
	})
}

func TestMetricsAbsent(t *testing.T) {
	c := newClusterForTest("homelab", kubefake.NewClientset(), dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()),
		fakeDiscovery(&metav1.APIResourceList{GroupVersion: "v1", APIResources: lw("pods")}))
	called := false
	c.fetchRaw = func(context.Context, string, url.Values) ([]byte, error) {
		called = true
		return nil, errors.New("unexpected")
	}
	c.pollMetrics(context.Background())
	if c.NodeUsage() != nil {
		t.Fatal("NodeUsage() != nil without metrics.k8s.io")
	}
	if called {
		t.Fatal("metrics fetched although the group is absent")
	}
	u, err := c.PodUsage(context.Background(), "edge", "gateway-0")
	if err != nil || u != nil {
		t.Fatalf("PodUsage = %v, %v; want nil, nil", u, err)
	}
}

func TestMetricsPresent(t *testing.T) {
	c := newClusterForTest("homelab", kubefake.NewClientset(), dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()),
		fakeDiscovery(&metav1.APIResourceList{GroupVersion: "metrics.k8s.io/v1beta1", APIResources: lw("nodes", "pods")}))
	subscription := c.bus.Subscribe()
	sub, unsubscribe := subscription.C, subscription.Close
	defer unsubscribe()
	c.fetchRaw = func(_ context.Context, path string, q url.Values) ([]byte, error) {
		switch {
		case path == "/apis/metrics.k8s.io/v1beta1/nodes" && len(q) == 0:
			return []byte(`{"items":[{"metadata":{"name":"edge-1"},"usage":{"cpu":"250m","memory":"512Mi"}}]}`), nil
		// Pod usage is a list restricted to the name, never a GET of one object.
		case path == "/apis/metrics.k8s.io/v1beta1/namespaces/edge/pods" && q.Get("fieldSelector") == "metadata.name=gateway-0":
			return []byte(`{"items":[{"metadata":{"name":"gateway-0"},"containers":[{"name":"proxy","usage":{"cpu":"1500000n","memory":"64Mi"}}]}]}`), nil
		case path == "/apis/metrics.k8s.io/v1beta1/namespaces/edge/pods":
			return []byte(`{"items":[]}`), nil
		}
		return nil, apierrors.NewNotFound(schema.GroupResource{Resource: "pods"}, path)
	}
	c.pollMetrics(context.Background())
	u := c.NodeUsage()["edge-1"]
	if u.CPU != 0.25 || u.Memory != 512<<20 {
		t.Fatalf("node usage = %+v", u)
	}
	select {
	case ch := <-sub:
		if !ch.Summary || ch.Cluster != "homelab" {
			t.Fatalf("change = %+v, want summary", ch)
		}
	default:
		t.Fatal("no summary change after metrics poll")
	}
	pu, err := c.PodUsage(context.Background(), "edge", "gateway-0")
	if err != nil || len(pu) != 1 || pu[0].Container != "proxy" || pu[0].Memory != 64<<20 {
		t.Fatalf("PodUsage = %+v, %v", pu, err)
	}
	if pu[0].CPU < 0.0014 || pu[0].CPU > 0.0016 {
		t.Fatalf("pod cpu = %v", pu[0].CPU)
	}
	if pu, err := c.PodUsage(context.Background(), "edge", "gone"); err != nil || pu != nil {
		t.Fatalf("PodUsage of a pod without metrics = %v, %v", pu, err)
	}
}

func TestTriageChangesPublished(t *testing.T) {
	kube := kubefake.NewClientset()
	c := newClusterForTest("homelab", kube, dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), fakeDiscovery())
	subscription := c.bus.Subscribe()
	sub, unsubscribe := subscription.C, subscription.Close
	defer unsubscribe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.Start(ctx)
	eventually(t, 5*time.Second, "triage sync", func() bool { return c.Health().Synced })
	if _, err := kube.CoreV1().Pods("photo-ml").Create(ctx, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "trainer-0"}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	var sawPod, sawSummary bool
	deadline := time.After(5 * time.Second)
	for !sawPod || !sawSummary {
		select {
		case ch := <-sub:
			if ch.Summary {
				sawSummary = sawPod // the pod's own summary follows its change
			} else if ch.GVR == podsGVR && ch.Namespace == "photo-ml" && ch.Cluster == "homelab" {
				sawPod = true
			}
		case <-deadline:
			t.Fatalf("pod change %v, summary %v", sawPod, sawSummary)
		}
	}
	// Events change without a summary change.
	ev := &corev1.Event{ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "trainer-0.1"}, Reason: "Pulled"}
	if _, err := kube.CoreV1().Events("photo-ml").Create(ctx, ev, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	eventsGVR := schema.GroupVersionResource{Version: "v1", Resource: "events"}
	var sawEvent bool
	quiet := time.After(5 * time.Second)
	for {
		select {
		case ch := <-sub:
			if ch.Summary {
				t.Fatal("an event change published a summary change")
			}
			if ch.GVR == eventsGVR && ch.Namespace == "photo-ml" && !sawEvent {
				sawEvent = true
				quiet = time.After(200 * time.Millisecond)
			}
		case <-quiet:
			if !sawEvent {
				t.Fatal("no events change published")
			}
			return
		}
	}
}

func TestHealthProbe(t *testing.T) {
	disc := fakeDiscovery()
	disc.FakedServerVersion = &version.Info{GitVersion: "v1.36.3+k3s1"}
	c := newClusterForTest("homelab", kubefake.NewClientset(), dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), disc)
	c.probe()
	h := c.Health()
	if !h.Reachable || h.Version != "v1.36.3+k3s1" || h.Distribution != "k3s" || h.Error != "" || h.LastSeen.IsZero() {
		t.Fatalf("health = %+v", h)
	}
	disc.PrependReactor("get", "version", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New(`Get "https://admin:s3cret@10.42.0.1:6443/version": dial tcp 10.42.0.1:6443: connect: connection refused`)
	})
	c.probe()
	h = c.Health()
	if h.Reachable || h.Error == "" || strings.Contains(h.Error, "s3cret") {
		t.Fatalf("unreachable health = %+v", h)
	}
	if h.Version != "v1.36.3+k3s1" {
		t.Fatal("last known version forgotten")
	}
}

func TestDistribution(t *testing.T) {
	for in, want := range map[string]string{
		"v1.36.3+k3s1":        "k3s",
		"v1.35.2-eks-1a2b3c4": "eks",
		"v1.35.1-gke.1200000": "gke",
		"v1.36.6":             "k8s",
		"":                    "k8s",
	} {
		if got := distribution(in); got != want {
			t.Errorf("distribution(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestShortErrorStripsCredentials(t *testing.T) {
	err := errors.New(`Get "https://admin:s3cret@cluster.example.com/version": EOF`)
	msg := shortError(err)
	if strings.Contains(msg, "s3cret") || strings.Contains(msg, "admin:") {
		t.Fatalf("credentials leaked: %q", msg)
	}
	if shortError(context.DeadlineExceeded) != "timeout" {
		t.Fatalf("deadline = %q", shortError(context.DeadlineExceeded))
	}
	if len(shortError(errors.New(strings.Repeat("x", 1000)))) > 200 {
		t.Fatal("long message not truncated")
	}
}

func TestManagerStartsWithUnreachableCluster(t *testing.T) {
	dir := t.TempDir()
	kc := filepath.Join(dir, "kubeconfig")
	const kubeconfig = `apiVersion: v1
kind: Config
clusters:
- name: edge-pi
  cluster:
    server: https://127.0.0.1:1
    insecure-skip-tls-verify: true
users:
- name: viewer
  user:
    token: invented-token
contexts:
- name: edge-pi-viewer
  context: {cluster: edge-pi, user: viewer}
- name: other
  context: {cluster: edge-pi, user: viewer}
current-context: other
`
	if err := os.WriteFile(kc, []byte(kubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Clusters: []config.ClusterConfig{
		{Name: "edge-pi", Kubeconfig: kc, Context: "edge-pi-viewer", Color: "#7b61ff"},
		{Name: "cloud-arm", Kubeconfig: kc, Color: "#8b93a7"},
	}}
	m, err := NewManager(cfg, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	returned := make(chan struct{})
	go func() { m.Start(ctx); close(returned) }()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("Start blocked on an unreachable cluster")
	}
	cs := m.Clusters()
	if len(cs) != 2 || cs[0].Name() != "edge-pi" || cs[1].Name() != "cloud-arm" {
		t.Fatalf("clusters not in config order")
	}
	cs[1] = nil
	if m.Clusters()[1] == nil {
		t.Fatal("Clusters() exposes the manager's slice")
	}
	cs = m.Clusters()
	if cs[0].Context() != "edge-pi-viewer" || cs[1].Context() != "other" || cs[0].Color() != "#7b61ff" {
		t.Fatalf("context/color: %q %q %q", cs[0].Context(), cs[1].Context(), cs[0].Color())
	}
	c, ok := m.Get("edge-pi")
	if !ok || c != cs[0] {
		t.Fatal("Get(edge-pi) failed")
	}
	if _, ok := m.Get("nope"); ok {
		t.Fatal("Get(nope) succeeded")
	}
	eventually(t, 2*time.Second, "probe error", func() bool { return c.Health().Error != "" })
	h := c.Health()
	if h.Reachable || h.Synced {
		t.Fatalf("health = %+v", h)
	}
	if strings.Contains(h.Error, "invented-token") {
		t.Fatal("token in error")
	}
	if _, _, err := c.List(ctx, widgetsGVR, ""); err == nil {
		t.Fatal("on-demand List on an unreachable cluster succeeded")
	}
}

func TestNewManagerFailsOnBadContext(t *testing.T) {
	dir := t.TempDir()
	kc := filepath.Join(dir, "kubeconfig")
	if err := os.WriteFile(kc, []byte("apiVersion: v1\nkind: Config\nclusters: []\ncontexts: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Clusters: []config.ClusterConfig{{Name: "homelab", Kubeconfig: kc, Context: "missing"}}}
	if _, err := NewManager(cfg, discardLogger()); err == nil {
		t.Fatal("NewManager accepted a missing context")
	}
	cfg.Clusters[0].Kubeconfig = filepath.Join(dir, "absent")
	if _, err := NewManager(cfg, discardLogger()); err == nil {
		t.Fatal("NewManager accepted an unreadable kubeconfig")
	}
}

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

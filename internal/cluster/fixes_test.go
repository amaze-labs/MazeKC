// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	clocktesting "k8s.io/utils/clock/testing"
)

// I1: an existing snapshot is served at once while a slow refresh runs in
// the background, and concurrent callers share one fetch.
func TestDiscoveryStaleWhileRevalidate(t *testing.T) {
	c, _ := newWidgetCluster(t)
	clk := clocktesting.NewFakePassiveClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	c.clock = clk
	disc := c.disc.(interface {
		PrependReactor(verb, resource string, reaction k8stesting.ReactionFunc)
	})
	ctx := context.Background()
	if _, err := c.Kinds(ctx); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var fetches atomic.Int32
	disc.PrependReactor("get", "group", func(k8stesting.Action) (bool, runtime.Object, error) {
		fetches.Add(1)
		<-release
		return false, nil, nil
	})
	clk.SetTime(clk.Now().Add(discoveryTTL + time.Second))
	for i := 0; i < 3; i++ {
		start := time.Now()
		rctx, cancel := context.WithTimeout(ctx, time.Second) // a blocking refresh fails fast
		k, err := c.Resolve(rctx, "example.com", "v1", "widgets")
		cancel()
		if err != nil || k.Resource != "widgets" {
			t.Fatalf("Resolve = %+v, %v", k, err)
		}
		if d := time.Since(start); d > 100*time.Millisecond {
			t.Fatalf("Resolve took %s with a stale snapshot and a slow discovery", d)
		}
	}
	eventually(t, 2*time.Second, "background fetch started", func() bool { return fetches.Load() == 1 })
	close(release)
	eventually(t, 2*time.Second, "background fetch done", func() bool {
		c.kinds.mu.Lock()
		defer c.kinds.mu.Unlock()
		return c.kinds.inflight == nil && c.kinds.fetched.Equal(clk.Now())
	})
	if n := fetches.Load(); n != 1 {
		t.Fatalf("%d fetches, want 1 shared", n)
	}
}

// I1: without a snapshot, a cluster known unreachable answers from the last
// error without fetching.
func TestDiscoveryUnreachableDoesNotFetch(t *testing.T) {
	disc := fakeDiscovery(&metav1.APIResourceList{GroupVersion: "example.com/v1", APIResources: lw("widgets")})
	c := newClusterForTest("homelab", kubefake.NewClientset(), dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), disc)
	disc.PrependReactor("get", "version", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("dial tcp 10.42.0.1:6443: connect: connection refused")
	})
	var fetches atomic.Int32
	disc.PrependReactor("get", "group", func(k8stesting.Action) (bool, runtime.Object, error) {
		fetches.Add(1)
		return false, nil, nil
	})
	c.probe()
	if _, err := c.Kinds(context.Background()); err == nil {
		t.Fatal("Kinds succeeded on an unreachable cluster without a snapshot")
	}
	if _, err := c.Resolve(context.Background(), "core", "v1", "pods"); err != nil {
		t.Fatalf("triage kinds must still resolve: %v", err)
	}
	if n := fetches.Load(); n != 0 {
		t.Fatalf("%d discovery fetches on a known-unreachable cluster", n)
	}
}

// I2: kinds discovery does not know, or knows without the needed verbs, are
// ErrUnknownKind before any request is made.
func TestListRejectsUnlistableKinds(t *testing.T) {
	disc := fakeDiscovery(
		&metav1.APIResourceList{GroupVersion: "v1", APIResources: []metav1.APIResource{
			{Name: "bindings", Namespaced: true, Kind: "Binding", Verbs: metav1.Verbs{"create"}},
		}},
		&metav1.APIResourceList{GroupVersion: "authentication.k8s.io/v1", APIResources: []metav1.APIResource{
			{Name: "tokenreviews", Kind: "TokenReview", Verbs: metav1.Verbs{"create"}},
		}},
		&metav1.APIResourceList{GroupVersion: "example.com/v1", APIResources: []metav1.APIResource{
			{Name: "widgets", Namespaced: true, Kind: "Widget", Verbs: metav1.Verbs{"list", "watch"}},
			{Name: "gizmos", Namespaced: true, Kind: "Gizmo", Verbs: metav1.Verbs{"get"}},
		}},
	)
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{widgetsGVR: "WidgetList"})
	var calls atomic.Int32
	dyn.PrependReactor("*", "*", func(k8stesting.Action) (bool, runtime.Object, error) {
		calls.Add(1)
		return false, nil, nil
	})
	c := newClusterForTest("homelab", kubefake.NewClientset(), dyn, disc)
	ctx := context.Background()
	for _, gvr := range []schema.GroupVersionResource{
		{Version: "v1", Resource: "bindings"},
		{Group: "authentication.k8s.io", Version: "v1", Resource: "tokenreviews"},
		{Group: "example.com", Version: "v1", Resource: "gadgets"},
	} {
		if _, _, err := c.List(ctx, gvr, ""); !errors.Is(err, ErrUnknownKind) {
			t.Errorf("List %s err = %v, want ErrUnknownKind", gvr, err)
		}
	}
	if _, err := c.GetObject(ctx, schema.GroupVersionResource{Group: "authentication.k8s.io", Version: "v1", Resource: "tokenreviews"}, "", "x"); !errors.Is(err, ErrUnknownKind) {
		t.Errorf("GetObject tokenreviews err = %v, want ErrUnknownKind", err)
	}
	// GetObject reads with a list restricted to the name: a kind without
	// the list verb cannot be read, whatever else it allows.
	if _, err := c.GetObject(ctx, schema.GroupVersionResource{Group: "example.com", Version: "v1", Resource: "gizmos"}, "edge", "g1"); !errors.Is(err, ErrUnknownKind) {
		t.Errorf("GetObject gizmos (get only, no list) err = %v, want ErrUnknownKind", err)
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("%d API calls for unlistable kinds", n)
	}
}

// I2: a 404/405 on an on-demand informer is final: List answers at once with
// ErrUnknownKind, drops the informer and expires discovery.
func TestOnDemandGoneIsFinal(t *testing.T) {
	for name, err := range map[string]error{
		"not found":            apierrors.NewNotFound(schema.GroupResource{Group: "example.com", Resource: "widgets"}, ""),
		"method not supported": apierrors.NewMethodNotSupported(schema.GroupResource{Group: "example.com", Resource: "widgets"}, "list"),
	} {
		t.Run(name, func(t *testing.T) {
			c, dyn := newWidgetCluster(t, widget("edge", "w1"))
			// Reactors go in before Start: the fake does not synchronise
			// PrependReactor with the health probe's calls.
			var fetches atomic.Int32
			c.disc.(interface {
				PrependReactor(verb, resource string, reaction k8stesting.ReactionFunc)
			}).PrependReactor("get", "group", func(k8stesting.Action) (bool, runtime.Object, error) {
				fetches.Add(1)
				return false, nil, nil
			})
			c.clock = clocktesting.NewFakePassiveClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c.Start(ctx)
			if _, err := c.Kinds(context.Background()); err != nil {
				t.Fatal(err)
			}
			before := fetches.Load()
			dyn.PrependReactor("list", "widgets", func(k8stesting.Action) (bool, runtime.Object, error) { return true, nil, err })
			start := time.Now()
			_, _, lerr := c.List(context.Background(), widgetsGVR, "")
			if !errors.Is(lerr, ErrUnknownKind) {
				t.Fatalf("List err = %v, want ErrUnknownKind", lerr)
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Fatalf("List waited %s for a gone kind", d)
			}
			if c.ondemand.get(widgetsGVR) != nil {
				t.Fatal("gone informer left running")
			}
			// Discovery was expired: the next use refreshes it (the fake clock
			// has not moved, so nothing else would).
			eventually(t, 2*time.Second, "discovery refresh", func() bool {
				_, _ = c.Kinds(context.Background())
				return fetches.Load() > before
			})
		})
	}
}

// I3: a forbidden on-demand kind is not asked again for forbiddenRetry.
func TestForbiddenBackoff(t *testing.T) {
	c, dyn, clk := startWidgetCluster(t, widget("edge", "w1"))
	var lists atomic.Int32
	dyn.PrependReactor("list", "widgets", func(a k8stesting.Action) (bool, runtime.Object, error) {
		lists.Add(1)
		return forbidden("widgets")(a)
	})
	ctx := context.Background()
	if _, _, err := c.List(ctx, widgetsGVR, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("first List err = %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	n := lists.Load()
	if n == 0 {
		t.Fatal("no LIST issued")
	}
	clk.SetTime(clk.Now().Add(forbiddenRetry - time.Second))
	start := time.Now()
	if _, _, err := c.List(ctx, widgetsGVR, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("List within the backoff err = %v", err)
	}
	if time.Since(start) > 50*time.Millisecond || c.ondemand.get(widgetsGVR) != nil {
		t.Fatal("List within the backoff started an informer")
	}
	time.Sleep(100 * time.Millisecond)
	if got := lists.Load(); got != n {
		t.Fatalf("LIST re-issued within the backoff: %d -> %d", n, got)
	}
	clk.SetTime(clk.Now().Add(2 * time.Second))
	if _, _, err := c.List(ctx, widgetsGVR, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("List after the backoff err = %v", err)
	}
	if got := lists.Load(); got <= n {
		t.Fatal("no re-check after forbiddenRetry")
	}
}

// M1: GetObject drops a forbidden informer instead of renewing it.
func TestGetObjectDropsForbiddenInformer(t *testing.T) {
	c, _, _ := startWidgetCluster(t, widget("edge", "w1"))
	ctx := context.Background()
	if _, _, err := c.List(ctx, widgetsGVR, ""); err != nil {
		t.Fatal(err)
	}
	l := c.ondemand.get(widgetsGVR)
	l.forbidden.Store(true)
	if _, err := c.GetObject(ctx, widgetsGVR, "edge", "w1"); err != nil {
		t.Fatalf("list by name after dropping = %v", err)
	}
	if c.ondemand.get(widgetsGVR) != nil {
		t.Fatal("forbidden informer renewed")
	}
	eventually(t, 2*time.Second, "informer stop", l.inf.IsStopped)
}

type forbiddenLogCounter struct {
	mu sync.Mutex
	n  int
}

func (h *forbiddenLogCounter) Enabled(context.Context, slog.Level) bool { return true }
func (h *forbiddenLogCounter) Handle(_ context.Context, r slog.Record) error {
	if strings.Contains(r.Message, "no access") {
		h.mu.Lock()
		h.n++
		h.mu.Unlock()
	}
	return nil
}
func (h *forbiddenLogCounter) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *forbiddenLogCounter) WithGroup(string) slog.Handler      { return h }
func (h *forbiddenLogCounter) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n
}

// M3: a triage kind that recovers and is refused again is logged again.
func TestTriageForbiddenRelogsAfterRecovery(t *testing.T) {
	c := newClusterForTest("homelab", kubefake.NewClientset(), dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), fakeDiscovery())
	logs := &forbiddenLogCounter{}
	c.log = slog.New(logs)
	rv := "1"
	c.triage.rv = func(schema.GroupVersionResource) string { return rv }
	deny := apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", errors.New("no access"))

	c.triage.onWatchError(podsGVR, deny)
	c.triage.onWatchError(podsGVR, deny)
	if !c.Forbidden(podsGVR) || logs.count() != 1 {
		t.Fatalf("forbidden %v, logged %d times; want true, 1", c.Forbidden(podsGVR), logs.count())
	}
	rv = "2" // a list succeeded
	if c.Forbidden(podsGVR) {
		t.Fatal("still forbidden after recovery")
	}
	c.triage.onWatchError(podsGVR, deny)
	if logs.count() != 2 {
		t.Fatalf("re-forbid after a queried recovery logged %d times, want 2", logs.count())
	}
	rv = "3" // recovered again, nobody asked
	c.triage.onWatchError(podsGVR, deny)
	if logs.count() != 3 {
		t.Fatalf("re-forbid after an unqueried recovery logged %d times, want 3", logs.count())
	}
}

// M4: a forbidden triage kind does not serve a stale cached object.
func TestTriageGetChecksForbiddenFirst(t *testing.T) {
	c := newClusterForTest("homelab", kubefake.NewClientset(), dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), fakeDiscovery())
	c.triage.rv = func(schema.GroupVersionResource) string { return "7" }
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "edge", Name: "gateway-0"}}
	if err := c.triage.informers[podsGVR].GetIndexer().Add(pod); err != nil {
		t.Fatal(err)
	}
	c.triage.onWatchError(podsGVR, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", errors.New("no access")))
	if _, err := c.GetObject(context.Background(), podsGVR, "edge", "gateway-0"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("GetObject err = %v, want ErrForbidden", err)
	}
}

// M6: before Start, List lists directly and starts no informer.
func TestListBeforeStartStartsNoInformer(t *testing.T) {
	c, _ := newWidgetCluster(t, widget("edge", "w1"))
	objs, live, err := c.List(context.Background(), widgetsGVR, "")
	if err != nil || live || len(objs) != 1 {
		t.Fatalf("List = %d objs, live %v, err %v", len(objs), live, err)
	}
	if c.ondemand.get(widgetsGVR) != nil {
		t.Fatal("informer started before Start")
	}
}

// refuseGet makes every get fail as the reader role would: 403.
func refuseGet(f interface {
	PrependReactor(verb, resource string, reaction k8stesting.ReactionFunc)
}) {
	f.PrependReactor("get", "*", func(a k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: a.GetResource().Resource}, "", errors.New("get is not granted"))
	})
}

// I1: the reader role grants list and watch, not get. GetObject reads an
// uncached object with a list restricted to its name, and starts the kind's
// informer so the next read is served from memory.
func TestGetObjectNeedsOnlyList(t *testing.T) {
	c, dyn, _ := startWidgetCluster(t, widget("edge", "w1"), widget("edge", "w2"), widget("lab", "w1"))
	refuseGet(dyn)
	// Keep the informer from syncing until the reads made before the sync
	// are checked: the fake client lists instantly, so the informer could
	// otherwise sync between acquire and the HasSynced check and serve w1
	// from memory.
	hold := make(chan struct{})
	c.ondemand.hold = hold
	var selectors []string
	var mu sync.Mutex
	dyn.PrependReactor("list", "widgets", func(a k8stesting.Action) (bool, runtime.Object, error) {
		mu.Lock()
		selectors = append(selectors, a.(k8stesting.ListAction).GetListRestrictions().Fields.String())
		mu.Unlock()
		return false, nil, nil
	})
	ctx := context.Background()
	obj, err := c.GetObject(ctx, widgetsGVR, "edge", "w1")
	if err != nil {
		t.Fatalf("GetObject without get = %v", err)
	}
	if u := obj.(*unstructured.Unstructured); u.GetNamespace() != "edge" || u.GetName() != "w1" {
		t.Fatalf("GetObject = %s/%s, want edge/w1", u.GetNamespace(), u.GetName())
	}
	if _, err := c.GetObject(ctx, widgetsGVR, "edge", "nope"); !apierrors.IsNotFound(err) {
		t.Fatalf("GetObject of a missing object = %v, want NotFound", err)
	}
	mu.Lock()
	found := slices.Contains(selectors, "metadata.name=w1")
	mu.Unlock()
	if !found {
		t.Fatalf("no list with fieldSelector metadata.name=w1 (saw %q)", selectors)
	}
	if c.ondemand.get(widgetsGVR) == nil {
		t.Fatal("GetObject started no informer")
	}
	close(hold)
	eventually(t, 3*time.Second, "informer sync", func() bool { return c.ondemand.get(widgetsGVR).inf.HasSynced() })
	if _, err := c.GetObject(ctx, widgetsGVR, "lab", "w1"); err != nil {
		t.Fatalf("GetObject from the informer = %v", err)
	}
	for _, a := range dyn.Actions() {
		if a.GetVerb() == "get" {
			t.Fatalf("a get was sent: %v", a)
		}
	}
}

// I1: before the triage set syncs, a triage object is read with a list
// restricted to its name, not a get.
func TestTriageGetBeforeSyncNeedsOnlyList(t *testing.T) {
	pod := &unstructured.Unstructured{}
	pod.SetAPIVersion("v1")
	pod.SetKind("Pod")
	pod.SetNamespace("edge")
	pod.SetName("gateway-0")
	other := pod.DeepCopy()
	other.SetName("gateway-1")
	dyn := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), pod, other)
	refuseGet(dyn)
	c := newClusterForTest("homelab", kubefake.NewClientset(), dyn, fakeDiscovery())
	obj, err := c.GetObject(context.Background(), podsGVR, "edge", "gateway-0")
	if err != nil {
		t.Fatalf("GetObject before sync = %v", err)
	}
	p, ok := obj.(*corev1.Pod)
	if !ok || p.Name != "gateway-0" || p.Kind != "Pod" {
		t.Fatalf("GetObject = %#v, want the typed pod gateway-0", obj)
	}
	if _, err := c.GetObject(context.Background(), podsGVR, "edge", "gone"); !apierrors.IsNotFound(err) {
		t.Fatalf("missing pod = %v, want NotFound", err)
	}
}

func secret(ns, name string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetAPIVersion("v1")
	u.SetKind("Secret")
	u.SetNamespace(ns)
	u.SetName(name)
	return u
}

func startSecretCluster(t *testing.T, objs ...runtime.Object) (*Cluster, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{secretsGVR: "SecretList"}, objs...)
	disc := fakeDiscovery(&metav1.APIResourceList{GroupVersion: "v1", APIResources: lw("secrets")})
	c := newClusterForTest("homelab", kubefake.NewClientset(), dyn, disc)
	c.clock = clocktesting.NewFakePassiveClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	c.Start(ctx)
	return c, dyn
}

// Opening one Secret must not cache every Secret of the cluster: it is read
// with a list restricted to its name and starts no informer.
func TestGetSecretStartsNoInformer(t *testing.T) {
	c, dyn := startSecretCluster(t, secret("edge", "registry-pull"), secret("photo-ml", "api-token"))
	refuseGet(dyn)
	obj, err := c.GetObject(context.Background(), secretsGVR, "edge", "registry-pull")
	if err != nil {
		t.Fatalf("GetObject = %v", err)
	}
	if u := obj.(*unstructured.Unstructured); u.GetNamespace() != "edge" || u.GetName() != "registry-pull" {
		t.Fatalf("GetObject = %s/%s, want edge/registry-pull", u.GetNamespace(), u.GetName())
	}
	if c.ondemand.get(secretsGVR) != nil {
		t.Fatal("GetObject on a Secret started an informer")
	}
	for _, a := range dyn.Actions() {
		if a.GetVerb() == "watch" {
			t.Fatalf("a watch was sent: %v", a)
		}
		if l, ok := a.(k8stesting.ListAction); ok && l.GetListRestrictions().Fields.String() != "metadata.name=registry-pull" {
			t.Fatalf("a list not restricted to the name was sent: %v", a)
		}
	}
}

// With the Secrets list open (its informer synced), a Secret is read from
// that cache, without renewing its lease.
func TestGetSecretUsesListInformer(t *testing.T) {
	c, dyn := startSecretCluster(t, secret("edge", "registry-pull"))
	ctx := context.Background()
	if _, live, err := c.List(ctx, secretsGVR, ""); err != nil || !live {
		t.Fatalf("List = live %v, err %v", live, err)
	}
	l := c.ondemand.get(secretsGVR)
	c.clock.(*clocktesting.FakePassiveClock).SetTime(c.clock.Now().Add(time.Minute))
	dyn.ClearActions()
	if _, err := c.GetObject(ctx, secretsGVR, "edge", "registry-pull"); err != nil {
		t.Fatalf("GetObject = %v", err)
	}
	if n := len(dyn.Actions()); n != 0 {
		t.Fatalf("GetObject sent %d requests with a synced informer", n)
	}
	c.ondemand.mu.Lock()
	used := l.lastUsed
	c.ondemand.mu.Unlock()
	if used.Equal(c.clock.Now()) {
		t.Fatal("GetObject on a Secret renewed the list's lease")
	}
}

// waitChanges reads sub until every wanted change has been seen, or fails
// after d. Other changes are ignored.
func waitChanges(t *testing.T, sub <-chan Change, d time.Duration, want ...Change) {
	t.Helper()
	missing := map[Change]bool{}
	for _, w := range want {
		missing[w] = true
	}
	deadline := time.After(d)
	for len(missing) > 0 {
		select {
		case ch := <-sub:
			delete(missing, ch)
		case <-deadline:
			t.Fatalf("changes never published: %v", missing)
		}
	}
}

// A list served while an on-demand informer syncs is not live: the first
// sync is announced for every namespace of the kind, so the PWA refetches.
func TestOnDemandSyncAnnounced(t *testing.T) {
	c, _, _ := startWidgetCluster(t, widget("edge", "w1"))
	sub, unsubscribe := c.bus.Subscribe()
	defer unsubscribe()
	if _, _, err := c.List(context.Background(), widgetsGVR, "edge"); err != nil {
		t.Fatal(err)
	}
	waitChanges(t, sub, 5*time.Second, Change{Cluster: "homelab", GVR: widgetsGVR})
}

// The triage set's first sync is announced per kind (for the lists), not
// only as a summary change.
func TestTriageSyncAnnouncedPerKind(t *testing.T) {
	c := newClusterForTest("homelab", kubefake.NewClientset(), dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), fakeDiscovery())
	sub, unsubscribe := c.bus.Subscribe()
	defer unsubscribe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.Start(ctx)
	want := []Change{{Cluster: "homelab", Summary: true}}
	for _, k := range triageKinds {
		want = append(want, Change{Cluster: "homelab", GVR: k.gvr})
	}
	waitChanges(t, sub, 5*time.Second, want...)
}

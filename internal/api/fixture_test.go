// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/version"
	discoveryfake "k8s.io/client-go/discovery/fake"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/kubernetes/scheme"
	k8stesting "k8s.io/client-go/testing"

	"github.com/amaze-labs/KubeMaze/internal/cluster"
	"github.com/amaze-labs/KubeMaze/internal/config"
)

// The test data below is invented.

const testSecretValue = "s3cr3t-value" // 12 bytes

type fakes struct {
	kube *kubefake.Clientset
	dyn  *dynamicfake.FakeDynamicClient
	disc *discoveryfake.FakeDiscovery
}

func verbs(names ...string) []metav1.APIResource {
	out := make([]metav1.APIResource, 0, len(names))
	for _, n := range names {
		namespaced := true
		switch n {
		case "nodes", "namespaces", "persistentvolumes":
			namespaced = false
		}
		out = append(out, metav1.APIResource{Name: n, Namespaced: namespaced, Kind: kindOfResource[n],
			Verbs: metav1.Verbs{"get", "list", "watch"}})
	}
	return out
}

var kindOfResource = map[string]string{
	"pods": "Pod", "nodes": "Node", "namespaces": "Namespace", "events": "Event", "services": "Service",
	"secrets": "Secret", "configmaps": "ConfigMap", "persistentvolumeclaims": "PersistentVolumeClaim",
	"persistentvolumes": "PersistentVolume", "deployments": "Deployment", "replicasets": "ReplicaSet",
	"statefulsets": "StatefulSet", "daemonsets": "DaemonSet", "jobs": "Job", "cronjobs": "CronJob",
	"widgets": "Widget",
}

func newDiscovery() *discoveryfake.FakeDiscovery {
	return &discoveryfake.FakeDiscovery{
		Fake: &k8stesting.Fake{Resources: []*metav1.APIResourceList{
			{GroupVersion: "v1", APIResources: verbs("pods", "nodes", "namespaces", "events", "services",
				"secrets", "configmaps", "persistentvolumeclaims", "persistentvolumes")},
			{GroupVersion: "apps/v1", APIResources: verbs("deployments", "replicasets", "statefulsets", "daemonsets")},
			{GroupVersion: "batch/v1", APIResources: verbs("jobs", "cronjobs")},
			{GroupVersion: "example.com/v1", APIResources: verbs("widgets")},
		}},
		FakedServerVersion: &version.Info{GitVersion: "v1.36.3+k3s1"},
	}
}

func ago(d time.Duration) metav1.Time {
	return metav1.NewTime(time.Now().Add(-d).Truncate(time.Second))
}

func cpuMem(cpu, mem string) corev1.ResourceList {
	return corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu), corev1.ResourceMemory: resource.MustParse(mem)}
}

func node(name string, pressure bool) *corev1.Node {
	n := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name, UID: types.UID("uid-" + name), CreationTimestamp: ago(30 * 24 * time.Hour),
			Labels: map[string]string{"node-role.kubernetes.io/worker": ""}},
		Status: corev1.NodeStatus{
			Allocatable: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("4"),
				corev1.ResourceMemory: resource.MustParse("8Gi"), corev1.ResourcePods: resource.MustParse("110"),
				"nvidia.com/gpu": resource.MustParse("1")},
			Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue, LastTransitionTime: ago(time.Hour)}},
			NodeInfo:   corev1.NodeSystemInfo{KubeletVersion: "v1.36.3+k3s1", Architecture: "arm64"},
		},
	}
	if pressure {
		n.Status.Conditions = append(n.Status.Conditions, corev1.NodeCondition{Type: corev1.NodeDiskPressure,
			Status: corev1.ConditionTrue, Reason: "KubeletHasDiskPressure", LastTransitionTime: ago(20 * time.Minute)})
	}
	return n
}

func crashPod() *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "trainer-7d9f-abcde", UID: "uid-trainer-pod",
			CreationTimestamp: ago(time.Hour), Labels: map[string]string{"app": "trainer"},
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "trainer-7d9f",
				UID: "uid-trainer-rs", Controller: new(true)}}},
		Spec: corev1.PodSpec{
			NodeName: "worker-01",
			Containers: []corev1.Container{{Name: "trainer", Image: "registry.example.com/photo-ml/trainer:1.4",
				Resources: corev1.ResourceRequirements{Requests: cpuMem("500m", "1Gi")},
				EnvFrom:   []corev1.EnvFromSource{{ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "trainer-env"}}}}}},
			Volumes: []corev1.Volume{
				{Name: "data", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "datasets"}}},
				{Name: "token", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "trainer-token"}}},
			},
		},
		Status: corev1.PodStatus{
			Phase: corev1.PodRunning, StartTime: new(ago(time.Hour)),
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionFalse, LastTransitionTime: ago(2 * time.Minute)}},
			ContainerStatuses: []corev1.ContainerStatus{{Name: "trainer", RestartCount: 14,
				State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff", Message: "back-off 5m0s"}}}},
		},
	}
}

func pendingPod() *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "indexer-0", UID: "uid-indexer", CreationTimestamp: ago(10 * time.Minute)},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "indexer", Image: "registry.example.com/indexer:2"}}},
		Status: corev1.PodStatus{Phase: corev1.PodPending, Conditions: []corev1.PodCondition{{Type: corev1.PodScheduled,
			Status: corev1.ConditionFalse, Reason: "Unschedulable", Message: "0/1 nodes are available", LastTransitionTime: ago(10 * time.Minute)}}},
	}
}

func runningPod() *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "web-0", UID: "uid-web", CreationTimestamp: ago(2 * time.Hour),
			Labels: map[string]string{"app": "web"}},
		Spec: corev1.PodSpec{NodeName: "worker-01", Containers: []corev1.Container{{Name: "web", Image: "registry.example.com/web:3",
			Resources: corev1.ResourceRequirements{Requests: cpuMem("250m", "256Mi")}}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning,
			Conditions:        []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
			ContainerStatuses: []corev1.ContainerStatus{{Name: "web", Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}}},
	}
}

func unavailableDeployment() *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "trainer", UID: "uid-trainer-deploy", CreationTimestamp: ago(48 * time.Hour)},
		Spec: appsv1.DeploymentSpec{Replicas: new(int32(1)),
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "trainer"}}},
		Status: appsv1.DeploymentStatus{Replicas: 1, UnavailableReplicas: 1, Conditions: []appsv1.DeploymentCondition{
			{Type: appsv1.DeploymentAvailable, Status: corev1.ConditionFalse, Reason: "MinimumReplicasUnavailable", LastTransitionTime: ago(time.Hour)},
			{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionFalse, Reason: "ProgressDeadlineExceeded", LastTransitionTime: ago(time.Hour)},
		}},
	}
}

func event(name, typ, reason string, obj corev1.ObjectReference, last time.Duration) *corev1.Event {
	return &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Namespace: "photo-ml", Name: name, CreationTimestamp: ago(last)},
		InvolvedObject: obj, Type: typ, Reason: reason, Message: reason + " happened", Count: 3,
		FirstTimestamp: ago(last + time.Minute), LastTimestamp: ago(last),
	}
}

var trainerRef = corev1.ObjectReference{Kind: "Pod", APIVersion: "v1", Namespace: "photo-ml", Name: "trainer-7d9f-abcde", UID: "uid-trainer-pod"}

// seedKube is the triage set of the "homelab" cluster.
func seedKube() []runtime.Object {
	return []runtime.Object{
		node("worker-01", true),
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "photo-ml", CreationTimestamp: ago(time.Hour)}, Status: corev1.NamespaceStatus{Phase: corev1.NamespaceActive}},
		crashPod(), pendingPod(), runningPod(), unavailableDeployment(),
		event("ev-backoff", "Warning", "BackOff", trainerRef, 2*time.Minute),
		event("ev-sched", "Warning", "FailedScheduling", corev1.ObjectReference{Kind: "Pod", APIVersion: "v1", Namespace: "photo-ml", Name: "indexer-0"}, 10*time.Minute),
		event("ev-pulled", "Normal", "Pulled", trainerRef, time.Minute),
		event("ev-old", "Warning", "BackOff", trainerRef, 3*time.Hour),
	}
}

// seedDynamic holds the on-demand kinds of the "homelab" cluster.
func seedDynamic() []runtime.Object {
	return []runtime.Object{
		&appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "trainer-7d9f", UID: "uid-trainer-rs", CreationTimestamp: ago(time.Hour),
				OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment", Name: "trainer",
					UID: "uid-trainer-deploy", Controller: new(true)}}},
			Spec: appsv1.ReplicaSetSpec{Replicas: new(int32(1))},
		},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "trainer", CreationTimestamp: ago(time.Hour)},
			Spec:       corev1.ServiceSpec{Type: corev1.ServiceTypeClusterIP, ClusterIP: "10.43.0.12", Selector: map[string]string{"app": "trainer"}},
		},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "web", CreationTimestamp: ago(time.Hour)},
			Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "web"}},
		},
		&corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "trainer-token", CreationTimestamp: ago(time.Hour),
				Annotations: map[string]string{
					"kubectl.kubernetes.io/last-applied-configuration": `{"data":{"token":"` + base64.StdEncoding.EncodeToString([]byte(testSecretValue)) + `"}}`,
					"team": "photo-ml",
				},
				ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "kubectl"}}},
			Type: corev1.SecretTypeOpaque,
			Data: map[string][]byte{"token": []byte(testSecretValue), "ca.crt": []byte("abc")},
		},
	}
}

type fixture struct {
	reveal bool
	prep   func(f fakes)    // runs before Start (fake reactors are not synchronised)
	kube   []runtime.Object // defaults to seedKube()
	dyn    []runtime.Object // defaults to seedDynamic()
	extra  []*cluster.Cluster
	noWait bool // do not wait for the triage sync
}

func newCluster(t *testing.T, name string, kubeObjs, dynObjs []runtime.Object, prep func(fakes)) *cluster.Cluster {
	t.Helper()
	f := fakes{
		kube: kubefake.NewClientset(kubeObjs...),
		dyn:  dynamicfake.NewSimpleDynamicClient(scheme.Scheme, dynObjs...),
		disc: newDiscovery(),
	}
	if prep != nil {
		prep(f)
	}
	return cluster.NewForTest(name, "#4f8cff", f.kube, f.dyn, f.disc)
}

// start builds a started API over a "homelab" cluster (plus fx.extra) and
// waits for every cluster's triage set to sync.
func (fx fixture) start(t *testing.T) (*API, *cluster.Manager) {
	t.Helper()
	kubeObjs, dynObjs := fx.kube, fx.dyn
	if kubeObjs == nil {
		kubeObjs = seedKube()
	}
	if dynObjs == nil {
		dynObjs = seedDynamic()
	}
	clusters := append([]*cluster.Cluster{newCluster(t, "homelab", kubeObjs, dynObjs, fx.prep)}, fx.extra...)
	m := cluster.NewManagerForTest(clusters...)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.Start(ctx)
	if !fx.noWait {
		for _, c := range m.Clusters() {
			waitFor(t, 3*time.Second, c.Name()+" synced", func() bool { return c.Health().Synced })
		}
	}
	a := newAPI(m, config.SecretsConfig{RevealValues: fx.reveal}, slog.New(slog.DiscardHandler))
	return a, m
}

func waitFor(t *testing.T, d time.Duration, what string, cond func() bool) {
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

// get serves path through h and decodes the JSON body into out (if not nil).
func get(t *testing.T, h http.Handler, path string, wantCode int, out any) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != wantCode {
		t.Fatalf("GET %s = %d, want %d; body %s", path, rec.Code, wantCode, rec.Body.String())
	}
	if out != nil {
		body, _ := io.ReadAll(rec.Body)
		if err := json.Unmarshal(body, out); err != nil {
			t.Fatalf("GET %s: decode %s: %v", path, body, err)
		}
	}
	return rec
}

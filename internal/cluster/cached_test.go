// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
)

func TestCachedCount(t *testing.T) {
	kube := kubefake.NewClientset(
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "trainer-0"}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "edge", Name: "relay-0"}},
	)
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{widgetsGVR: "WidgetList"}, widget("edge", "w1"))
	disc := fakeDiscovery(&metav1.APIResourceList{GroupVersion: "example.com/v1", APIResources: lw("widgets")})
	c := NewForTest("homelab", "#123456", kube, dyn, disc)
	if c.Color() != "#123456" {
		t.Fatalf("color = %q", c.Color())
	}
	if _, ok := c.CachedCount(podsGVR); ok {
		t.Fatal("pods counted before the cache synced")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.Start(ctx)
	eventually(t, 2*time.Second, "pods synced", func() bool {
		n, ok := c.CachedCount(podsGVR)
		return ok && n == 2
	})
	if _, ok := c.CachedCount(widgetsGVR); ok {
		t.Fatal("on-demand kind counted without an informer")
	}
	if _, _, err := c.List(ctx, widgetsGVR, ""); err != nil {
		t.Fatal(err)
	}
	if n, ok := c.CachedCount(widgetsGVR); !ok || n != 1 {
		t.Fatalf("widgets = %d, %v; want 1, true", n, ok)
	}
}

func TestNewManagerForTestSharesBus(t *testing.T) {
	a := NewForTest("homelab", "", kubefake.NewClientset(), nil, fakeDiscovery())
	b := NewForTest("edge-pi", "", kubefake.NewClientset(), nil, fakeDiscovery())
	m := NewManagerForTest(a, b)
	ch, unsub := m.Bus().Subscribe()
	defer unsub()
	b.publishSummary()
	select {
	case got := <-ch:
		if got.Cluster != "edge-pi" || !got.Summary {
			t.Fatalf("got %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("no change on the manager bus")
	}
	if c, ok := m.Get("homelab"); !ok || c != a {
		t.Fatal("Get(homelab) failed")
	}
}

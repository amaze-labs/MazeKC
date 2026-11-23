// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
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
	if _, ok := c.CachedCount(podsGVR, ""); ok {
		t.Fatal("pods counted before the cache synced")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.Start(ctx)
	eventually(t, 2*time.Second, "pods synced", func() bool {
		n, ok := c.CachedCount(podsGVR, "")
		return ok && n == 2
	})
	if n, ok := c.CachedCount(podsGVR, "edge"); !ok || n != 1 {
		t.Fatalf("pods in edge = %d, %v; want 1, true", n, ok)
	}
	if n, ok := c.CachedCount(podsGVR, "nowhere"); !ok || n != 0 {
		t.Fatalf("pods in nowhere = %d, %v; want 0, true", n, ok)
	}
	if _, ok := c.CachedCount(widgetsGVR, ""); ok {
		t.Fatal("on-demand kind counted without an informer")
	}
	if _, _, err := c.List(ctx, widgetsGVR, ""); err != nil {
		t.Fatal(err)
	}
	if n, ok := c.CachedCount(widgetsGVR, "edge"); !ok || n != 1 {
		t.Fatalf("widgets = %d, %v; want 1, true", n, ok)
	}
}

func TestNewManagerForTestSharesBus(t *testing.T) {
	a := NewForTest("homelab", "", kubefake.NewClientset(), nil, fakeDiscovery())
	b := NewForTest("edge-pi", "", kubefake.NewClientset(), nil, fakeDiscovery())
	m := NewManagerForTest(a, b)
	sub := m.Bus().Subscribe()
	defer sub.Close()
	ch := sub.C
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

// slowCluster serves widgets; with stall, the first list (the informer's,
// which starts well before any fallback) fails, so the informer does not
// sync before its retry (the reflector backs off for about a second) while a
// direct list in between answers. (A reactor cannot block: the fake holds
// its lock while reactors run.)
func slowCluster(t *testing.T, stall bool) (*Cluster, context.Context) {
	t.Helper()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{widgetsGVR: "WidgetList"}, widget("edge", "w1"))
	if stall {
		var calls atomic.Int32
		dyn.PrependReactor("list", "widgets", func(k8stesting.Action) (bool, runtime.Object, error) {
			if calls.Add(1) == 1 {
				return true, nil, errors.New("informer list failed")
			}
			return false, nil, nil
		})
	}
	disc := fakeDiscovery(&metav1.APIResourceList{GroupVersion: "example.com/v1", APIResources: lw("widgets")})
	c := NewForTest("homelab", "", kubefake.NewClientset(), dyn, disc)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	c.Start(ctx)
	return c, ctx
}

func TestOnDemandListFallsBackWithinDeadline(t *testing.T) {
	t.Run("deadline leaves little room: direct list at once", func(t *testing.T) {
		c, base := slowCluster(t, false)
		ctx, cancel := context.WithTimeout(base, 3*time.Second) // under syncReserve
		defer cancel()
		start := time.Now()
		objs, live, err := c.List(ctx, widgetsGVR, "")
		if err != nil || live || len(objs) != 1 {
			t.Fatalf("List = %d objects, live %v, err %v", len(objs), live, err)
		}
		if d := time.Since(start); d > time.Second {
			t.Fatalf("took %s, want an immediate direct list", d)
		}
	})
	t.Run("10 s request: data before the deadline", func(t *testing.T) {
		old := syncWait
		syncWait = 100 * time.Millisecond // stands for 6 s
		t.Cleanup(func() { syncWait = old })
		c, base := slowCluster(t, true)
		ctx, cancel := context.WithTimeout(base, 10*time.Second)
		defer cancel()
		start := time.Now()
		objs, live, err := c.List(ctx, widgetsGVR, "edge")
		if err != nil || live || len(objs) != 1 {
			t.Fatalf("List = %d objects, live %v, err %v", len(objs), live, err)
		}
		if d := time.Since(start); d < 80*time.Millisecond || d > 600*time.Millisecond {
			t.Fatalf("took %s, want about syncWait", d)
		}
	})
	t.Run("budget", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if b := syncBudget(ctx); b > syncWait || b < syncWait-time.Second {
			t.Fatalf("budget with a 10 s deadline = %s", b)
		}
		if b := syncBudget(context.Background()); b != syncWait {
			t.Fatalf("budget without deadline = %s", b)
		}
	})
}

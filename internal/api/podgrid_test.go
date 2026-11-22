// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"errors"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	k8stesting "k8s.io/client-go/testing"
)

// The test data below is invented.

type jsonCells struct {
	Bad      int `json:"bad"`
	Warn     int `json:"warn"`
	Progress int `json:"progress"`
	OK       int `json:"ok"`
	Done     int `json:"done"`
	Unknown  int `json:"unknown"`
}

type jsonPodGrid struct {
	Cluster   string    `json:"cluster"`
	Reachable bool      `json:"reachable"`
	Synced    bool      `json:"synced"`
	LastSeen  string    `json:"lastSeen"`
	Error     string    `json:"error"`
	Counts    jsonCells `json:"counts"`
	Nodes     []struct {
		Name   string     `json:"name"`
		Status jsonStatus `json:"status"`
		Counts jsonCells  `json:"counts"`
	} `json:"nodes"`
	Unscheduled *jsonCells `json:"unscheduled"`
	Namespaces  []struct {
		Name   string    `json:"name"`
		Counts jsonCells `json:"counts"`
	} `json:"namespaces"`
}

func podGridOf(t *testing.T, fx fixture) jsonPodGrid {
	t.Helper()
	a, _ := fx.start(t)
	var body struct {
		Clusters []jsonPodGrid `json:"clusters"`
	}
	get(t, a, "/api/podgrid", 200, &body)
	if len(body.Clusters) != 1 {
		t.Fatalf("clusters = %d", len(body.Clusters))
	}
	return body.Clusters[0]
}

func podOn(name, nodeName string) *corev1.Pod {
	p := runningPod()
	p.Name, p.UID, p.Spec.NodeName = name, types.UID("uid-"+name), nodeName
	return p
}

func notReady(n *corev1.Node) *corev1.Node {
	n.Status.Conditions[0].Status = corev1.ConditionFalse
	n.Status.Conditions[0].Reason = "KubeletNotReady"
	return n
}

func TestPodGrid(t *testing.T) {
	g := podGridOf(t, fixture{kube: append(seedKube(), node("worker-02", false))})
	if g.Cluster != "homelab" || !g.Reachable || !g.Synced {
		t.Fatalf("header = %+v", g)
	}
	if g.Counts != (jsonCells{Bad: 1, Warn: 1, OK: 1}) {
		t.Fatalf("counts = %+v", g.Counts)
	}
	if len(g.Nodes) != 2 {
		t.Fatalf("nodes = %+v", g.Nodes)
	}
	w1, w2 := g.Nodes[0], g.Nodes[1]
	if w1.Name != "worker-01" || w1.Status.State != "warn" || w1.Status.Label != "DiskPressure" || w1.Counts != (jsonCells{Bad: 1, OK: 1}) {
		t.Fatalf("worker-01 = %+v", w1)
	}
	// A node without pods is still a row: an empty node is worth seeing.
	if w2.Name != "worker-02" || w2.Status.State != "ok" || w2.Counts != (jsonCells{}) {
		t.Fatalf("worker-02 = %+v", w2)
	}
	if g.Unscheduled == nil || *g.Unscheduled != (jsonCells{Warn: 1}) {
		t.Fatalf("unscheduled = %+v", g.Unscheduled)
	}
	if len(g.Namespaces) != 1 || g.Namespaces[0].Name != "photo-ml" || g.Namespaces[0].Counts != (jsonCells{Bad: 1, Warn: 1, OK: 1}) {
		t.Fatalf("namespaces = %+v", g.Namespaces)
	}
}

func TestPodGridNoUnscheduled(t *testing.T) {
	g := podGridOf(t, fixture{kube: []runtime.Object{node("worker-01", false), podOn("web-0", "worker-01")}})
	if g.Unscheduled != nil {
		t.Fatalf("unscheduled = %+v, want null", g.Unscheduled)
	}
}

func TestPodGridUnknownNode(t *testing.T) {
	g := podGridOf(t, fixture{kube: []runtime.Object{node("worker-01", false), podOn("web-0", "worker-01"), podOn("web-1", "gone-01")}})
	if len(g.Nodes) != 2 {
		t.Fatalf("nodes = %+v", g.Nodes)
	}
	gone := g.Nodes[0]
	if gone.Name != "gone-01" || gone.Status.State != "unknown" || gone.Counts != (jsonCells{OK: 1}) {
		t.Fatalf("gone-01 = %+v (nodes %+v)", gone, g.Nodes)
	}
}

func TestPodGridNodeRankedByOwnState(t *testing.T) {
	g := podGridOf(t, fixture{kube: []runtime.Object{
		node("worker-03", false), notReady(node("worker-09", false)),
		podOn("web-0", "worker-03"), podOn("web-1", "worker-09"),
	}})
	if len(g.Nodes) != 2 || g.Nodes[0].Name != "worker-09" || g.Nodes[0].Status.State != "bad" {
		t.Fatalf("nodes = %+v", g.Nodes)
	}
}

func TestPodGridUnreachable(t *testing.T) {
	down := fixture{prep: func(f fakes) {
		f.disc.PrependReactor("get", "version", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("dial tcp 10.42.0.1:6443: connect: connection refused")
		})
	}}
	a, m := down.start(t)
	c, _ := m.Get("homelab")
	waitFor(t, 2*time.Second, "probe failure", func() bool { return c.Health().Error != "" })
	var body struct {
		Clusters []jsonPodGrid `json:"clusters"`
	}
	get(t, a, "/api/podgrid", 200, &body)
	g := body.Clusters[0]
	if g.Reachable || g.Error == "" {
		t.Fatalf("reachable = %v, error = %q", g.Reachable, g.Error)
	}
	// Last known counts from the caches.
	if g.Counts != (jsonCells{Bad: 1, Warn: 1, OK: 1}) {
		t.Fatalf("counts = %+v", g.Counts)
	}
}

func TestListPodsByNode(t *testing.T) {
	a, _ := fixture{}.start(t)
	type list struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
		Total int `json:"total"`
	}
	var on list
	get(t, a, "/api/clusters/homelab/r/core/v1/pods?node=worker-01", 200, &on)
	if on.Total != 2 || len(on.Items) != 2 {
		t.Fatalf("node=worker-01: %+v", on)
	}
	var none list
	get(t, a, "/api/clusters/homelab/r/core/v1/pods?node=_", 200, &none)
	if none.Total != 1 || none.Items[0].Name != "indexer-0" {
		t.Fatalf("node=_: %+v", none)
	}
	get(t, a, "/api/clusters/homelab/r/core/v1/pods?node=Bad_Name", 400, nil)
	get(t, a, "/api/clusters/homelab/r/core/v1/services?node=worker-01", 400, nil)
}

func TestPodGridNeverSynced(t *testing.T) {
	// The pod list always fails: the triage set never syncs.
	fx := fixture{noWait: true, prep: func(f fakes) {
		f.kube.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("pods is forbidden")
		})
	}}
	a, _ := fx.start(t)
	var body struct {
		Clusters []jsonPodGrid `json:"clusters"`
	}
	get(t, a, "/api/podgrid", 200, &body)
	g := body.Clusters[0]
	if g.Synced || g.Counts != (jsonCells{}) || g.Unscheduled != nil || len(g.Namespaces) != 0 {
		t.Fatalf("never-synced grid = %+v", g)
	}
	if g.Nodes == nil || g.Namespaces == nil {
		t.Fatalf("nodes/namespaces must be [] not null: %+v", g)
	}
}

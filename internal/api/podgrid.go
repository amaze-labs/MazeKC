// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"net/http"
	"sort"
	"time"

	"k8s.io/apimachinery/pkg/labels"

	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/status"
)

// CellCounts counts pods by display state: one grid square each.
type CellCounts struct {
	Bad      int `json:"bad"`
	Warn     int `json:"warn"`
	Progress int `json:"progress"`
	OK       int `json:"ok"`
	Done     int `json:"done"`
	Unknown  int `json:"unknown"`
}

func (c *CellCounts) add(s status.State) {
	switch s {
	case status.Bad:
		c.Bad++
	case status.Warn:
		c.Warn++
	case status.Progress:
		c.Progress++
	case status.OK:
		c.OK++
	case status.Done:
		c.Done++
	default:
		c.Unknown++
	}
}

// worst is the rank (status.Rank) of the worst state counted; an empty
// count ranks after every state.
func (c CellCounts) worst() int {
	for _, s := range []struct {
		n  int
		st status.State
	}{{c.Bad, status.Bad}, {c.Warn, status.Warn}, {c.Progress, status.Progress}, {c.Unknown, status.Unknown}, {c.OK, status.OK}, {c.Done, status.Done}} {
		if s.n > 0 {
			return status.Rank(s.st)
		}
	}
	return status.Rank("")
}

// PodGridNode is one node row of the grid: the node's own status and its pods.
type PodGridNode struct {
	Name   string        `json:"name"`
	Status status.Status `json:"status"`
	Counts CellCounts    `json:"counts"`
}

// PodGridGroup is one namespace row of the grid.
type PodGridGroup struct {
	Name   string     `json:"name"`
	Counts CellCounts `json:"counts"`
}

// PodGrid is one cluster of the pod grid: counts only, never a pod, so the
// response grows with nodes and namespaces, not with pods.
type PodGrid struct {
	Cluster     string         `json:"cluster"`
	Reachable   bool           `json:"reachable"`
	Synced      bool           `json:"synced"`
	LastSeen    string         `json:"lastSeen,omitempty"`
	Error       string         `json:"error,omitempty"`
	Counts      CellCounts     `json:"counts"`
	Nodes       []PodGridNode  `json:"nodes"`
	Unscheduled *CellCounts    `json:"unscheduled"`
	Namespaces  []PodGridGroup `json:"namespaces"`
}

// handlePodGrid: GET /api/podgrid, in configuration order.
func (a *API) handlePodGrid(w http.ResponseWriter, r *http.Request) {
	now := a.now()
	out := perCluster(a.m.Clusters(), func(c *cluster.Cluster) PodGrid { return podGrid(c, now) })
	writeJSON(w, http.StatusOK, map[string]any{"clusters": out})
}

// podGrid counts c's pods by state, per node and per namespace, from the
// triage caches: it never contacts the API server. Rows come worst first: a
// node by the worse of its own state and its pods', a namespace by its pods'.
// A pod on a node missing from the cache keeps that node's name, as a row of
// unknown status.
func podGrid(c *cluster.Cluster, now time.Time) PodGrid {
	h := c.Health()
	g := PodGrid{
		Cluster: c.Name(), Reachable: h.Reachable, Synced: h.Synced, LastSeen: rfc3339(h.LastSeen), Error: h.Error,
		Nodes: []PodGridNode{}, Namespaces: []PodGridGroup{},
	}
	t := c.Triage()
	nodes, _ := t.Nodes().List(labels.Everything())
	pods, _ := t.Pods().List(labels.Everything())

	byNode := map[string]*PodGridNode{}
	for _, n := range nodes {
		byNode[n.Name] = &PodGridNode{Name: n.Name, Status: status.Of(n, now)}
	}
	byNS := map[string]*PodGridGroup{}
	for _, p := range pods {
		st := status.Of(p, now).State
		g.Counts.add(st)
		ns := byNS[p.Namespace]
		if ns == nil {
			ns = &PodGridGroup{Name: p.Namespace}
			byNS[p.Namespace] = ns
		}
		ns.Counts.add(st)
		if p.Spec.NodeName == "" {
			if g.Unscheduled == nil {
				g.Unscheduled = &CellCounts{}
			}
			g.Unscheduled.add(st)
			continue
		}
		n := byNode[p.Spec.NodeName]
		if n == nil {
			n = &PodGridNode{Name: p.Spec.NodeName, Status: status.Status{State: status.Unknown, Label: "—"}}
			byNode[p.Spec.NodeName] = n
		}
		n.Counts.add(st)
	}

	for _, n := range byNode {
		g.Nodes = append(g.Nodes, *n)
	}
	sort.Slice(g.Nodes, func(i, j int) bool {
		a, b := g.Nodes[i], g.Nodes[j]
		ra := min(status.Rank(a.Status.State), a.Counts.worst())
		rb := min(status.Rank(b.Status.State), b.Counts.worst())
		if ra != rb {
			return ra < rb
		}
		return a.Name < b.Name
	})
	for _, ns := range byNS {
		g.Namespaces = append(g.Namespaces, *ns)
	}
	sort.Slice(g.Namespaces, func(i, j int) bool {
		a, b := g.Namespaces[i], g.Namespaces[j]
		if ra, rb := a.Counts.worst(), b.Counts.worst(); ra != rb {
			return ra < rb
		}
		return a.Name < b.Name
	})
	return g
}

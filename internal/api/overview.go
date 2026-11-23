// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/status"
)

// Node is a node card of the overview. Pods counts the pods holding
// resources on the node; PodsAllocatable is how many it accepts.
type Node struct {
	Name            string        `json:"name"`
	Roles           []string      `json:"roles"`
	Status          status.Status `json:"status"`
	CPU             Quantity      `json:"cpu"`
	Memory          Quantity      `json:"memory"`
	Pods            int           `json:"pods"`
	PodsAllocatable int           `json:"podsAllocatable"`
	Version         string        `json:"version"`
	Info            string        `json:"info"`
}

// Category counts the known objects of a dashboard category. Count sums the
// kinds held in a cache (the triage set, on-demand informers that are
// running) and is null when none of the category is cached: unknown is never
// reported as 0. Failing and pending count bad and warn objects; only the
// triage set has statuses at hand, so they are null unless a triage kind of
// the category is cached.
type Category struct {
	ID      string `json:"id"`
	Count   *int   `json:"count"`
	Failing *int   `json:"failing"`
	Pending *int   `json:"pending"`
}

var categoryOrder = []string{
	cluster.CategoryWorkloads, cluster.CategoryNetwork, cluster.CategoryConfig,
	cluster.CategoryStorage, cluster.CategoryCluster, cluster.CategoryCustom,
}

// handleOverview: GET /api/clusters/{c}/overview[?namespace=]. The namespace
// narrows the categories only: the summary, the nodes and the warnings
// describe the whole cluster.
func (a *API) handleOverview(w http.ResponseWriter, r *http.Request) {
	c := a.clusterParam(w, r)
	if c == nil {
		return
	}
	ns, ok := namespaceQuery(w, r)
	if !ok {
		return
	}
	now := a.now()
	rs := newResolver(r.Context(), c)
	warnings := cachedEvents(c, rs, "", maxWarnings, func(e *corev1.Event, last time.Time) bool {
		return e.Type == corev1.EventTypeWarning && now.Sub(last) <= warningWindow
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"cluster":    Summarize(c, now),
		"nodes":      nodeCards(c, now),
		"categories": a.categories(r, c, ns, now),
		"warnings":   warnings,
	})
}

func nodeCards(c *cluster.Cluster, now time.Time) []Node {
	t := c.Triage()
	nodes, _ := t.Nodes().List(labels.Everything())
	pods, _ := t.Pods().List(labels.Everything())
	usage := c.NodeUsage()
	type load struct {
		cpu, mem float64
		pods     int
	}
	byNode := map[string]*load{}
	for _, p := range pods {
		if p.Spec.NodeName == "" || podTerminated(p) {
			continue
		}
		l := byNode[p.Spec.NodeName]
		if l == nil {
			l = &load{}
			byNode[p.Spec.NodeName] = l
		}
		cpu, mem := podRequests(p)
		l.cpu, l.mem, l.pods = l.cpu+cpu, l.mem+mem, l.pods+1
	}
	out := make([]Node, 0, len(nodes))
	for _, n := range nodes {
		cpu, mem, slots := allocatable(n)
		card := Node{
			Name: n.Name, Roles: nodeRoles(n), Status: status.Of(n, now),
			CPU: Quantity{Allocatable: cpu}, Memory: Quantity{Allocatable: mem}, PodsAllocatable: slots,
			Version: n.Status.NodeInfo.KubeletVersion, Info: nodeInfo(n),
		}
		if l := byNode[n.Name]; l != nil {
			card.CPU.Requested, card.Memory.Requested, card.Pods = l.cpu, l.mem, l.pods
		}
		if u, ok := usage[n.Name]; ok {
			card.CPU.Used, card.Memory.Used = new(u.CPU), new(float64(u.Memory))
		}
		out = append(out, card)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

const nodeRolePrefix = "node-role.kubernetes.io/"

func nodeRoles(n *corev1.Node) []string {
	roles := []string{}
	for k := range n.Labels {
		if r, ok := strings.CutPrefix(k, nodeRolePrefix); ok && r != "" {
			roles = append(roles, r)
		}
	}
	sort.Strings(roles)
	return roles
}

// nodeInfo is the node's short extra line: its extended resources (GPUs and
// the like), else its architecture.
func nodeInfo(n *corev1.Node) string {
	var ext []string
	for name, q := range n.Status.Allocatable {
		switch {
		case name == corev1.ResourceCPU, name == corev1.ResourceMemory, name == corev1.ResourcePods,
			name == corev1.ResourceEphemeralStorage, strings.HasPrefix(string(name), corev1.ResourceHugePagesPrefix),
			!strings.Contains(string(name), "/"), q.IsZero():
			continue
		}
		ext = append(ext, fmt.Sprintf("%s %s", name, q.String()))
	}
	if len(ext) > 0 {
		sort.Strings(ext)
		return strings.Join(ext, " · ")
	}
	return n.Status.NodeInfo.Architecture
}

// categories counts objects per category from what is cached, in namespace
// ("" = all) for the namespaced kinds; it never starts an informer.
func (a *API) categories(r *http.Request, c *cluster.Cluster, namespace string, now time.Time) []Category {
	byID := map[string]*Category{}
	out := make([]Category, len(categoryOrder))
	for i, id := range categoryOrder {
		out[i].ID = id
		byID[id] = &out[i]
	}
	catOf := map[schema.GroupVersionResource]string{}
	for gvr, cat := range triageCategory {
		catOf[gvr] = cat
	}
	clusterScoped := map[schema.GroupVersionResource]bool{gvrNodes: true, gvrNamespaces: true}
	// Discovery is cached; the short bound only matters before its first fetch.
	kctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if kinds, err := c.Kinds(kctx); err == nil {
		for _, k := range kinds {
			catOf[k.GVR()] = k.Category
			clusterScoped[k.GVR()] = !k.Namespaced
		}
	}
	for gvr, cat := range catOf {
		scope := namespace
		if clusterScoped[gvr] {
			scope = ""
		}
		n, ok := c.CachedCount(gvr, scope)
		if !ok {
			continue
		}
		ct := byID[cat]
		ct.Count = new(n + deref(ct.Count))
		if c.IsTriage(gvr) && ct.Failing == nil {
			ct.Failing, ct.Pending = new(0), new(0)
		}
	}
	for _, it := range issues(c, now) {
		if !inNamespace(it.Ref, namespace) {
			continue
		}
		ct := byID[catOf[gvrOf(it.Ref)]]
		if ct == nil || ct.Failing == nil {
			continue
		}
		if it.Status.State == status.Bad {
			*ct.Failing++
		} else {
			*ct.Pending++
		}
	}
	return out
}

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

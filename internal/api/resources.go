// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"errors"
	"net/http"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/status"
)

// Item is one row of a list. It never carries the object itself, so no
// Secret value can reach a list.
type Item struct {
	Name      string            `json:"name"`
	Namespace string            `json:"namespace,omitempty"`
	Status    status.Status     `json:"status"`
	Created   string            `json:"created"`
	Cells     map[string]string `json:"cells"`
	Hint      string            `json:"hint,omitempty"`
}

// maxListItems caps a list response (a var for tests). The cut comes after
// the items are sorted worst first, and never removes a bad or warn item:
// what needs a look is always there, only healthy rows are left out.
var maxListItems = 1000

// maxListQuery bounds the q filter of a list request.
const maxListQuery = 253

// List is the response of a list request. Total is how many objects matched
// (after the q filter); Truncated is set when Items holds fewer.
type List struct {
	Kind       string          `json:"kind"`
	Namespaced bool            `json:"namespaced"`
	Columns    []status.Column `json:"columns"`
	Items      []Item          `json:"items"`
	Total      int             `json:"total"`
	Truncated  bool            `json:"truncated,omitempty"`
	Live       bool            `json:"live"`
	Forbidden  bool            `json:"forbidden,omitempty"`
}

// handleList: GET /api/clusters/{c}/r/{g}/{v}/{res}?namespace=&q=&node=
// q keeps the objects whose name or namespace contains it (case-insensitive),
// before the cap: on a list too long to send whole, it finds what was cut.
// node, for pods only, keeps the pods on that node; "_" the pods on none.
func (a *API) handleList(w http.ResponseWriter, r *http.Request) {
	c := a.clusterParam(w, r)
	if c == nil {
		return
	}
	gvr, ok := gvrParam(w, r)
	if !ok {
		return
	}
	ns := r.URL.Query().Get("namespace")
	if ns != "" && !validNamespace(ns) {
		writeError(w, http.StatusBadRequest, "invalid namespace")
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if len(q) > maxListQuery {
		writeError(w, http.StatusBadRequest, "query too long")
		return
	}
	node := r.URL.Query().Get("node")
	if node != "" {
		if gvr.Group != "" || gvr.Resource != "pods" {
			writeError(w, http.StatusBadRequest, "node filter only applies to pods")
			return
		}
		if node != noNode && len(validation.IsDNS1123Subdomain(node)) > 0 {
			writeError(w, http.StatusBadRequest, "invalid node")
			return
		}
	}
	k, err := c.Resolve(r.Context(), gvr.Group, gvr.Version, gvr.Resource)
	if err != nil {
		a.fail(w, c, err)
		return
	}
	if !k.Namespaced {
		ns = ""
	}
	out := List{
		Kind: k.Kind, Namespaced: k.Namespaced, Items: []Item{},
		Columns: status.Columns(schema.GroupKind{Group: k.Group, Kind: k.Kind}),
	}
	objs, live, err := c.List(r.Context(), k.GVR(), ns)
	if errors.Is(err, cluster.ErrForbidden) {
		out.Forbidden = true
		writeJSON(w, http.StatusOK, out)
		return
	}
	if err != nil {
		a.fail(w, c, err)
		return
	}
	now := a.now()
	out.Live = live
	type row struct {
		obj runtime.Object
		m   metav1.Object
		st  status.Status
	}
	rows := make([]row, 0, len(objs))
	for _, obj := range objs {
		m, ok := accessor(obj)
		if !ok {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(m.GetName()), q) && !strings.Contains(strings.ToLower(m.GetNamespace()), q) {
			continue
		}
		if node != "" && !onNode(obj, node) {
			continue
		}
		rows = append(rows, row{obj, m, statusOf(c, obj, now)})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if ra, rb := status.Rank(a.st.State), status.Rank(b.st.State); ra != rb {
			return ra < rb
		}
		if a.m.GetNamespace() != b.m.GetNamespace() {
			return a.m.GetNamespace() < b.m.GetNamespace()
		}
		return a.m.GetName() < b.m.GetName()
	})
	out.Total = len(rows)
	if keep := listKeep(len(rows), func(i int) status.State { return rows[i].st.State }); keep < len(rows) {
		rows = rows[:keep]
		out.Truncated = true
	}
	// Cells and hints only for what is sent.
	out.Items = make([]Item, 0, len(rows))
	for _, r := range rows {
		out.Items = append(out.Items, Item{
			Name: r.m.GetName(), Namespace: r.m.GetNamespace(), Status: r.st,
			Created: rfc3339(r.m.GetCreationTimestamp().Time), Cells: status.Cells(r.obj, now), Hint: status.HintFor(r.obj, r.st),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// noNode is the node filter that keeps the pods no node runs.
const noNode = "_"

// onNode reports whether pod obj runs on node (noNode: on none).
func onNode(obj runtime.Object, node string) bool {
	var name string
	switch p := obj.(type) {
	case *corev1.Pod:
		name = p.Spec.NodeName
	case *unstructured.Unstructured:
		name, _, _ = unstructured.NestedString(p.Object, "spec", "nodeName")
	default:
		return false
	}
	if node == noNode {
		return name == ""
	}
	return name == node
}

// listKeep is how many of n items, sorted worst first, a list sends: at most
// maxListItems, but never fewer than the bad and warn ones.
func listKeep(n int, state func(i int) status.State) int {
	if n <= maxListItems {
		return n
	}
	keep := maxListItems
	for keep < n {
		if st := state(keep); st != status.Bad && st != status.Warn {
			break
		}
		keep++
	}
	return keep
}

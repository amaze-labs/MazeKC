// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"net/http"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/amaze-labs/MazeKC/internal/cluster"
)

// Kind is a listable resource of a cluster. Count is known for cached kinds
// (the triage set, and on-demand kinds while their informer runs); Issues
// for the triage set only.
type Kind struct {
	cluster.Kind
	Count  *int `json:"count"`
	Issues *int `json:"issues"`
}

// handleKinds: GET /api/clusters/{c}/kinds[?namespace=]. With a namespace,
// a namespaced kind counts its objects and issues in that namespace only; a
// cluster-scoped kind keeps its cluster-wide count.
func (a *API) handleKinds(w http.ResponseWriter, r *http.Request) {
	c := a.clusterParam(w, r)
	if c == nil {
		return
	}
	ns, ok := namespaceQuery(w, r)
	if !ok {
		return
	}
	kinds, err := c.Kinds(r.Context())
	if err != nil {
		a.fail(w, c, err)
		return
	}
	perKind := map[schema.GroupVersionResource]int{}
	for _, it := range issues(c, a.now()) {
		if inNamespace(it.Ref, ns) {
			perKind[gvrOf(it.Ref)]++
		}
	}
	out := make([]Kind, 0, len(kinds))
	for _, k := range kinds {
		item := Kind{Kind: k}
		gvr := k.GVR()
		scope := ns
		if !k.Namespaced {
			scope = ""
		}
		if n, ok := c.CachedCount(gvr, scope); ok {
			item.Count = new(n)
			if c.IsTriage(gvr) {
				item.Issues = new(perKind[gvr])
			}
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"kinds": out})
}

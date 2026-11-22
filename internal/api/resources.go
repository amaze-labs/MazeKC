// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"errors"
	"net/http"
	"sort"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/amaze-labs/KubeMaze/internal/cluster"
	"github.com/amaze-labs/KubeMaze/internal/status"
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

// List is the response of a list request.
type List struct {
	Kind       string          `json:"kind"`
	Namespaced bool            `json:"namespaced"`
	Columns    []status.Column `json:"columns"`
	Items      []Item          `json:"items"`
	Live       bool            `json:"live"`
	Forbidden  bool            `json:"forbidden,omitempty"`
}

// handleList: GET /api/clusters/{c}/r/{g}/{v}/{res}?namespace=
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
	for _, obj := range objs {
		m, ok := accessor(obj)
		if !ok {
			continue
		}
		st := statusOf(c, obj, now)
		out.Items = append(out.Items, Item{
			Name: m.GetName(), Namespace: m.GetNamespace(), Status: st,
			Created: rfc3339(m.GetCreationTimestamp().Time), Cells: status.Cells(obj, now), Hint: status.HintFor(obj, st),
		})
	}
	sort.Slice(out.Items, func(i, j int) bool {
		if out.Items[i].Namespace != out.Items[j].Namespace {
			return out.Items[i].Namespace < out.Items[j].Namespace
		}
		return out.Items[i].Name < out.Items[j].Name
	})
	writeJSON(w, http.StatusOK, out)
}

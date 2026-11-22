// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"net/http"
	"sort"
	"strings"

	"github.com/amaze-labs/KubeMaze/internal/cluster"
	"github.com/amaze-labs/KubeMaze/internal/status"
)

const (
	maxResults  = 50
	maxQueryLen = 253
)

// SearchResult is one match of a search.
type SearchResult struct {
	Cluster string        `json:"cluster"`
	Ref     Ref           `json:"ref"`
	Status  status.Status `json:"status"`

	score, order int
}

// handleSearch: GET /api/search?q= — a case-insensitive name match over the
// cached objects of every cluster (namespaces and nodes included): exact
// names first, then prefixes, then substrings; worst state first within each.
func (a *API) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	results := []SearchResult{}
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{"results": results})
		return
	}
	if len(q) > maxQueryLen {
		writeError(w, http.StatusBadRequest, "query too long")
		return
	}
	now := a.now()
	clusters := a.m.Clusters()
	order := make(map[*cluster.Cluster]int, len(clusters))
	for i, c := range clusters {
		order[c] = i
	}
	for _, found := range perCluster(clusters, func(c *cluster.Cluster) []SearchResult {
		var out []SearchResult
		forEachCached(c, func(o cachedObject) {
			name := strings.ToLower(o.meta.GetName())
			score := 2
			switch {
			case name == q:
				score = 0
			case strings.HasPrefix(name, q):
				score = 1
			case !strings.Contains(name, q):
				return
			}
			out = append(out, SearchResult{Cluster: c.Name(), Ref: o.ref(), Status: statusOf(c, o.obj, now), score: score, order: order[c]})
		})
		return out
	}) {
		results = append(results, found...)
	}
	sort.SliceStable(results, func(i, j int) bool {
		a, b := results[i], results[j]
		if a.score != b.score {
			return a.score < b.score
		}
		if ra, rb := status.Rank(a.Status.State), status.Rank(b.Status.State); ra != rb {
			return ra < rb
		}
		if a.order != b.order {
			return a.order < b.order
		}
		if a.Ref.Name != b.Ref.Name {
			return a.Ref.Name < b.Ref.Name
		}
		return a.Ref.Namespace < b.Ref.Namespace
	})
	if len(results) > maxResults {
		results = results[:maxResults]
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

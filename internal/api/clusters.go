// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import "net/http"

// handleClusters: GET /api/clusters, in configuration order.
func (a *API) handleClusters(w http.ResponseWriter, r *http.Request) {
	now := a.now()
	out := []Summary{}
	for _, c := range a.m.Clusters() {
		out = append(out, Summarize(c, now))
	}
	writeJSON(w, http.StatusOK, map[string]any{"clusters": out})
}

// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"net/http"

	"github.com/amaze-labs/KubeMaze/internal/cluster"
)

// handleClusters: GET /api/clusters, in configuration order.
func (a *API) handleClusters(w http.ResponseWriter, r *http.Request) {
	now := a.now()
	out := perCluster(a.m.Clusters(), func(c *cluster.Cluster) Summary { return Summarize(c, now) })
	writeJSON(w, http.StatusOK, map[string]any{"clusters": out})
}

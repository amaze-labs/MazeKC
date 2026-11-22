// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"time"

	"github.com/amaze-labs/KubeMaze/internal/cluster"
)

// Changed is the payload of a "changed" event: which kind changed where.
// Group is the real API group ("" for core).
type Changed struct {
	Cluster   string `json:"cluster"`
	Group     string `json:"group"`
	Version   string `json:"version"`
	Resource  string `json:"resource"`
	Namespace string `json:"namespace"`
}

// handleStream: GET /api/stream. Invalidations, never data: "clusters" when
// any summary may have changed and "changed" per kind and namespace, both
// coalesced over a debounce window opened by the first change. A comment
// line every heartbeat keeps proxies from closing the connection.
func (a *API) handleStream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	changes, unsubscribe := a.m.Bus().Subscribe()
	defer unsubscribe()
	a.streams.Add(1)
	defer a.streams.Add(-1)

	startSSE(w)
	if _, err := io.WriteString(w, ": ok\n\n"); err != nil {
		return
	}
	fl.Flush()

	ctx := r.Context()
	hb := time.NewTicker(a.heartbeat)
	defer hb.Stop()
	var (
		window   <-chan time.Time
		timer    *time.Timer
		clusters bool
		pending  = map[Changed]struct{}{}
	)
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case ch, open := <-changes:
			if !open {
				return
			}
			addChange(ch, &clusters, pending)
			if window == nil {
				timer = time.NewTimer(a.debounce)
				window = timer.C
			}
		case <-window:
			window, timer = nil, nil
			if err := flushChanges(w, clusters, pending); err != nil {
				return
			}
			clusters = false
			clear(pending)
			fl.Flush()
		case <-hb.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

func addChange(ch cluster.Change, clusters *bool, pending map[Changed]struct{}) {
	if ch.Summary {
		*clusters = true
		return
	}
	pending[Changed{Cluster: ch.Cluster, Group: ch.GVR.Group, Version: ch.GVR.Version,
		Resource: ch.GVR.Resource, Namespace: ch.Namespace}] = struct{}{}
}

func flushChanges(w io.Writer, clusters bool, pending map[Changed]struct{}) error {
	if clusters {
		if _, err := io.WriteString(w, "event: clusters\ndata: {}\n\n"); err != nil {
			return err
		}
	}
	keys := make([]Changed, 0, len(pending))
	for k := range pending {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.Cluster != b.Cluster {
			return a.Cluster < b.Cluster
		}
		if a.Group != b.Group {
			return a.Group < b.Group
		}
		if a.Resource != b.Resource {
			return a.Resource < b.Resource
		}
		return a.Namespace < b.Namespace
	})
	for _, k := range keys {
		data, _ := json.Marshal(k)
		if _, err := io.WriteString(w, "event: changed\ndata: "+string(data)+"\n\n"); err != nil {
			return err
		}
	}
	return nil
}

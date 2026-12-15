// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/amaze-labs/MazeKC/internal/cluster"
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
// any summary may have changed, "images" when the registry information
// changed, and "changed" per kind and namespace, all
// coalesced over a debounce window opened by the first change. A comment
// line every heartbeat keeps proxies from closing the connection; at a
// heartbeat after the session has ended, the stream is closed instead.
func (a *API) handleStream(w http.ResponseWriter, r *http.Request) {
	sub := a.m.Bus().Subscribe()
	defer sub.Close()
	a.streams.Add(1)
	defer a.streams.Add(-1)

	s := startSSE(w)
	if s.send(": ok\n\n") != nil || s.flush() != nil {
		return
	}

	ctx := r.Context()
	hb := time.NewTicker(a.heartbeat)
	defer hb.Stop()
	var (
		window   <-chan time.Time
		timer    *time.Timer
		clusters bool
		images   bool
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
		case ch, open := <-sub.C:
			if !open {
				return
			}
			if sub.Overflowed() {
				// Changes were dropped while this client fell behind, and
				// what is pending is not the whole story. Closing makes the
				// PWA reconnect, and a reconnect refetches everything.
				return
			}
			addChange(ch, &clusters, &images, pending)
			if window == nil {
				timer = time.NewTimer(a.debounce)
				window = timer.C
			}
		case <-window:
			window, timer = nil, nil
			if flushChanges(s, clusters, images, pending) != nil || s.flush() != nil {
				return
			}
			clusters, images = false, false
			clear(pending)
		case <-hb.C:
			if a.sessionEnded(r) || s.send(": ping\n\n") != nil || s.flush() != nil {
				return
			}
		}
	}
}

func addChange(ch cluster.Change, clusters, images *bool, pending map[Changed]struct{}) {
	if ch.Images {
		*images = true
		return
	}
	if ch.Summary {
		*clusters = true
		return
	}
	pending[Changed{Cluster: ch.Cluster, Group: ch.GVR.Group, Version: ch.GVR.Version,
		Resource: ch.GVR.Resource, Namespace: ch.Namespace}] = struct{}{}
}

func flushChanges(s sseWriter, clusters, images bool, pending map[Changed]struct{}) error {
	if clusters {
		if err := s.send("event: clusters\ndata: {}\n\n"); err != nil {
			return err
		}
	}
	if images {
		if err := s.send("event: images\ndata: {}\n\n"); err != nil {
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
		if err := s.send("event: changed\ndata: " + string(data) + "\n\n"); err != nil {
			return err
		}
	}
	return nil
}

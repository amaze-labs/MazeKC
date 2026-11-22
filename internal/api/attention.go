// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"net/http"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"

	"github.com/amaze-labs/KubeMaze/internal/cluster"
	"github.com/amaze-labs/KubeMaze/internal/status"
)

// pendingGrace: a pod pending for less than this is normal scheduling, not
// something to look at.
const pendingGrace = time.Minute

// AttentionItem is one triage object in a bad or warn state.
type AttentionItem struct {
	Cluster string        `json:"cluster"`
	Ref     Ref           `json:"ref"`
	Status  status.Status `json:"status"`
	Since   string        `json:"since,omitempty"`

	since time.Time
}

// Unreachable is a cluster whose last probe failed.
type Unreachable struct {
	Cluster  string `json:"cluster"`
	Error    string `json:"error"`
	LastSeen string `json:"lastSeen"` // "" when never seen
}

// issues lists c's cached objects in a bad or warn state (pods pending for
// less than pendingGrace excepted), worst first, then most recent first.
func issues(c *cluster.Cluster, now time.Time) []AttentionItem {
	var out []AttentionItem
	forEachCached(c, func(o cachedObject) {
		st := statusOf(c, o.obj, now)
		if st.State != status.Bad && st.State != status.Warn {
			return
		}
		if p, ok := o.obj.(*corev1.Pod); ok && p.Status.Phase == corev1.PodPending && st.State == status.Warn &&
			now.Sub(p.CreationTimestamp.Time) < pendingGrace {
			return
		}
		s := since(o.obj)
		out = append(out, AttentionItem{Cluster: c.Name(), Ref: o.ref(), Status: st, Since: rfc3339(s), since: s})
	})
	sortWorstFirst(out)
	return out
}

func sortWorstFirst(items []AttentionItem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if ra, rb := status.Rank(a.Status.State), status.Rank(b.Status.State); ra != rb {
			return ra < rb
		}
		if !a.since.Equal(b.since) {
			return a.since.After(b.since)
		}
		if a.Cluster != b.Cluster {
			return a.Cluster < b.Cluster
		}
		if a.Ref.Namespace != b.Ref.Namespace {
			return a.Ref.Namespace < b.Ref.Namespace
		}
		return a.Ref.Name < b.Ref.Name
	})
}

func unreachableEntry(c *cluster.Cluster) (Unreachable, bool) {
	h := c.Health()
	if h.Reachable || h.Error == "" {
		return Unreachable{}, false
	}
	return Unreachable{Cluster: c.Name(), Error: h.Error, LastSeen: rfc3339(h.LastSeen)}, true
}

// handleAttention: GET /api/attention. Items of an unreachable cluster are
// its last known state; the cluster is also listed under unreachable.
func (a *API) handleAttention(w http.ResponseWriter, r *http.Request) {
	now := a.now()
	type result struct {
		items []AttentionItem
		down  *Unreachable
	}
	items := []AttentionItem{}
	down := []Unreachable{}
	for _, res := range perCluster(a.m.Clusters(), func(c *cluster.Cluster) result {
		res := result{items: issues(c, now)}
		if u, ok := unreachableEntry(c); ok {
			res.down = &u
		}
		return res
	}) {
		items = append(items, res.items...)
		if res.down != nil {
			down = append(down, *res.down)
		}
	}
	sortWorstFirst(items)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "unreachable": down})
}

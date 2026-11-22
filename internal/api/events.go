// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"net/http"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/status"
)

const (
	maxEvents       = 300 // GET /api/events
	maxWarnings     = 20  // overview warnings
	maxObjectEvents = 100 // detail events
	warningWindow   = time.Hour
)

// Event is the spec's Event.
type Event struct {
	Cluster   string `json:"cluster"`
	Type      string `json:"type"`
	Reason    string `json:"reason"`
	Message   string `json:"message"`
	Count     int    `json:"count"`
	FirstSeen string `json:"firstSeen"`
	LastSeen  string `json:"lastSeen"`
	Object    Ref    `json:"object"`
	// Tone grades the event's tag (status.EventTone): bad, warn or unknown.
	Tone status.State `json:"tone"`

	last time.Time
}

// eventTimes returns when an event was first and last seen, whichever API
// version wrote it.
func eventTimes(e *corev1.Event) (first, last time.Time) {
	switch {
	case !e.LastTimestamp.IsZero():
		last = e.LastTimestamp.Time
	case e.Series != nil && !e.Series.LastObservedTime.IsZero():
		last = e.Series.LastObservedTime.Time
	case !e.EventTime.IsZero():
		last = e.EventTime.Time
	default:
		last = e.CreationTimestamp.Time
	}
	switch {
	case !e.FirstTimestamp.IsZero():
		first = e.FirstTimestamp.Time
	case !e.EventTime.IsZero():
		first = e.EventTime.Time
	default:
		first = e.CreationTimestamp.Time
	}
	return first, last
}

func eventType(e *corev1.Event) string {
	if e.Type == corev1.EventTypeWarning {
		return corev1.EventTypeWarning
	}
	return corev1.EventTypeNormal
}

// cachedEvents returns c's cached events matching keep, newest first, at
// most limit of them.
func cachedEvents(c *cluster.Cluster, rs *resolver, namespace string, limit int, keep func(*corev1.Event, time.Time) bool) []Event {
	var list []*corev1.Event
	var err error
	if namespace == "" {
		list, err = c.Triage().Events().List(labels.Everything())
	} else {
		list, err = c.Triage().Events().Events(namespace).List(labels.Everything())
	}
	if err != nil {
		return nil
	}
	type picked struct {
		e           *corev1.Event
		first, last time.Time
	}
	var ps []picked
	for _, e := range list {
		first, last := eventTimes(e)
		if keep(e, last) {
			ps = append(ps, picked{e, first, last})
		}
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].last.After(ps[j].last) })
	if len(ps) > limit {
		ps = ps[:limit]
	}
	out := make([]Event, 0, len(ps))
	for _, p := range ps {
		out = append(out, toEvent(c.Name(), rs, p.e, p.first, p.last))
	}
	return out
}

func toEvent(clusterName string, rs *resolver, e *corev1.Event, first, last time.Time) Event {
	count := int(e.Count)
	if e.Series != nil && int(e.Series.Count) > count {
		count = int(e.Series.Count)
	}
	count = max(count, 1)
	io := e.InvolvedObject
	typ := eventType(e)
	return Event{
		Cluster: clusterName, Type: typ, Reason: e.Reason, Message: e.Message, Count: count,
		FirstSeen: rfc3339(first), LastSeen: rfc3339(last),
		Object: rs.ref(io.APIVersion, io.Kind, io.Namespace, io.Name),
		Tone:   status.EventTone(typ, e.Reason),
		last:   last,
	}
}

// handleEvents: GET /api/events?cluster=&type=Warning|all, newest first,
// from the cached events.
func (a *API) handleEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	typ := q.Get("type")
	if typ != "" && typ != "all" && typ != corev1.EventTypeWarning {
		writeError(w, http.StatusBadRequest, "type must be Warning or all")
		return
	}
	clusters := a.m.Clusters()
	if name := q.Get("cluster"); name != "" {
		c := a.clusterNamed(w, name)
		if c == nil {
			return
		}
		clusters = []*cluster.Cluster{c}
	}
	keep := func(e *corev1.Event, _ time.Time) bool {
		return typ != corev1.EventTypeWarning || e.Type == corev1.EventTypeWarning
	}
	all := []Event{}
	for _, evs := range perCluster(clusters, func(c *cluster.Cluster) []Event {
		return cachedEvents(c, newResolver(r.Context(), c), "", maxEvents, keep)
	}) {
		all = append(all, evs...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].last.After(all[j].last) })
	if len(all) > maxEvents {
		all = all[:maxEvents]
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": all})
}

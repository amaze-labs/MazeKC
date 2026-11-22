// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"net/http"
	"sort"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/amaze-labs/KubeMaze/internal/cluster"
	"github.com/amaze-labs/KubeMaze/internal/status"
)

// pendingGrace: a pod pending for less than this is normal scheduling, not
// something to look at.
const pendingGrace = time.Minute

// AttentionItem is one cause in a bad or warn state: a triage object, with
// the pods (and, for a CronJob, the Jobs) under it that are failing too
// folded into its row and counted in Pods and Jobs.
type AttentionItem struct {
	Cluster string        `json:"cluster"`
	Ref     Ref           `json:"ref"`
	Status  status.Status `json:"status"`
	Since   string        `json:"since,omitempty"`
	Pods    int           `json:"pods,omitempty"`
	Jobs    int           `json:"jobs,omitempty"`

	since time.Time
	// owners is the chain of workloads above the object, nearest first, as
	// far as the caches tell: Pod → Job → CronJob, Pod → Deployment (through
	// its ReplicaSet), Pod → StatefulSet or DaemonSet, Job → CronJob.
	owners []Ref
}

// Unreachable is a cluster whose last probe failed.
type Unreachable struct {
	Cluster  string `json:"cluster"`
	Error    string `json:"error"`
	LastSeen string `json:"lastSeen"` // "" when never seen
}

// issues lists c's cached objects in a bad or warn state (pods pending for
// less than pendingGrace excepted), worst first, then most recent first.
// Every object is its own item: see causes for one item per cause.
func issues(c *cluster.Cluster, now time.Time) []AttentionItem {
	var out []AttentionItem
	t := c.Triage()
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
		out = append(out, AttentionItem{Cluster: c.Name(), Ref: o.ref(), Status: st, Since: rfc3339(s), since: s,
			owners: ownerChain(t, o)})
	})
	sortWorstFirst(out)
	return out
}

// ownerChain is the chain of triage workloads above o, nearest first, read
// from the caches only. A pod's ReplicaSet is not cached: its Deployment is
// the cached Deployment whose name is the ReplicaSet's minus the pod's
// pod-template-hash, the way the Deployment controller names them.
func ownerChain(t *cluster.Triage, o cachedObject) []Ref {
	ns := o.meta.GetNamespace()
	or := controllerOf(o.meta)
	if or == nil {
		return nil
	}
	gv, _ := schema.ParseGroupVersion(or.APIVersion)
	switch {
	case o.kind == "Pod" && gv.Group == "batch" && or.Kind == "Job":
		chain := []Ref{{Group: "batch", Version: "v1", Resource: "jobs", Kind: "Job", Namespace: ns, Name: or.Name}}
		if j, err := t.Jobs().Jobs(ns).Get(or.Name); err == nil {
			chain = append(chain, ownerChain(t, cachedObject{gvrJobs, "Job", j, j})...)
		}
		return chain
	case o.kind == "Pod" && gv.Group == "apps" && (or.Kind == "StatefulSet" || or.Kind == "DaemonSet"):
		r, _ := status.BuiltinRef(or.Kind, ns, or.Name)
		return []Ref{r}
	case o.kind == "Pod" && gv.Group == "apps" && or.Kind == "ReplicaSet":
		hash := o.meta.GetLabels()[appsv1.DefaultDeploymentUniqueLabelKey]
		name, ok := strings.CutSuffix(or.Name, "-"+hash)
		if hash == "" || !ok || name == "" {
			return nil
		}
		if _, err := t.Deployments().Deployments(ns).Get(name); err != nil {
			return nil
		}
		r, _ := status.BuiltinRef("Deployment", ns, name)
		return []Ref{r}
	case o.kind == "Job" && gv.Group == "batch" && or.Kind == "CronJob":
		r, _ := status.BuiltinRef("CronJob", ns, or.Name)
		return []Ref{r}
	}
	return nil
}

// causes folds every item whose owner is itself listed into the topmost
// listed owner (a failing pod into its failed Job, that Job into its failing
// CronJob), counting what was folded, so there is one item per cause. The
// order of items is kept.
func causes(items []AttentionItem) []AttentionItem {
	type key struct{ cluster, kind, ns, name string }
	keyOf := func(cl string, r Ref) key { return key{cl, r.Kind, r.Namespace, r.Name} }
	listed := make(map[key]int, len(items))
	for i, it := range items {
		listed[keyOf(it.Cluster, it.Ref)] = i
	}
	into := make([]int, len(items))
	for i, it := range items {
		into[i] = -1
		for _, o := range it.owners {
			if j, ok := listed[keyOf(it.Cluster, o)]; ok {
				into[i] = j // keep climbing: the topmost listed owner wins
			}
		}
	}
	out := make([]AttentionItem, 0, len(items))
	pos := make(map[int]int, len(items))
	for i, it := range items {
		if into[i] < 0 {
			pos[i] = len(out)
			out = append(out, it)
		}
	}
	for i, it := range items {
		j := into[i]
		if j < 0 {
			continue
		}
		p, ok := pos[j]
		if !ok {
			continue // cannot happen: an owner is never folded into its child
		}
		switch it.Ref.Kind {
		case "Pod":
			out[p].Pods++
		case "Job":
			out[p].Jobs++
		}
	}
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
		res := result{items: causes(issues(c, now))}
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

// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/status"
)

// maxOwnerDepth bounds the walk up ownerReferences.
const maxOwnerDepth = 5

// Related is an object linked to the one shown.
type Related struct {
	Rel    string         `json:"rel"`
	Ref    Ref            `json:"ref"`
	Status *status.Status `json:"status,omitempty"`
}

// ContainerUsage is a container's live usage (cpu in cores, memory in bytes).
type ContainerUsage struct {
	Container string  `json:"container"`
	CPU       float64 `json:"cpu"`
	Memory    int64   `json:"memory"`
}

// Detail is the response of a detail request.
type Detail struct {
	Ref        Ref                `json:"ref"`
	Status     status.Status      `json:"status"`
	Created    string             `json:"created"`
	Object     map[string]any     `json:"object"`
	Facts      []status.Fact      `json:"facts"`
	Owners     []Ref              `json:"owners"`
	Related    []Related          `json:"related"`
	Containers []status.Container `json:"containers,omitempty"`
	Conditions []status.Condition `json:"conditions"`
	Events     []Event            `json:"events"`
	Secret     *SecretInfo        `json:"secret,omitempty"`
	Usage      []ContainerUsage   `json:"usage,omitempty"`
}

// handleDetail: GET /api/clusters/{c}/r/{g}/{v}/{res}/{ns}/{name}
func (a *API) handleDetail(w http.ResponseWriter, r *http.Request) {
	c := a.clusterParam(w, r)
	if c == nil {
		return
	}
	gvr, ok := gvrParam(w, r)
	if !ok {
		return
	}
	ns, ok := namespacePath(w, r.PathValue("ns"))
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !validName(name) {
		writeError(w, http.StatusBadRequest, "invalid name")
		return
	}
	ctx := r.Context()
	k, err := c.Resolve(ctx, gvr.Group, gvr.Version, gvr.Resource)
	if err != nil {
		a.fail(w, c, err)
		return
	}
	if !k.Namespaced {
		ns = ""
	} else if ns == "" {
		writeError(w, http.StatusBadRequest, "namespace required")
		return
	}
	obj, err := c.GetObject(ctx, k.GVR(), ns, name)
	if err != nil {
		a.fail(w, c, err)
		return
	}
	now := a.now()
	rs := newResolver(ctx, c)
	d := Detail{
		Ref:        Ref{Group: k.Group, Version: k.Version, Resource: k.Resource, Kind: k.Kind, Namespace: ns, Name: name},
		Status:     detailStatus(c, k.Group, k.Kind, obj, now),
		Facts:      orEmpty(status.Facts(obj)),
		Conditions: orEmpty(status.Conditions(obj)),
		Owners:     a.owners(ctx, c, rs, obj),
		Related:    a.related(ctx, c, obj, now),
	}
	var uid string
	if m, ok := accessor(obj); ok {
		d.Created = rfc3339(m.GetCreationTimestamp().Time)
		uid = string(m.GetUID())
	}
	d.Events = objectEvents(c, rs, ns, uid, k.Kind, name)
	if k.Group == "" && k.Kind == "Pod" {
		if pod, ok := typedAs[corev1.Pod](obj); ok {
			d.Containers = status.Containers(pod, now)
			d.Usage = podUsage(ctx, c, ns, name)
		}
	}

	// The object itself, last: redact works on this copy.
	m, err := objectMap(obj)
	if err != nil {
		a.fail(w, c, err)
		return
	}
	if k.Kind == "Secret" {
		d.Secret = &SecretInfo{Keys: secretKeys(m), Revealable: a.secrets.RevealValues && k.Group == ""}
	}
	if own, _ := m["kind"].(string); own == "" {
		m["kind"] = k.Kind
	}
	if av, _ := m["apiVersion"].(string); av == "" {
		m["apiVersion"] = k.GVR().GroupVersion().String()
	}
	redact(m, k.Kind)
	d.Object = m
	writeJSON(w, http.StatusOK, d)
}

// detailStatus is statusOf plus the rules that hold on the detail screen
// only: a Service is judged with the cached pods its selector matches (when
// the pod cache is synced and readable; otherwise by itself).
func detailStatus(c *cluster.Cluster, group, kind string, obj runtime.Object, now time.Time) status.Status {
	if group == "" && kind == "Service" {
		if s, ok := typedAs[corev1.Service](obj); ok && len(s.Spec.Selector) > 0 {
			if _, known := c.CachedCount(gvrPods, ""); known {
				pods, err := c.Triage().Pods().Pods(s.Namespace).List(labels.SelectorFromSet(s.Spec.Selector))
				if err == nil {
					return status.OfService(obj, pods, now)
				}
			}
		}
	}
	return statusOf(c, obj, now)
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// owners walks up the controller owner references (Pod → ReplicaSet →
// Deployment), nearest first. A missing or unreadable owner ends the walk
// after it is listed.
func (a *API) owners(ctx context.Context, c *cluster.Cluster, rs *resolver, obj runtime.Object) []Ref {
	out := []Ref{}
	seen := map[string]bool{}
	cur := obj
	for range maxOwnerDepth {
		m, ok := accessor(cur)
		if !ok {
			break
		}
		or := controllerOf(m)
		if or == nil || seen[string(or.UID)] {
			break
		}
		seen[string(or.UID)] = true
		ref := rs.ref(or.APIVersion, or.Kind, m.GetNamespace(), or.Name)
		out = append(out, ref)
		// The reference comes from the object, not from discovery: check it
		// as strictly as a path parameter before it reaches the client.
		if !validRef(ref) {
			break
		}
		sub, cancel := context.WithTimeout(ctx, relatedTimeout)
		next, err := c.GetObject(sub, gvrOf(ref), ref.Namespace, ref.Name)
		cancel()
		if err != nil {
			break
		}
		cur = next
	}
	return out
}

// objectEvents lists the cached events about one object, newest first. A
// namespaced object is matched by UID when the event has one (a deleted and
// recreated object keeps its name, not its UID). A cluster-scoped object is
// matched by kind and name: the kubelet records node events with the node's
// name as involvedObject.uid, not its UID.
func objectEvents(c *cluster.Cluster, rs *resolver, ns, uid, kind, name string) []Event {
	return orEmpty(cachedEvents(c, rs, ns, maxObjectEvents, func(e *corev1.Event, _ time.Time) bool {
		io := e.InvolvedObject
		if ns == "" {
			return io.Kind == kind && io.Name == name && io.Namespace == ""
		}
		if uid != "" && io.UID != "" {
			return string(io.UID) == uid
		}
		return io.Kind == kind && io.Name == name && io.Namespace == ns
	}))
}

// podUsage returns the live usage of a pod's containers, or nil without
// metrics (or when they are slow).
func podUsage(ctx context.Context, c *cluster.Cluster, ns, name string) []ContainerUsage {
	sub, cancel := context.WithTimeout(ctx, relatedTimeout)
	defer cancel()
	us, err := c.PodUsage(sub, ns, name)
	if err != nil || len(us) == 0 {
		return nil
	}
	out := make([]ContainerUsage, 0, len(us))
	for _, u := range us {
		out = append(out, ContainerUsage{Container: u.Container, CPU: u.CPU, Memory: u.Memory})
	}
	return out
}

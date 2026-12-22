// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/status"
)

// Ref is the API's ResourceRef. Group is the real API group ("" for core);
// only URLs spell the core group "core".
type Ref = status.Ref

// The triage kinds, in the order the aggregated screens walk them.
var (
	gvrPods         = schema.GroupVersionResource{Version: "v1", Resource: "pods"}
	gvrNodes        = schema.GroupVersionResource{Version: "v1", Resource: "nodes"}
	gvrNamespaces   = schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}
	gvrServices     = schema.GroupVersionResource{Version: "v1", Resource: "services"}
	gvrSecrets      = schema.GroupVersionResource{Version: "v1", Resource: "secrets"}
	gvrReplicaSets  = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "replicasets"}
	gvrDeployments  = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
	gvrStatefulSets = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "statefulsets"}
	gvrDaemonSets   = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "daemonsets"}
	gvrJobs         = schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "jobs"}
	gvrCronJobs     = schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "cronjobs"}
)

// cachedObject is one object of the triage set (events excepted). obj is
// shared with the informer cache: never modify it.
type cachedObject struct {
	gvr  schema.GroupVersionResource
	kind string
	obj  runtime.Object
	meta metav1.Object
}

// forEachCached calls fn for every cached object of c's triage set except
// events. It never contacts the API server.
func forEachCached(c *cluster.Cluster, fn func(o cachedObject)) {
	t := c.Triage()
	all := labels.Everything()
	if l, err := t.Nodes().List(all); err == nil {
		for _, o := range l {
			fn(cachedObject{gvrNodes, "Node", o, o})
		}
	}
	if l, err := t.Namespaces().List(all); err == nil {
		for _, o := range l {
			fn(cachedObject{gvrNamespaces, "Namespace", o, o})
		}
	}
	if l, err := t.Pods().List(all); err == nil {
		for _, o := range l {
			fn(cachedObject{gvrPods, "Pod", o, o})
		}
	}
	if l, err := t.Deployments().List(all); err == nil {
		for _, o := range l {
			fn(cachedObject{gvrDeployments, "Deployment", o, o})
		}
	}
	if l, err := t.StatefulSets().List(all); err == nil {
		for _, o := range l {
			fn(cachedObject{gvrStatefulSets, "StatefulSet", o, o})
		}
	}
	if l, err := t.DaemonSets().List(all); err == nil {
		for _, o := range l {
			fn(cachedObject{gvrDaemonSets, "DaemonSet", o, o})
		}
	}
	if l, err := t.Jobs().List(all); err == nil {
		for _, o := range l {
			fn(cachedObject{gvrJobs, "Job", o, o})
		}
	}
	if l, err := t.CronJobs().List(all); err == nil {
		for _, o := range l {
			fn(cachedObject{gvrCronJobs, "CronJob", o, o})
		}
	}
}

func (o cachedObject) ref() Ref {
	ns := o.meta.GetNamespace()
	return Ref{Group: o.gvr.Group, Version: o.gvr.Version, Resource: o.gvr.Resource, Kind: o.kind, Namespace: ns, Name: o.meta.GetName()}
}

// triageCategory is the dashboard category of the triage kinds, used when
// discovery is unavailable.
var triageCategory = map[schema.GroupVersionResource]string{
	gvrPods: cluster.CategoryWorkloads, gvrDeployments: cluster.CategoryWorkloads,
	gvrStatefulSets: cluster.CategoryWorkloads, gvrDaemonSets: cluster.CategoryWorkloads,
	gvrJobs: cluster.CategoryWorkloads, gvrCronJobs: cluster.CategoryWorkloads,
	gvrNodes: cluster.CategoryCluster, gvrNamespaces: cluster.CategoryCluster,
}

// resolver turns (apiVersion, kind) pairs, as found in owner references and
// events, into Refs: well-known kinds from a table, others from the cached
// discovery of the cluster (looked up once per request, briefly).
type resolver struct {
	ctx    context.Context
	c      *cluster.Cluster
	kinds  map[schema.GroupKind]cluster.Kind
	loaded bool
}

func newResolver(ctx context.Context, c *cluster.Cluster) *resolver {
	return &resolver{ctx: ctx, c: c}
}

func (rs *resolver) ref(apiVersion, kind, namespace, name string) Ref {
	gv, _ := schema.ParseGroupVersion(apiVersion)
	if r, ok := status.BuiltinRef(kind, namespace, name); ok && r.Group == gv.Group {
		return r
	}
	if !rs.loaded {
		rs.loaded = true
		ctx, cancel := context.WithTimeout(rs.ctx, 2*time.Second)
		if kinds, err := rs.c.Kinds(ctx); err == nil {
			rs.kinds = make(map[schema.GroupKind]cluster.Kind, len(kinds))
			for _, k := range kinds {
				rs.kinds[schema.GroupKind{Group: k.Group, Kind: k.Kind}] = k
			}
		}
		cancel()
	}
	if k, ok := rs.kinds[schema.GroupKind{Group: gv.Group, Kind: kind}]; ok {
		if !k.Namespaced {
			namespace = ""
		}
		version := gv.Version
		if version == "" {
			version = k.Version
		}
		return Ref{Group: k.Group, Version: version, Resource: k.Resource, Kind: kind, Namespace: namespace, Name: name}
	}
	return Ref{Group: gv.Group, Version: gv.Version, Resource: guessResource(kind), Kind: kind, Namespace: namespace, Name: name}
}

// guessResource is the usual plural of a kind, for kinds discovery does not
// know (any more).
func guessResource(kind string) string {
	k := strings.ToLower(kind)
	switch {
	case k == "":
		return ""
	case strings.HasSuffix(k, "s"), strings.HasSuffix(k, "x"), strings.HasSuffix(k, "ch"), strings.HasSuffix(k, "sh"):
		return k + "es"
	case strings.HasSuffix(k, "y") && len(k) > 1 && !strings.ContainsRune("aeiou", rune(k[len(k)-2])):
		return k[:len(k)-1] + "ies"
	}
	return k + "s"
}

func gvrOf(r Ref) schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: r.Group, Version: r.Version, Resource: r.Resource}
}

// typedAs returns obj as the typed *T, converting an unstructured object.
func typedAs[T any](obj runtime.Object) (*T, bool) {
	if t, ok := any(obj).(*T); ok {
		return t, true
	}
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return nil, false
	}
	t := new(T)
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, t); err != nil {
		return nil, false
	}
	return t, true
}

// objectMap returns the object as a JSON-shaped map the caller may modify.
// obj must already be a copy (cluster.List/GetObject return copies).
func objectMap(obj runtime.Object) (map[string]any, error) {
	if u, ok := obj.(*unstructured.Unstructured); ok {
		return u.Object, nil
	}
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	if gvk := obj.GetObjectKind().GroupVersionKind(); gvk.Kind != "" {
		m["apiVersion"], m["kind"] = gvk.GroupVersion().String(), gvk.Kind
	}
	return m, nil
}

func accessor(obj runtime.Object) (metav1.Object, bool) {
	m, err := meta.Accessor(obj)
	return m, err == nil
}

// controllerOf returns the controller owner reference, else the first one.
func controllerOf(m metav1.Object) *metav1.OwnerReference {
	refs := m.GetOwnerReferences()
	for i := range refs {
		if refs[i].Controller != nil && *refs[i].Controller {
			return &refs[i]
		}
	}
	if len(refs) > 0 {
		return &refs[0]
	}
	return nil
}

// ownedBy reports whether m has an owner reference to uid.
func ownedBy(m metav1.Object, uid string) bool {
	if uid == "" {
		return false
	}
	for _, r := range m.GetOwnerReferences() {
		if string(r.UID) == uid {
			return true
		}
	}
	return false
}

// podTerminated reports whether a pod no longer holds resources.
func podTerminated(p *corev1.Pod) bool {
	return p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed
}

// since is when obj entered its current (bad or warn) state, as far as its
// conditions tell; else its creation time.
func since(obj runtime.Object) time.Time {
	var latest time.Time
	bump := func(t time.Time) {
		if t.After(latest) {
			latest = t
		}
	}
	switch o := obj.(type) {
	case *corev1.Pod:
		for _, c := range o.Status.Conditions {
			if c.Status != corev1.ConditionTrue {
				bump(c.LastTransitionTime.Time)
			}
		}
	case *corev1.Node:
		for _, c := range o.Status.Conditions {
			bad := c.Status == corev1.ConditionTrue
			if c.Type == corev1.NodeReady {
				bad = !bad
			}
			if bad {
				bump(c.LastTransitionTime.Time)
			}
		}
	case *appsv1.Deployment:
		for _, c := range o.Status.Conditions {
			if c.Status != corev1.ConditionTrue {
				bump(c.LastTransitionTime.Time)
			}
		}
	case *batchv1.Job:
		for _, c := range o.Status.Conditions {
			if c.Type == batchv1.JobFailed && c.Status == corev1.ConditionTrue {
				bump(c.LastTransitionTime.Time)
			}
		}
	case *batchv1.CronJob:
		if t := o.Status.LastScheduleTime; t != nil {
			bump(t.Time)
		}
	}
	if latest.IsZero() {
		if m, ok := accessor(obj); ok {
			latest = m.GetCreationTimestamp().Time
		}
	}
	return latest
}

// sinceIn is since for a cached object. A StatefulSet or DaemonSet has no
// condition that dates its failure: the pod of its own that has been failing
// the longest does.
func sinceIn(t *cluster.Triage, o cachedObject) time.Time {
	var oldest time.Time
	switch o.obj.(type) {
	case *appsv1.StatefulSet, *appsv1.DaemonSet:
		pods, err := t.Pods().Pods(o.meta.GetNamespace()).List(labels.Everything())
		if err != nil {
			break
		}
		for _, p := range pods {
			if !ownedBy(p, string(o.meta.GetUID())) || podReady(p) {
				continue
			}
			if s := since(p); oldest.IsZero() || s.Before(oldest) {
				oldest = s
			}
		}
	}
	if oldest.IsZero() {
		return since(o.obj)
	}
	return oldest
}

func podReady(p *corev1.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// statusOf is obj's display status as every screen shows it: status.OfOwned
// fed from c's caches with what obj owns (a StatefulSet's pods, a CronJob's
// Jobs). It never contacts the API server.
func statusOf(c *cluster.Cluster, obj runtime.Object, now time.Time) status.Status {
	var owned status.Owned
	switch o := obj.(type) {
	case *appsv1.StatefulSet:
		if pods, err := c.Triage().Pods().Pods(o.Namespace).List(labels.Everything()); err == nil {
			for _, p := range pods {
				if ownedBy(p, string(o.UID)) {
					owned.Pods = append(owned.Pods, p)
				}
			}
		}
	case *batchv1.CronJob:
		if jobs, err := c.Triage().Jobs().Jobs(o.Namespace).List(labels.Everything()); err == nil {
			for _, j := range jobs {
				if ownedBy(j, string(o.UID)) {
					owned.Jobs = append(owned.Jobs, j)
				}
			}
		}
	default:
		return status.Of(obj, now)
	}
	return status.OfOwned(obj, owned, now)
}

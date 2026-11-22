// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/amaze-labs/KubeMaze/internal/cluster"
	"github.com/amaze-labs/KubeMaze/internal/status"
)

// maxRelatedPerRel bounds each group of related objects.
const maxRelatedPerRel = 100

// Relations, from the shown object's point of view.
const (
	relSelectedBy = "selected-by" // Pod → Service selecting it
	relMounts     = "mounts"      // Pod → PVC / ConfigMap / Secret volume
	relUses       = "uses"        // Pod → ConfigMap / Secret in env
	relRunsOn     = "runs-on"     // Pod → Node
	relOwns       = "owns"        // Deployment → ReplicaSet, CronJob → Job
	relRuns       = "runs"        // workload → its Pods
	relSelects    = "selects"     // Service → Pod
	relBoundTo    = "bound-to"    // PVC → PV
	relUsedBy     = "used-by"     // PVC → Pod
)

type relatedList struct {
	items []Related
	count map[string]int
	seen  map[Ref]bool
	now   time.Time
}

func (l *relatedList) add(rel string, ref Ref, obj runtime.Object) {
	if ref.Name == "" || l.seen[ref] || l.count[rel] >= maxRelatedPerRel {
		return
	}
	l.seen[ref] = true
	l.count[rel]++
	item := Related{Rel: rel, Ref: ref}
	if obj != nil {
		st := status.Of(obj, l.now)
		item.Status = &st
	}
	l.items = append(l.items, item)
}

func (l *relatedList) builtin(rel, kind, ns, name string, obj runtime.Object) {
	if r, ok := status.BuiltinRef(kind, ns, name); ok {
		l.add(rel, r, obj)
	}
}

// related computes the objects linked to obj, from the triage caches where
// possible; each on-demand lookup is bounded by relatedTimeout and skipped
// silently on error.
func (a *API) related(ctx context.Context, c *cluster.Cluster, obj runtime.Object, now time.Time) []Related {
	l := &relatedList{count: map[string]int{}, seen: map[Ref]bool{}, now: now}
	switch kindOf(obj) {
	case schema.GroupKind{Kind: "Pod"}:
		if p, ok := typedAs[corev1.Pod](obj); ok {
			podRelated(ctx, c, l, p)
		}
	case schema.GroupKind{Group: "apps", Kind: "Deployment"}:
		if d, ok := typedAs[appsv1.Deployment](obj); ok {
			deploymentRelated(ctx, c, l, d)
		}
	case schema.GroupKind{Group: "apps", Kind: "ReplicaSet"},
		schema.GroupKind{Group: "apps", Kind: "StatefulSet"},
		schema.GroupKind{Group: "apps", Kind: "DaemonSet"},
		schema.GroupKind{Group: "batch", Kind: "Job"}:
		if m, ok := accessor(obj); ok {
			ownedPods(c, l, m.GetNamespace(), map[string]bool{string(m.GetUID()): true})
		}
	case schema.GroupKind{Group: "batch", Kind: "CronJob"}:
		if cj, ok := typedAs[batchv1.CronJob](obj); ok {
			if jobs, err := c.Triage().Jobs().Jobs(cj.Namespace).List(labels.Everything()); err == nil {
				for _, j := range jobs {
					if ownedBy(j, string(cj.UID)) {
						l.builtin(relOwns, "Job", j.Namespace, j.Name, j)
					}
				}
			}
		}
	case schema.GroupKind{Kind: "Service"}:
		if s, ok := typedAs[corev1.Service](obj); ok && len(s.Spec.Selector) > 0 {
			sel := labels.SelectorFromSet(s.Spec.Selector)
			if pods, err := c.Triage().Pods().Pods(s.Namespace).List(sel); err == nil {
				for _, p := range pods {
					l.builtin(relSelects, "Pod", p.Namespace, p.Name, p)
				}
			}
		}
	case schema.GroupKind{Kind: "PersistentVolumeClaim"}:
		if pvc, ok := typedAs[corev1.PersistentVolumeClaim](obj); ok {
			l.builtin(relBoundTo, "PersistentVolume", "", pvc.Spec.VolumeName, nil)
			if pods, err := c.Triage().Pods().Pods(pvc.Namespace).List(labels.Everything()); err == nil {
				for _, p := range pods {
					for _, v := range p.Spec.Volumes {
						if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == pvc.Name {
							l.builtin(relUsedBy, "Pod", p.Namespace, p.Name, p)
						}
					}
				}
			}
		}
	}
	return orEmpty(l.items)
}

func kindOf(obj runtime.Object) schema.GroupKind {
	return obj.GetObjectKind().GroupVersionKind().GroupKind()
}

func podRelated(ctx context.Context, c *cluster.Cluster, l *relatedList, p *corev1.Pod) {
	ns := p.Namespace
	if p.Spec.NodeName != "" {
		var nodeObj runtime.Object
		if n, err := c.Triage().Nodes().Get(p.Spec.NodeName); err == nil {
			nodeObj = n
		}
		l.builtin(relRunsOn, "Node", "", p.Spec.NodeName, nodeObj)
	}
	// Services are on demand: bounded, and skipped on any error.
	sub, cancel := context.WithTimeout(ctx, relatedTimeout)
	svcs, _, err := c.List(sub, gvrServices, ns)
	cancel()
	if err == nil {
		podLabels := labels.Set(p.Labels)
		for _, o := range svcs {
			s, ok := typedAs[corev1.Service](o)
			if !ok || len(s.Spec.Selector) == 0 {
				continue
			}
			if labels.SelectorFromSet(s.Spec.Selector).Matches(podLabels) {
				l.builtin(relSelectedBy, "Service", ns, s.Name, s)
			}
		}
	}
	for _, v := range p.Spec.Volumes {
		switch {
		case v.PersistentVolumeClaim != nil:
			l.builtin(relMounts, "PersistentVolumeClaim", ns, v.PersistentVolumeClaim.ClaimName, nil)
		case v.ConfigMap != nil:
			l.builtin(relMounts, "ConfigMap", ns, v.ConfigMap.Name, nil)
		case v.Secret != nil:
			l.builtin(relMounts, "Secret", ns, v.Secret.SecretName, nil)
		case v.Projected != nil:
			for _, src := range v.Projected.Sources {
				if src.ConfigMap != nil {
					l.builtin(relMounts, "ConfigMap", ns, src.ConfigMap.Name, nil)
				}
				if src.Secret != nil {
					l.builtin(relMounts, "Secret", ns, src.Secret.Name, nil)
				}
			}
		}
	}
	containers := append(append([]corev1.Container{}, p.Spec.InitContainers...), p.Spec.Containers...)
	for _, ct := range containers {
		for _, ef := range ct.EnvFrom {
			if ef.ConfigMapRef != nil {
				l.builtin(relUses, "ConfigMap", ns, ef.ConfigMapRef.Name, nil)
			}
			if ef.SecretRef != nil {
				l.builtin(relUses, "Secret", ns, ef.SecretRef.Name, nil)
			}
		}
		for _, e := range ct.Env {
			if e.ValueFrom == nil {
				continue
			}
			if r := e.ValueFrom.ConfigMapKeyRef; r != nil {
				l.builtin(relUses, "ConfigMap", ns, r.Name, nil)
			}
			if r := e.ValueFrom.SecretKeyRef; r != nil {
				l.builtin(relUses, "Secret", ns, r.Name, nil)
			}
		}
	}
}

func deploymentRelated(ctx context.Context, c *cluster.Cluster, l *relatedList, d *appsv1.Deployment) {
	owners := map[string]bool{}
	sub, cancel := context.WithTimeout(ctx, relatedTimeout)
	rsets, _, err := c.List(sub, gvrReplicaSets, d.Namespace)
	cancel()
	if err == nil {
		for _, o := range rsets {
			m, ok := accessor(o)
			if !ok || !ownedBy(m, string(d.UID)) {
				continue
			}
			owners[string(m.GetUID())] = true
			l.builtin(relOwns, "ReplicaSet", m.GetNamespace(), m.GetName(), o)
		}
		ownedPods(c, l, d.Namespace, owners)
		return
	}
	// Without the ReplicaSets, fall back on the selector.
	if d.Spec.Selector == nil {
		return
	}
	sel, err := metav1.LabelSelectorAsSelector(d.Spec.Selector)
	if err != nil {
		return
	}
	if pods, err := c.Triage().Pods().Pods(d.Namespace).List(sel); err == nil {
		for _, p := range pods {
			l.builtin(relRuns, "Pod", p.Namespace, p.Name, p)
		}
	}
}

// ownedPods adds the cached pods of ns owned by one of the given UIDs.
func ownedPods(c *cluster.Cluster, l *relatedList, ns string, uids map[string]bool) {
	if len(uids) == 0 {
		return
	}
	pods, err := c.Triage().Pods().Pods(ns).List(labels.Everything())
	if err != nil {
		return
	}
	for _, p := range pods {
		for _, or := range p.OwnerReferences {
			if uids[string(or.UID)] {
				l.builtin(relRuns, "Pod", p.Namespace, p.Name, p)
				break
			}
		}
	}
}

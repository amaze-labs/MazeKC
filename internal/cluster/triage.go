// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"context"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes/scheme"
	appslisters "k8s.io/client-go/listers/apps/v1"
	batchlisters "k8s.io/client-go/listers/batch/v1"
	corelisters "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"
)

// triageKind is one kind of the triage set, always cached.
type triageKind struct {
	gvr        schema.GroupVersionResource
	kind       string
	namespaced bool
}

var triageKinds = []triageKind{
	{schema.GroupVersionResource{Version: "v1", Resource: "nodes"}, "Node", false},
	{schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}, "Namespace", false},
	{schema.GroupVersionResource{Version: "v1", Resource: "pods"}, "Pod", true},
	{schema.GroupVersionResource{Version: "v1", Resource: "events"}, "Event", true},
	{schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}, "Deployment", true},
	{schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "statefulsets"}, "StatefulSet", true},
	{schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "daemonsets"}, "DaemonSet", true},
	{schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "jobs"}, "Job", true},
	{schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "cronjobs"}, "CronJob", true},
}

var triageByGVR = func() map[schema.GroupVersionResource]triageKind {
	m := make(map[schema.GroupVersionResource]triageKind, len(triageKinds))
	for _, k := range triageKinds {
		m[k.gvr] = k
	}
	return m
}()

// Triage is the set of kinds every cluster always caches with typed
// informers. Objects from the listers are shared with the cache and have no
// TypeMeta: never mutate them (DeepCopy first).
type Triage struct {
	c         *Cluster
	factory   informers.SharedInformerFactory
	informers map[schema.GroupVersionResource]cache.SharedIndexInformer

	pods         corelisters.PodLister
	nodes        corelisters.NodeLister
	namespaces   corelisters.NamespaceLister
	events       corelisters.EventLister
	deployments  appslisters.DeploymentLister
	statefulSets appslisters.StatefulSetLister
	daemonSets   appslisters.DaemonSetLister
	jobs         batchlisters.JobLister
	cronJobs     batchlisters.CronJobLister

	mu sync.Mutex
	// forbiddenAt holds, for each kind whose list was refused, the informer's
	// resource version at the time: the kind stays forbidden until a list
	// succeeds and moves it.
	forbiddenAt map[schema.GroupVersionResource]string
	// rv returns an informer's last synced resource version (replaced in tests).
	rv func(schema.GroupVersionResource) string
}

func newTriage(c *Cluster) *Triage {
	f := informers.NewSharedInformerFactoryWithOptions(c.kube, 0, informers.WithTransform(dropManagedFields))
	t := &Triage{
		c:            c,
		factory:      f,
		informers:    map[schema.GroupVersionResource]cache.SharedIndexInformer{},
		pods:         f.Core().V1().Pods().Lister(),
		nodes:        f.Core().V1().Nodes().Lister(),
		namespaces:   f.Core().V1().Namespaces().Lister(),
		events:       f.Core().V1().Events().Lister(),
		deployments:  f.Apps().V1().Deployments().Lister(),
		statefulSets: f.Apps().V1().StatefulSets().Lister(),
		daemonSets:   f.Apps().V1().DaemonSets().Lister(),
		jobs:         f.Batch().V1().Jobs().Lister(),
		cronJobs:     f.Batch().V1().CronJobs().Lister(),
		forbiddenAt:  map[schema.GroupVersionResource]string{},
	}
	t.rv = func(gvr schema.GroupVersionResource) string { return t.informers[gvr].LastSyncResourceVersion() }
	for _, k := range triageKinds {
		gi, err := f.ForResource(k.gvr)
		if err != nil {
			panic("cluster: triage kind unknown to the informer factory: " + k.gvr.String())
		}
		inf := gi.Informer()
		gvr := k.gvr
		// Both only fail once the informer has started; it has not.
		_ = inf.SetWatchErrorHandler(func(_ *cache.Reflector, err error) { t.onWatchError(gvr, err) })
		// The cluster summary does not depend on events: their changes are
		// published without a summary change.
		_, _ = inf.AddEventHandler(c.changeHandlers(gvr, gvr.Resource != "events"))
		t.informers[gvr] = inf
	}
	return t
}

// Pods lists cached pods.
func (t *Triage) Pods() corelisters.PodLister { return t.pods }

// Nodes lists cached nodes.
func (t *Triage) Nodes() corelisters.NodeLister { return t.nodes }

// Namespaces lists cached namespaces.
func (t *Triage) Namespaces() corelisters.NamespaceLister { return t.namespaces }

// Events lists cached core/v1 events.
func (t *Triage) Events() corelisters.EventLister { return t.events }

// Deployments lists cached Deployments.
func (t *Triage) Deployments() appslisters.DeploymentLister { return t.deployments }

// StatefulSets lists cached StatefulSets.
func (t *Triage) StatefulSets() appslisters.StatefulSetLister { return t.statefulSets }

// DaemonSets lists cached DaemonSets.
func (t *Triage) DaemonSets() appslisters.DaemonSetLister { return t.daemonSets }

// Jobs lists cached Jobs.
func (t *Triage) Jobs() batchlisters.JobLister { return t.jobs }

// CronJobs lists cached CronJobs.
func (t *Triage) CronJobs() batchlisters.CronJobLister { return t.cronJobs }

// onWatchError records a 403 on a triage kind and hands every error on to
// the cluster's handler (which logs a 403 once per episode).
func (t *Triage) onWatchError(gvr schema.GroupVersionResource, err error) {
	if apierrors.IsForbidden(err) {
		rv := t.rv(gvr)
		t.mu.Lock()
		old, marked := t.forbiddenAt[gvr]
		t.forbiddenAt[gvr] = rv
		t.mu.Unlock()
		if marked && old != rv {
			// It recovered (a list succeeded) since the last 403: new episode.
			t.c.clearWarned(gvr)
		}
	}
	t.c.watchError(gvr, err)
}

// isForbidden reports whether the last list of a triage kind was refused. A
// kind whose resource version moved since has recovered: its mark is cleared
// and its next 403 will be logged again.
func (t *Triage) isForbidden(gvr schema.GroupVersionResource) bool {
	if _, ok := t.informers[gvr]; !ok {
		return false
	}
	rv := t.rv(gvr)
	t.mu.Lock()
	old, marked := t.forbiddenAt[gvr]
	recovered := marked && old != rv
	if recovered {
		delete(t.forbiddenAt, gvr)
	}
	t.mu.Unlock()
	if recovered {
		t.c.clearWarned(gvr)
	}
	return marked && !recovered
}

// allSynced reports whether every triage informer has synced or is forbidden
// (a forbidden kind never syncs and must not hold the others hostage).
func (t *Triage) allSynced() bool {
	for gvr, inf := range t.informers {
		if !inf.HasSynced() && !t.isForbidden(gvr) {
			return false
		}
	}
	return true
}

// watchSync flips Health().Synced once the triage set has synced and
// announces it with a summary change.
func (c *Cluster) watchSync(ctx context.Context) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if c.triage.allSynced() {
			c.synced.Store(true)
			c.publishSummary()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// typed returns a deep copy of a cached object with its apiVersion/kind set.
func (t *Triage) typed(gvr schema.GroupVersionResource, obj any) runtime.Object {
	ro := obj.(runtime.Object).DeepCopyObject()
	ro.GetObjectKind().SetGroupVersionKind(gvr.GroupVersion().WithKind(triageByGVR[gvr].kind))
	return ro
}

func (t *Triage) live(gvr schema.GroupVersionResource) bool {
	return t.informers[gvr].HasSynced() && !t.c.knownUnreachable()
}

func (t *Triage) list(gvr schema.GroupVersionResource, namespace string) ([]runtime.Object, bool, error) {
	if t.isForbidden(gvr) {
		return nil, false, t.c.forbiddenError(gvr, false)
	}
	idx := t.informers[gvr].GetIndexer()
	var items []any
	if namespace == "" {
		items = idx.List()
	} else {
		var err error
		if items, err = idx.ByIndex(cache.NamespaceIndex, namespace); err != nil {
			return nil, false, err
		}
	}
	out := make([]runtime.Object, 0, len(items))
	for _, it := range items {
		out = append(out, t.typed(gvr, it))
	}
	return out, t.live(gvr), nil
}

func (t *Triage) get(ctx context.Context, gvr schema.GroupVersionResource, namespace, name string) (runtime.Object, error) {
	inf := t.informers[gvr]
	key := name
	if namespace != "" {
		key = namespace + "/" + name
	}
	if t.isForbidden(gvr) {
		return nil, t.c.forbiddenError(gvr, false)
	}
	if it, ok, err := inf.GetIndexer().GetByKey(key); err == nil && ok {
		return t.typed(gvr, it), nil
	}
	if inf.HasSynced() {
		return nil, apierrors.NewNotFound(gvr.GroupResource(), name)
	}
	// Not synced yet: ask the API server directly.
	if t.c.knownUnreachable() {
		return nil, ErrUnreachable
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	u, err := t.c.dyn.Resource(gvr).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, t.c.requestError(gvr, err, false)
	}
	gvk := gvr.GroupVersion().WithKind(triageByGVR[gvr].kind)
	obj, err := scheme.Scheme.New(gvk)
	if err != nil {
		return nil, err
	}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, obj); err != nil {
		return nil, err
	}
	obj.GetObjectKind().SetGroupVersionKind(gvk)
	if _, err := dropManagedFields(obj); err != nil {
		return nil, err
	}
	return obj, nil
}

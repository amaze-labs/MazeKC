// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/tools/cache"
)

// LeaseIdle is how long an on-demand informer lives without a request.
const LeaseIdle = 5 * time.Minute

var (
	// syncWait bounds how long a List waits for a new informer's first sync
	// before falling back to a direct list.
	syncWait = 6 * time.Second
	// syncReserve is the part of the caller's deadline kept for that direct
	// list: a slow informer must not use up the whole request.
	syncReserve = 4 * time.Second
	// reapEvery is how often idle informers are looked for.
	reapEvery = 30 * time.Second
)

// forbiddenRetry is how long a 403 on an on-demand kind is trusted before
// List asks the API server again.
const forbiddenRetry = time.Minute

// onDemand holds the dynamic informers started for non-triage kinds, each
// with a lease that every List/GetObject renews. Informers start only between
// Cluster.Start and the end of its context: before, nothing would reap them;
// after, nothing would stop them. Outside that window List lists directly.
type onDemand struct {
	c       *Cluster
	mu      sync.Mutex
	m       map[schema.GroupVersionResource]*leased
	started bool
	closed  bool
	// hold, when set (tests only), delays every informer's Run until it is
	// closed: a test can then observe the reads made before the first sync.
	hold chan struct{}
}

type leased struct {
	gvr       schema.GroupVersionResource
	inf       cache.SharedIndexInformer
	stop      chan struct{}
	stopOnce  sync.Once
	lastUsed  time.Time // guarded by onDemand.mu
	forbidden atomic.Bool
	gone      atomic.Bool // the resource answered 404/405: it no longer exists or cannot be listed
}

func (l *leased) halt() { l.stopOnce.Do(func() { close(l.stop) }) }

// broken reports whether l will never sync and must be dropped.
func (l *leased) broken() bool { return l.forbidden.Load() || l.gone.Load() }

func (o *onDemand) start() {
	o.mu.Lock()
	o.started = true
	o.mu.Unlock()
}

// get returns the informer for gvr without renewing its lease.
func (o *onDemand) get(gvr schema.GroupVersionResource) *leased {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.m[gvr]
}

// renew renews and returns the informer for gvr, or nil when there is none.
// A broken informer is dropped instead, never renewed.
func (o *onDemand) renew(gvr schema.GroupVersionResource) *leased {
	o.mu.Lock()
	l := o.m[gvr]
	if l == nil {
		o.mu.Unlock()
		return nil
	}
	if l.broken() {
		delete(o.m, gvr)
		o.mu.Unlock()
		l.halt()
		return nil
	}
	l.lastUsed = o.c.clock.Now()
	o.mu.Unlock()
	return l
}

// acquire renews the informer for gvr, starting it if needed. It returns nil
// before Start and after shutdown.
func (o *onDemand) acquire(gvr schema.GroupVersionResource) *leased {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.started || o.closed {
		return nil
	}
	if l := o.m[gvr]; l != nil {
		l.lastUsed = o.c.clock.Now()
		return l
	}
	c := o.c
	// All namespaces: the namespace filter is applied when listing the indexer.
	inf := dynamicinformer.NewFilteredDynamicInformer(c.dyn, gvr, "", 0,
		cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc}, nil).Informer()
	l := &leased{gvr: gvr, inf: inf, stop: make(chan struct{}), lastUsed: c.clock.Now()}
	// These only fail once the informer has started; it has not.
	_ = inf.SetTransform(dropManagedFields)
	_ = inf.SetWatchErrorHandler(func(_ *cache.Reflector, err error) {
		switch {
		case apierrors.IsForbidden(err):
			l.forbidden.Store(true)
			c.markForbidden(gvr, true)
			return
		case apierrors.IsNotFound(err) || apierrors.IsMethodNotSupported(err):
			// Final: a deleted CRD or an unlistable resource never recovers
			// by retrying. Discovery is out of date.
			l.gone.Store(true)
			c.kinds.expire()
			return
		}
		c.watchError(gvr, err)
	})
	_, _ = inf.AddEventHandler(c.changeHandlers(gvr, false))
	o.m[gvr] = l
	go func(hold <-chan struct{}) {
		if hold != nil {
			select {
			case <-hold:
			case <-l.stop:
				return
			}
		}
		inf.Run(l.stop)
	}(o.hold)
	go c.announceSync(gvr, inf, l.stop)
	return l
}

// announceSync publishes one change for every namespace of gvr once inf has
// synced: a list served before (not live, from a direct list) is refetched.
// It gives up when stop closes (the lease ended or the informer was dropped).
func (c *Cluster) announceSync(gvr schema.GroupVersionResource, inf cache.SharedIndexInformer, stop <-chan struct{}) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for !inf.HasSynced() {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
	}
	c.publishKind(gvr)
}

// drop stops l and forgets it, unless it has already been replaced.
func (o *onDemand) drop(l *leased) {
	o.mu.Lock()
	if o.m[l.gvr] == l {
		delete(o.m, l.gvr)
	}
	o.mu.Unlock()
	l.halt()
}

// reap stops the informers idle for LeaseIdle or longer.
func (o *onDemand) reap() {
	now := o.c.clock.Now()
	o.mu.Lock()
	var idle []*leased
	for gvr, l := range o.m {
		if now.Sub(l.lastUsed) >= LeaseIdle {
			delete(o.m, gvr)
			idle = append(idle, l)
		}
	}
	o.mu.Unlock()
	for _, l := range idle {
		l.halt()
		o.c.log.Debug("on-demand informer stopped", "resource", l.gvr.String())
	}
}

// stopAll stops every informer and refuses new ones.
func (o *onDemand) stopAll() {
	o.mu.Lock()
	o.closed = true
	all := o.m
	o.m = map[schema.GroupVersionResource]*leased{}
	o.mu.Unlock()
	for _, l := range all {
		l.halt()
	}
}

// reaper reaps idle informers until ctx is done, then stops them all.
func (c *Cluster) reaper(ctx context.Context) {
	tick := time.NewTicker(reapEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			c.ondemand.stopAll()
			return
		case <-tick.C:
			c.ondemand.reap()
		}
	}
}

// fromIndexer returns deep copies of the objects of l in namespace ("" = all).
func fromIndexer(l *leased, namespace string) ([]runtime.Object, error) {
	idx := l.inf.GetIndexer()
	var items []any
	if namespace == "" {
		items = idx.List()
	} else {
		var err error
		if items, err = idx.ByIndex(cache.NamespaceIndex, namespace); err != nil {
			return nil, err
		}
	}
	out := make([]runtime.Object, 0, len(items))
	for _, it := range items {
		out = append(out, it.(runtime.Object).DeepCopyObject())
	}
	return out, nil
}

func (o *onDemand) list(ctx context.Context, gvr schema.GroupVersionResource, namespace string) ([]runtime.Object, bool, error) {
	c := o.c
	if at, ok := c.forbiddenSince(gvr); ok && c.clock.Now().Sub(at) < forbiddenRetry {
		return nil, false, c.forbiddenError(gvr, false)
	}
	if c.knownUnreachable() {
		// Serve the last known state, never as live; don't start informers
		// (or wait 10 s) for a cluster that does not answer.
		if l := o.renew(gvr); l != nil && l.inf.HasSynced() {
			objs, err := fromIndexer(l, namespace)
			return objs, false, err
		}
		return nil, false, ErrUnreachable
	}
	l := o.acquire(gvr)
	if l == nil {
		return o.directList(ctx, gvr, namespace)
	}
	timeout := time.NewTimer(max(syncBudget(ctx), 0))
	defer timeout.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if l.forbidden.Load() {
			o.drop(l)
			return nil, false, c.forbiddenError(gvr, true)
		}
		if l.gone.Load() {
			o.drop(l)
			return nil, false, unknownKind(gvr)
		}
		if l.inf.HasSynced() {
			c.clearForbidden(gvr)
			objs, err := fromIndexer(l, namespace)
			return objs, !c.knownUnreachable(), err
		}
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-timeout.C:
			// The informer keeps trying in the background; answer now.
			return o.directList(ctx, gvr, namespace)
		case <-tick.C:
		}
	}
}

// syncBudget is how long List may wait for a first sync: syncWait, or less
// so that syncReserve of the caller's deadline is left for a direct list.
func syncBudget(ctx context.Context) time.Duration {
	wait := syncWait
	if dl, ok := ctx.Deadline(); ok {
		wait = min(wait, time.Until(dl)-syncReserve)
	}
	return wait
}

func (o *onDemand) directList(ctx context.Context, gvr schema.GroupVersionResource, namespace string) ([]runtime.Object, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	list, err := o.c.dyn.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{})
	if apierrors.IsNotFound(err) || apierrors.IsMethodNotSupported(err) {
		o.c.kinds.expire()
		return nil, false, unknownKind(gvr)
	}
	if err != nil {
		return nil, false, o.c.requestError(gvr, err, true)
	}
	o.c.clearForbidden(gvr)
	out := make([]runtime.Object, 0, len(list.Items))
	for i := range list.Items {
		u := &list.Items[i]
		u.SetManagedFields(nil)
		out = append(out, u)
	}
	return out, false, nil
}

// getObject returns one object of an on-demand kind. Like List, it keeps
// (or starts) the kind's informer, so the next request for the kind (a
// refetch, the owner walk of another pod) is served from memory; until the
// informer has synced, the object is read with a list restricted to its
// name. MazeKC never needs the get verb.
//
// Secrets are the exception: opening one must not hold every Secret of the
// cluster in memory, so getObject never starts (or renews) their informer.
// It reads the one Secret with a list restricted to its name, or from the
// informer of the Secrets list when that one is running and synced.
func (o *onDemand) getObject(ctx context.Context, gvr schema.GroupVersionResource, namespace, name string) (runtime.Object, error) {
	c := o.c
	if gvr == secretsGVR {
		return o.getSecret(ctx, namespace, name)
	}
	if c.knownUnreachable() {
		if l := o.renew(gvr); l != nil && l.inf.HasSynced() {
			return fromKey(l, gvr, namespace, name)
		}
		return nil, ErrUnreachable
	}
	var l *leased
	// A kind refused cluster-wide may still be listable in one namespace
	// (a namespaced Role): skip the informer, try the namespace.
	if at, refused := c.forbiddenSince(gvr); !refused || c.clock.Now().Sub(at) >= forbiddenRetry {
		l = o.acquire(gvr)
	}
	if l != nil && l.broken() {
		o.drop(l)
		l = nil
	}
	if l != nil && l.inf.HasSynced() {
		return fromKey(l, gvr, namespace, name)
	}
	u, err := c.listByName(ctx, gvr, namespace, name)
	if err != nil {
		return nil, c.requestError(gvr, err, false)
	}
	return u, nil
}

var secretsGVR = schema.GroupVersionResource{Version: "v1", Resource: "secrets"}

// getSecret reads one Secret without starting or renewing the Secrets
// informer: from it when the Secrets list keeps it synced, else with a list
// restricted to its name.
func (o *onDemand) getSecret(ctx context.Context, namespace, name string) (runtime.Object, error) {
	c := o.c
	if l := o.get(secretsGVR); l != nil && !l.broken() && l.inf.HasSynced() {
		return fromKey(l, secretsGVR, namespace, name)
	}
	if c.knownUnreachable() {
		return nil, ErrUnreachable
	}
	u, err := c.listByName(ctx, secretsGVR, namespace, name)
	if err != nil {
		return nil, c.requestError(secretsGVR, err, false)
	}
	return u, nil
}

// fromKey returns a deep copy of one object of l's synced cache.
func fromKey(l *leased, gvr schema.GroupVersionResource, namespace, name string) (runtime.Object, error) {
	key := name
	if namespace != "" {
		key = namespace + "/" + name
	}
	it, ok, err := l.inf.GetIndexer().GetByKey(key)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apierrors.NewNotFound(gvr.GroupResource(), name)
	}
	return it.(runtime.Object).DeepCopyObject(), nil
}

// listByName reads one object with a list restricted to its name
// (fieldSelector metadata.name=<name>, in its namespace): the reader role
// grants list and watch, not get. No such object is a NotFound error; a
// resource the API server no longer serves is ErrUnknownKind.
func (c *Cluster) listByName(ctx context.Context, gvr schema.GroupVersionResource, namespace, name string) (*unstructured.Unstructured, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	list, err := c.dyn.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{
		FieldSelector: fields.OneTermEqualSelector("metadata.name", name).String(),
	})
	if apierrors.IsNotFound(err) || apierrors.IsMethodNotSupported(err) {
		c.kinds.expire()
		return nil, unknownKind(gvr)
	}
	if err != nil {
		return nil, err
	}
	// Filter again: the selector is the server's job, but trust nothing.
	for i := range list.Items {
		u := &list.Items[i]
		if u.GetName() == name && u.GetNamespace() == namespace {
			u.SetManagedFields(nil)
			return u, nil
		}
	}
	return nil, apierrors.NewNotFound(gvr.GroupResource(), name)
}

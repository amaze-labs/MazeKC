// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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
	syncWait = 10 * time.Second
	// reapEvery is how often idle informers are looked for.
	reapEvery = 30 * time.Second
)

// onDemand holds the dynamic informers started for non-triage kinds, each
// with a lease that every List/GetObject renews.
type onDemand struct {
	c      *Cluster
	mu     sync.Mutex
	m      map[schema.GroupVersionResource]*leased
	closed bool
}

type leased struct {
	gvr       schema.GroupVersionResource
	inf       cache.SharedIndexInformer
	stop      chan struct{}
	stopOnce  sync.Once
	lastUsed  time.Time // guarded by onDemand.mu
	forbidden atomic.Bool
}

func (l *leased) halt() { l.stopOnce.Do(func() { close(l.stop) }) }

// get returns the informer for gvr without renewing its lease.
func (o *onDemand) get(gvr schema.GroupVersionResource) *leased {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.m[gvr]
}

// renew renews and returns the informer for gvr, or nil when there is none.
func (o *onDemand) renew(gvr schema.GroupVersionResource) *leased {
	o.mu.Lock()
	defer o.mu.Unlock()
	l := o.m[gvr]
	if l != nil {
		l.lastUsed = o.c.clock.Now()
	}
	return l
}

// acquire renews the informer for gvr, starting it if needed. It returns nil
// once the cluster has shut down.
func (o *onDemand) acquire(gvr schema.GroupVersionResource) *leased {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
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
		if apierrors.IsForbidden(err) {
			l.forbidden.Store(true)
			c.markForbidden(gvr, true)
			return
		}
		c.watchError(gvr, err)
	})
	_, _ = inf.AddEventHandler(c.changeHandlers(gvr, false))
	o.m[gvr] = l
	go inf.Run(l.stop)
	return l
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
	if c.knownUnreachable() {
		// Serve the last known state, never as live; don't start informers
		// (or wait 10 s) for a cluster that does not answer.
		if l := o.renew(gvr); l != nil && l.inf.HasSynced() && !l.forbidden.Load() {
			objs, err := fromIndexer(l, namespace)
			return objs, false, err
		}
		return nil, false, ErrUnreachable
	}
	l := o.acquire(gvr)
	if l == nil {
		return o.directList(ctx, gvr, namespace)
	}
	timeout := time.NewTimer(syncWait)
	defer timeout.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if l.forbidden.Load() {
			o.drop(l)
			return nil, false, c.forbiddenError(gvr, true)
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

func (o *onDemand) directList(ctx context.Context, gvr schema.GroupVersionResource, namespace string) ([]runtime.Object, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	list, err := o.c.dyn.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{})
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

func (o *onDemand) getObject(ctx context.Context, gvr schema.GroupVersionResource, namespace, name string) (runtime.Object, error) {
	if l := o.renew(gvr); l != nil && l.inf.HasSynced() && !l.forbidden.Load() {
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
	if o.c.knownUnreachable() {
		return nil, ErrUnreachable
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	u, err := o.c.dyn.Resource(gvr).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, o.c.requestError(gvr, err, false)
	}
	u.SetManagedFields(nil)
	return u, nil
}

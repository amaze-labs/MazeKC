// SPDX-License-Identifier: AGPL-3.0-or-later

// Package cluster holds the connections to the configured Kubernetes clusters:
// discovery, a health probe, a metrics poll, typed informers for the triage
// set (always cached) and dynamic informers for every other kind (started on
// demand, stopped after LeaseIdle without requests), plus the change bus.
//
// Everything here is read-only by construction: the only calls made are list,
// watch and the pods/log subresource (plus the discovery and /version
// endpoints). A single object is read with a list restricted to its name, so
// the credentials never need the get verb, which in a wildcard role would
// also reach subresources such as nodes/proxy.
package cluster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
	"k8s.io/utils/clock"
)

var (
	// ErrForbidden is returned when the credentials may not list a kind.
	ErrForbidden = errors.New("forbidden")
	// ErrUnknownKind is returned by Resolve for a resource discovery does not know.
	ErrUnknownKind = errors.New("unknown kind")
	// ErrUnreachable is returned for an uncached request to a cluster whose
	// last health probe failed.
	ErrUnreachable = errors.New("cluster unreachable")
)

// requestTimeout bounds every direct (uncached) request to an API server.
const requestTimeout = 10 * time.Second

// Cluster is one configured cluster and everything MazeKC knows about it.
// Its methods are safe for concurrent use.
type Cluster struct {
	name, color, context string
	log                  *slog.Logger
	bus                  *Bus
	clock                clock.PassiveClock

	kube         kubernetes.Interface
	dyn          dynamic.Interface
	disc         discovery.DiscoveryInterface
	versionProbe discovery.ServerVersionInterface
	// fetchRaw reads an absolute API path with query parameters (used for
	// metrics.k8s.io, always on a collection: the RBAC verb is list).
	fetchRaw func(ctx context.Context, path string, query url.Values) ([]byte, error)

	triage   *Triage
	ondemand *onDemand
	kinds    discoveryCache

	healthMu sync.RWMutex
	health   Health
	probed   bool
	synced   atomic.Bool

	usageMu   sync.RWMutex
	nodeUsage map[string]Usage

	forbiddenMu sync.Mutex
	forbidden   map[schema.GroupVersionResource]time.Time // on-demand kinds: when the last 403 came
	warned      map[schema.GroupVersionResource]bool      // forbidden already logged

	startOnce sync.Once
}

type clusterDeps struct {
	name, color, context string
	kube                 kubernetes.Interface
	dyn                  dynamic.Interface
	disc                 discovery.DiscoveryInterface
	versionProbe         discovery.ServerVersionInterface
	fetchRaw             func(ctx context.Context, path string, query url.Values) ([]byte, error)
	bus                  *Bus
	log                  *slog.Logger
}

func newCluster(d clusterDeps) *Cluster {
	c := &Cluster{
		name:         d.name,
		color:        d.color,
		context:      d.context,
		log:          d.log.With("cluster", d.name),
		bus:          d.bus,
		clock:        clock.RealClock{},
		kube:         d.kube,
		dyn:          d.dyn,
		disc:         d.disc,
		versionProbe: d.versionProbe,
		fetchRaw:     d.fetchRaw,
		forbidden:    map[schema.GroupVersionResource]time.Time{},
		warned:       map[schema.GroupVersionResource]bool{},
	}
	c.triage = newTriage(c)
	c.ondemand = &onDemand{c: c, m: map[schema.GroupVersionResource]*leased{}}
	return c
}

// newClusterForTest builds a cluster around fake clients. Its metrics fetcher
// fails until a test replaces fetchRaw.
func newClusterForTest(name string, kube kubernetes.Interface, dyn dynamic.Interface, disc discovery.DiscoveryInterface) *Cluster {
	return newCluster(clusterDeps{
		name: name, color: "#8b93a7", kube: kube, dyn: dyn, disc: disc, versionProbe: disc,
		fetchRaw: func(context.Context, string, url.Values) ([]byte, error) {
			return nil, errors.New("no metrics in tests")
		},
		bus: NewBus(),
		log: slog.New(slog.DiscardHandler),
	})
}

// Start launches the triage informers, the health probe, the metrics poll
// and the lease reaper, and returns at once: an unreachable cluster never
// blocks it. Everything stops when ctx is done.
func (c *Cluster) Start(ctx context.Context) {
	c.startOnce.Do(func() {
		c.ondemand.start()
		c.triage.factory.Start(ctx.Done())
		go c.watchSync(ctx)
		go c.healthLoop(ctx)
		go c.metricsLoop(ctx)
		go c.reaper(ctx)
	})
}

// Name is the cluster's configured name.
func (c *Cluster) Name() string { return c.name }

// Color is the cluster's configured colour (#rrggbb).
func (c *Cluster) Color() string { return c.color }

// Context is the kubeconfig context in use ("" in-cluster).
func (c *Cluster) Context() string { return c.context }

// Triage returns the always-on typed informers. Objects from its listers are
// shared with the cache: never mutate them.
func (c *Cluster) Triage() *Triage { return c.triage }

// IsTriage reports whether gvr is served by the always-on typed informers.
func (c *Cluster) IsTriage(gvr schema.GroupVersionResource) bool {
	_, ok := triageByGVR[gvr]
	return ok
}

// List returns the objects of a kind, in one namespace or all ("").
// Triage kinds come typed from the cache with apiVersion/kind set; other kinds
// come from an on-demand informer (waiting for its first sync up to 6 s, less when the
// caller's deadline would leave under 4 s for a fallback)
// or, failing that, from a direct list, with live=false. The returned
// objects are copies: the caller may modify them.
//
// A kind discovery does not list, or lists without the list and watch verbs,
// is ErrUnknownKind; a kind refused with 403 is ErrForbidden (re-checked at
// most every forbiddenRetry). Before Start, List never starts informers: it
// answers with direct lists.
func (c *Cluster) List(ctx context.Context, gvr schema.GroupVersionResource, namespace string) ([]runtime.Object, bool, error) {
	if c.IsTriage(gvr) {
		return c.triage.list(gvr, namespace)
	}
	if err := c.checkVerbs(ctx, gvr, "list", "watch"); err != nil {
		return nil, false, err
	}
	return c.ondemand.list(ctx, gvr, namespace)
}

// GetObject returns one object, from the cache when it holds the kind, else
// with a list restricted to its name (fieldSelector metadata.name). An
// on-demand kind's informer is started or renewed, as by List, except for
// Secrets: reading one never caches them all. A missing
// object is a Kubernetes NotFound error. The returned object is a copy.
func (c *Cluster) GetObject(ctx context.Context, gvr schema.GroupVersionResource, namespace, name string) (runtime.Object, error) {
	if c.IsTriage(gvr) {
		return c.triage.get(ctx, gvr, namespace, name)
	}
	if err := c.checkVerbs(ctx, gvr, "list"); err != nil {
		return nil, err
	}
	return c.ondemand.getObject(ctx, gvr, namespace, name)
}

// PodLogs streams a container's log (the pods/log subresource, the only one
// MazeKC reads). The caller closes the stream.
func (c *Cluster) PodLogs(ctx context.Context, namespace, pod string, opts *corev1.PodLogOptions) (io.ReadCloser, error) {
	rc, err := c.kube.CoreV1().Pods(namespace).GetLogs(pod, opts).Stream(ctx)
	if err != nil {
		return nil, c.requestError(schema.GroupVersionResource{Version: "v1", Resource: "pods"}, err, false)
	}
	return rc, nil
}

// CachedCount returns how many objects of gvr in namespace ("" = all) the
// cluster holds in a synced cache: always for the triage set, and for an
// on-demand kind only while its informer is running. It never contacts the
// API server and never renews a lease. ok is false when the count is not
// known. A cluster-scoped kind has no object in any namespace: callers pass
// "" for it.
func (c *Cluster) CachedCount(gvr schema.GroupVersionResource, namespace string) (n int, ok bool) {
	var idx cache.Indexer
	if c.IsTriage(gvr) {
		inf := c.triage.informers[gvr]
		if c.triage.isForbidden(gvr) || !inf.HasSynced() {
			return 0, false
		}
		idx = inf.GetIndexer()
	} else {
		l := c.ondemand.get(gvr)
		if l == nil || l.broken() || !l.inf.HasSynced() {
			return 0, false
		}
		idx = l.inf.GetIndexer()
	}
	if namespace == "" {
		return len(idx.ListKeys()), true
	}
	keys, err := idx.IndexKeys(cache.NamespaceIndex, namespace)
	if err != nil {
		return 0, false
	}
	return len(keys), true
}

// Forbidden reports whether the last attempt to list gvr was refused (403).
func (c *Cluster) Forbidden(gvr schema.GroupVersionResource) bool {
	if c.IsTriage(gvr) {
		return c.triage.isForbidden(gvr)
	}
	_, ok := c.forbiddenSince(gvr)
	return ok
}

// forbiddenSince returns when an on-demand kind was last refused.
func (c *Cluster) forbiddenSince(gvr schema.GroupVersionResource) (time.Time, bool) {
	c.forbiddenMu.Lock()
	defer c.forbiddenMu.Unlock()
	at, ok := c.forbidden[gvr]
	return at, ok
}

// markForbidden records a 403 on gvr and logs it the first time.
func (c *Cluster) markForbidden(gvr schema.GroupVersionResource, record bool) {
	c.forbiddenMu.Lock()
	if record {
		c.forbidden[gvr] = c.clock.Now()
	}
	first := !c.warned[gvr]
	c.warned[gvr] = true
	c.forbiddenMu.Unlock()
	if first {
		c.log.Warn("no access to kind, shown as forbidden", "resource", gvr.String())
	}
}

func (c *Cluster) clearForbidden(gvr schema.GroupVersionResource) {
	c.forbiddenMu.Lock()
	delete(c.forbidden, gvr)
	delete(c.warned, gvr)
	c.forbiddenMu.Unlock()
}

// clearWarned lets the next 403 on gvr be logged again (the kind recovered).
func (c *Cluster) clearWarned(gvr schema.GroupVersionResource) {
	c.forbiddenMu.Lock()
	delete(c.warned, gvr)
	c.forbiddenMu.Unlock()
}

// requestError turns a client error into what callers see: ErrForbidden for
// a 403 (recorded against gvr when record is set), otherwise the error with
// a message free of credentials. Kubernetes status errors stay detectable
// with apierrors.IsNotFound and friends.
func (c *Cluster) requestError(gvr schema.GroupVersionResource, err error, record bool) error {
	if apierrors.IsForbidden(err) {
		return c.forbiddenError(gvr, record)
	}
	return sanitize(err)
}

// forbiddenError logs (once) and returns ErrForbidden for gvr, recording it
// for Forbidden when record is set.
func (c *Cluster) forbiddenError(gvr schema.GroupVersionResource, record bool) error {
	c.markForbidden(gvr, record)
	return fmt.Errorf("%w: %s", ErrForbidden, gvr.GroupResource())
}

// watchError handles an informer's list/watch failure for gvr, replacing
// client-go's default handler (which logs every retry, URL included).
// The reflector itself backs off between retries.
func (c *Cluster) watchError(gvr schema.GroupVersionResource, err error) {
	if apierrors.IsForbidden(err) {
		c.markForbidden(gvr, false)
		return
	}
	if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
		return
	}
	c.log.Debug("watch failed", "resource", gvr.String(), "err", shortError(err))
}

// knownUnreachable reports whether the last health probe failed.
func (c *Cluster) knownUnreachable() bool {
	c.healthMu.RLock()
	defer c.healthMu.RUnlock()
	return c.probed && !c.health.Reachable
}

func (c *Cluster) publishSummary() {
	c.bus.Publish(Change{Cluster: c.name, Summary: true})
}

// publishChange reports a change to an object of gvr, and a summary change
// for the triage set.
func (c *Cluster) publishChange(gvr schema.GroupVersionResource, obj any, summary bool) {
	c.bus.Publish(Change{Cluster: c.name, GVR: gvr, Namespace: namespaceOf(obj)})
	if summary {
		c.publishSummary()
	}
}

// publishKind reports that any object of gvr may have changed, in every
// namespace (an empty namespace invalidates all of them).
func (c *Cluster) publishKind(gvr schema.GroupVersionResource) {
	c.bus.Publish(Change{Cluster: c.name, GVR: gvr})
}

func namespaceOf(obj any) string {
	if d, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		if d.Obj == nil {
			ns, _, _ := cache.SplitMetaNamespaceKey(d.Key)
			return ns
		}
		obj = d.Obj
	}
	m, err := meta.Accessor(obj)
	if err != nil {
		return ""
	}
	return m.GetNamespace()
}

// changeHandlers publishes every change after the initial list. The initial
// list is announced once per kind, for all namespaces, when the informer
// syncs: by watchSync for the triage set, by announceSync for an on-demand
// kind.
func (c *Cluster) changeHandlers(gvr schema.GroupVersionResource, summary bool) cache.ResourceEventHandler {
	return cache.ResourceEventHandlerDetailedFuncs{
		AddFunc: func(obj any, initial bool) {
			if !initial {
				c.publishChange(gvr, obj, summary)
			}
		},
		UpdateFunc: func(_, obj any) { c.publishChange(gvr, obj, summary) },
		DeleteFunc: func(obj any) { c.publishChange(gvr, obj, summary) },
	}
}

// dropManagedFields is the informer transform: managedFields are large and
// never shown.
func dropManagedFields(obj any) (any, error) {
	if m, err := meta.Accessor(obj); err == nil {
		m.SetManagedFields(nil)
	}
	return obj, nil
}

// --- errors without credentials ---

const maxErrLen = 200

var userinfoRE = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/@\s"]+@`)

// StripUserinfo removes the userinfo (user:password@) of every URL in s.
func StripUserinfo(s string) string { return userinfoRE.ReplaceAllString(s, "$1") }

// shortError renders err for a log line or a response: short, without a
// request URL and without any URL userinfo.
func shortError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return "timeout"
		}
		err = ue.Err
	}
	switch {
	case apierrors.IsUnauthorized(err):
		return "unauthorized: the credentials were rejected"
	case apierrors.IsForbidden(err):
		return "forbidden"
	}
	msg := strings.TrimSpace(StripUserinfo(err.Error()))
	if len(msg) > maxErrLen {
		msg = strings.ToValidUTF8(msg[:maxErrLen-3], "") + "..."
	}
	return msg
}

// cleanError carries a credential-free message while keeping the original
// error reachable for errors.Is/As (apierrors.IsNotFound and the like).
type cleanError struct {
	msg string
	err error
}

func (e *cleanError) Error() string { return e.msg }
func (e *cleanError) Unwrap() error { return e.err }

func sanitize(err error) error {
	if err == nil {
		return nil
	}
	return &cleanError{msg: shortError(err), err: err}
}

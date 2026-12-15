// SPDX-License-Identifier: AGPL-3.0-or-later

// Package api serves the JSON API and the server-sent event streams of the
// PWA, over the clusters of a cluster.Manager. Everything is read-only.
// Secrets are redacted in one place (redact); values leave the server only
// through the reveal endpoint, and only when the configuration allows it.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/validation/path"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/config"
	"github.com/amaze-labs/MazeKC/internal/registry"
)

const (
	// requestTimeout bounds every non-streaming handler.
	requestTimeout = 10 * time.Second
	// relatedTimeout bounds each optional lookup of a detail (related
	// objects, owners, usage): a slow one is skipped, not fatal.
	relatedTimeout = 3 * time.Second
	// maxLogFollows bounds the log follow streams open at once, process-wide:
	// each holds a connection to an API server for as long as it lasts.
	maxLogFollows = 8
)

// API is the handler of every /api route except auth, version and healthz.
type API struct {
	m       *cluster.Manager
	secrets config.SecretsConfig
	images  *registry.Service // nil: no registry lookups
	log     *slog.Logger
	mux     *http.ServeMux
	now     func() time.Time

	debounce  time.Duration // SSE invalidation window
	heartbeat time.Duration // SSE keep-alive comment period
	streams   atomic.Int64  // open /api/stream connections
	follows   chan struct{} // one slot per open log follow stream
}

// New returns the API handler over m; images answers what the registries
// say about the images running (nil: nothing).
func New(m *cluster.Manager, secrets config.SecretsConfig, images *registry.Service, log *slog.Logger) http.Handler {
	a := newAPI(m, secrets, log)
	a.images = images
	return a
}

func newAPI(m *cluster.Manager, secrets config.SecretsConfig, log *slog.Logger) *API {
	a := &API{
		m: m, secrets: secrets, log: log, now: time.Now,
		debounce: time.Second, heartbeat: 25 * time.Second,
		follows: make(chan struct{}, maxLogFollows),
	}
	mux := http.NewServeMux()
	mux.Handle("GET /api/clusters", a.timed(a.handleClusters))
	mux.Handle("GET /api/clusters/{c}/overview", a.timed(a.handleOverview))
	mux.Handle("GET /api/clusters/{c}/kinds", a.timed(a.handleKinds))
	mux.Handle("GET /api/clusters/{c}/r/{g}/{v}/{res}", a.timed(a.handleList))
	mux.Handle("GET /api/clusters/{c}/r/{g}/{v}/{res}/{ns}/{name}", a.timed(a.handleDetail))
	mux.Handle("GET /api/clusters/{c}/r/core/v1/secrets/{ns}/{name}/reveal", a.timed(a.handleReveal))
	mux.Handle("GET /api/clusters/{c}/logs/{ns}/{pod}", a.timed(a.handleLogs))
	mux.HandleFunc("GET /api/clusters/{c}/logs/{ns}/{pod}/stream", a.handleLogStream)
	mux.Handle("GET /api/attention", a.timed(a.handleAttention))
	mux.Handle("GET /api/podgrid", a.timed(a.handlePodGrid))
	mux.Handle("GET /api/events", a.timed(a.handleEvents))
	mux.Handle("GET /api/search", a.timed(a.handleSearch))
	mux.Handle("GET /api/images", a.timed(a.handleImages))
	mux.Handle("GET /api/images/detail", a.timed(a.handleImageDetail))
	mux.HandleFunc("GET /api/stream", a.handleStream)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	a.mux = mux
	return a
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.mux.ServeHTTP(w, r) }

// timed bounds a handler's work with requestTimeout.
func (a *API) timed(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		defer cancel()
		h(w, r.WithContext(ctx))
	})
}

// --- responses ---

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// fail answers with the status matching err. Messages come from the cluster
// package, which strips URLs and credentials; nothing is added to them.
func (a *API) fail(w http.ResponseWriter, c *cluster.Cluster, err error) {
	switch {
	case errors.Is(err, cluster.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, cluster.ErrUnknownKind):
		writeError(w, http.StatusNotFound, "unknown kind")
	case errors.Is(err, cluster.ErrUnreachable):
		writeError(w, http.StatusServiceUnavailable, "cluster unreachable")
	case apierrors.IsNotFound(err):
		writeError(w, http.StatusNotFound, "not found")
	case apierrors.IsBadRequest(err):
		// e.g. no previous container to read logs from.
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, context.Canceled):
		// The server is shutting down (request contexts are cancelled then),
		// or the client went away, in which case nobody reads this.
		writeError(w, http.StatusServiceUnavailable, "shutting down")
	case unreachable(c):
		// Whatever failed (discovery, a direct list), the cause is the cluster.
		writeError(w, http.StatusServiceUnavailable, "cluster unreachable")
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "timeout")
	default:
		a.log.Debug("request failed", "cluster", c.Name(), "err", err.Error())
		writeError(w, http.StatusBadGateway, err.Error())
	}
}

// --- path parameters ---

var (
	clusterNameRE = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)
	resourceRE    = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	secretKeyRE   = regexp.MustCompile(`^[-._a-zA-Z0-9]{1,253}$`)
)

func validNamespace(ns string) bool { return len(validation.IsDNS1123Label(ns)) == 0 }

// validName accepts any object name that is safe as a URL path segment
// (RBAC names may contain ':'; nothing may be '.', '..' or contain '/').
func validName(name string) bool {
	return name != "" && len(name) <= 253 && len(path.IsValidPathSegmentName(name)) == 0
}

func validResource(s string) bool { return len(s) <= 63 && resourceRE.MatchString(s) }

func validGroup(g string) bool {
	return g == "core" || (len(g) <= 253 && len(validation.IsDNS1123Subdomain(g)) == 0)
}

// validRef reports whether every part of ref passes the checks the path
// parameters get, so a Ref read from an object (an owner reference) can be
// looked up like one from a URL.
func validRef(r Ref) bool {
	return (r.Group == "" || validGroup(r.Group)) && validResource(r.Version) && validResource(r.Resource) &&
		(r.Namespace == "" || validNamespace(r.Namespace)) && validName(r.Name)
}

// clusterParam returns the cluster named by the {c} path parameter, or
// answers 400/404 and returns nil.
func (a *API) clusterParam(w http.ResponseWriter, r *http.Request) *cluster.Cluster {
	return a.clusterNamed(w, r.PathValue("c"))
}

func (a *API) clusterNamed(w http.ResponseWriter, name string) *cluster.Cluster {
	if !clusterNameRE.MatchString(name) {
		writeError(w, http.StatusBadRequest, "invalid cluster name")
		return nil
	}
	c, ok := a.m.Get(name)
	if !ok {
		writeError(w, http.StatusNotFound, "unknown cluster")
		return nil
	}
	return c
}

// gvrParam reads {g}/{v}/{res}; group "core" is the core group.
func gvrParam(w http.ResponseWriter, r *http.Request) (schema.GroupVersionResource, bool) {
	g, v, res := r.PathValue("g"), r.PathValue("v"), r.PathValue("res")
	if !validGroup(g) || !validResource(v) || !validResource(res) {
		writeError(w, http.StatusBadRequest, "invalid resource")
		return schema.GroupVersionResource{}, false
	}
	if g == "core" {
		g = ""
	}
	return schema.GroupVersionResource{Group: g, Version: v, Resource: res}, true
}

// namespaceQuery reads the optional ?namespace= of a request: "" = all.
func namespaceQuery(w http.ResponseWriter, r *http.Request) (string, bool) {
	ns := r.URL.Query().Get("namespace")
	if ns != "" && !validNamespace(ns) {
		writeError(w, http.StatusBadRequest, "invalid namespace")
		return "", false
	}
	return ns, true
}

// inNamespace reports whether ref counts in namespace ("" = all): a
// cluster-scoped object counts in every namespace, since its kind is only
// ever counted cluster-wide.
func inNamespace(ref Ref, namespace string) bool {
	return namespace == "" || ref.Namespace == "" || ref.Namespace == namespace
}

// namespacePath reads a namespace path parameter: "_" is cluster-scoped ("").
func namespacePath(w http.ResponseWriter, ns string) (string, bool) {
	if ns == "_" {
		return "", true
	}
	if !validNamespace(ns) {
		writeError(w, http.StatusBadRequest, "invalid namespace")
		return "", false
	}
	return ns, true
}

// unreachable reports whether the cluster's last probe failed.
func unreachable(c *cluster.Cluster) bool {
	h := c.Health()
	return !h.Reachable && h.Error != ""
}

// clusterParallelism bounds how many clusters an aggregated screen works on
// at once.
const clusterParallelism = 8

// perCluster runs fn for every cluster, up to clusterParallelism at a time,
// and returns the results in configuration order: one slow cluster costs its
// own time, not the sum of all.
func perCluster[T any](clusters []*cluster.Cluster, fn func(c *cluster.Cluster) T) []T {
	out := make([]T, len(clusters))
	sem := make(chan struct{}, clusterParallelism)
	var wg sync.WaitGroup
	for i, c := range clusters {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			out[i] = fn(c)
		}()
	}
	wg.Wait()
	return out
}

func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

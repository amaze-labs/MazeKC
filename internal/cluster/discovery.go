// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
)

const (
	// discoveryTTL is how long discovery results are reused.
	discoveryTTL = 10 * time.Minute
	// discoveryRetry rate-limits refreshes: after a failure, and for the
	// on-demand refresh Resolve triggers on an unknown resource.
	discoveryRetry = 15 * time.Second
)

// Kind is a resource discovery reports, with its dashboard category.
type Kind struct {
	Group      string `json:"group"`
	Version    string `json:"version"`
	Resource   string `json:"resource"`
	Kind       string `json:"kind"`
	Namespaced bool   `json:"namespaced"`
	Category   string `json:"category"`
}

// GVR returns the kind's group/version/resource.
func (k Kind) GVR() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: k.Group, Version: k.Version, Resource: k.Resource}
}

type discoverySnapshot struct {
	kinds  []Kind                                   // listable, preferred version, not excluded
	all    map[schema.GroupVersionResource]Kind     // every version, subresources excluded
	verbs  map[schema.GroupVersionResource][]string // verbs of every entry in all
	groups map[string]bool
}

// discoveryCache serves discovery stale-while-revalidate: with a snapshot,
// callers get it at once and a single background fetch refreshes it. The
// fetch never runs under mu.
type discoveryCache struct {
	mu       sync.Mutex
	snap     *discoverySnapshot
	fetched  time.Time
	failedAt time.Time
	err      error
	inflight chan struct{} // closed when the running fetch ends; nil when idle
}

// expire marks the snapshot stale, so the next use refreshes it (used when an
// informer finds that a resource discovery listed is gone).
func (d *discoveryCache) expire() {
	d.mu.Lock()
	d.fetched = time.Time{}
	d.mu.Unlock()
}

// Kinds returns every resource that can be listed and watched, preferred
// version only, without subresources, events, metrics, componentstatuses and
// bindings, sorted by group then resource.
func (c *Cluster) Kinds(ctx context.Context) ([]Kind, error) {
	snap, err := c.discovered(ctx, false)
	if err != nil {
		return nil, err
	}
	return slices.Clone(snap.kinds), nil
}

// Resolve finds the Kind of a resource in any version the server serves.
// group "core" stands for the core group. An unknown resource triggers a
// (rate-limited) discovery refresh before ErrUnknownKind is returned. While
// discovery is unavailable the triage kinds still resolve. A resolved kind
// may still be unlistable: List and GetObject check the verbs.
func (c *Cluster) Resolve(ctx context.Context, group, version, resource string) (Kind, error) {
	if group == "core" {
		group = ""
	}
	gvr := schema.GroupVersionResource{Group: group, Version: version, Resource: resource}
	snap, err := c.discovered(ctx, false)
	if err != nil {
		if t, ok := triageByGVR[gvr]; ok {
			return Kind{Group: group, Version: version, Resource: resource, Kind: t.kind,
				Namespaced: t.namespaced, Category: categoryOf(group, resource)}, nil
		}
		return Kind{}, err
	}
	if k, ok := snap.all[gvr]; ok {
		return k, nil
	}
	if snap, err = c.discovered(ctx, true); err == nil {
		if k, ok := snap.all[gvr]; ok {
			return k, nil
		}
	}
	return Kind{}, unknownKind(gvr)
}

func unknownKind(gvr schema.GroupVersionResource) error {
	return fmt.Errorf("%w: %s", ErrUnknownKind, gvr.String())
}

// checkVerbs returns ErrUnknownKind when discovery says gvr does not exist
// or lacks one of verbs. While discovery is unavailable it lets the request
// through: the API server will answer for itself.
func (c *Cluster) checkVerbs(ctx context.Context, gvr schema.GroupVersionResource, verbs ...string) error {
	snap, err := c.discovered(ctx, false)
	if err != nil {
		return nil
	}
	have, ok := snap.verbs[gvr]
	if !ok {
		// Perhaps installed since the last refresh.
		if snap, err = c.discovered(ctx, true); err != nil {
			return nil
		}
		if have, ok = snap.verbs[gvr]; !ok {
			return unknownKind(gvr)
		}
	}
	for _, v := range verbs {
		if !slices.Contains(have, v) {
			return unknownKind(gvr)
		}
	}
	return nil
}

// hasGroup reports whether discovery lists an API group.
func (c *Cluster) hasGroup(ctx context.Context, group string) bool {
	snap, err := c.discovered(ctx, false)
	return err == nil && snap.groups[group]
}

// discovered returns the discovery results.
//
//   - With a snapshot it returns at once, starting a background refresh when
//     the snapshot is older than discoveryTTL. With force (a resource was not
//     found) and a snapshot older than discoveryRetry, it waits for the
//     refresh, unless the cluster is known unreachable.
//   - Without a snapshot it waits for a fetch, except when the cluster is
//     known unreachable or the last fetch failed less than discoveryRetry ago:
//     then it returns the last error without fetching.
//
// Concurrent callers share one fetch, and a failed fetch keeps the previous
// snapshot.
func (c *Cluster) discovered(ctx context.Context, force bool) (*discoverySnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d := &c.kinds
	d.mu.Lock()
	now := c.clock.Now()
	retryOK := d.failedAt.IsZero() || now.Sub(d.failedAt) >= discoveryRetry
	if snap := d.snap; snap != nil {
		age := now.Sub(d.fetched)
		switch {
		case force && age >= discoveryRetry && retryOK && !c.knownUnreachable():
			ch := d.startFetch(c)
			d.mu.Unlock()
			return c.awaitDiscovery(ctx, ch, snap)
		case age >= discoveryTTL && retryOK:
			d.startFetch(c)
		}
		d.mu.Unlock()
		return snap, nil
	}
	if !retryOK || c.knownUnreachable() {
		err := d.err
		d.mu.Unlock()
		if err == nil {
			err = ErrUnreachable
		}
		return nil, err
	}
	ch := d.startFetch(c)
	d.mu.Unlock()
	return c.awaitDiscovery(ctx, ch, nil)
}

// startFetch starts a background fetch unless one is running, and returns the
// channel closed when it ends. Called with d.mu held.
func (d *discoveryCache) startFetch(c *Cluster) chan struct{} {
	if d.inflight != nil {
		return d.inflight
	}
	ch := make(chan struct{})
	d.inflight = ch
	go func() {
		snap, err := c.fetchDiscovery() // bounded by the discovery client's timeout
		now := c.clock.Now()
		d.mu.Lock()
		if err != nil {
			d.failedAt, d.err = now, err
		} else {
			d.snap, d.fetched, d.failedAt, d.err = snap, now, time.Time{}, nil
		}
		d.inflight = nil
		d.mu.Unlock()
		close(ch)
		if err != nil {
			c.log.Debug("discovery failed", "err", err.Error())
		}
	}()
	return ch
}

// awaitDiscovery waits for a fetch (or ctx) and returns the newest snapshot,
// falling back to the one the caller already had.
func (c *Cluster) awaitDiscovery(ctx context.Context, ch <-chan struct{}, fallback *discoverySnapshot) (*discoverySnapshot, error) {
	select {
	case <-ch:
	case <-ctx.Done():
		if fallback != nil {
			return fallback, nil
		}
		return nil, ctx.Err()
	}
	d := &c.kinds
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.snap != nil {
		return d.snap, nil
	}
	return nil, d.err
}

func (c *Cluster) fetchDiscovery() (*discoverySnapshot, error) {
	groups, lists, err := c.disc.ServerGroupsAndResources()
	// A failed aggregated API (say, metrics-server down) still leaves the
	// other groups usable.
	if err != nil && (!discovery.IsGroupDiscoveryFailedError(err) || len(groups) == 0) {
		return nil, sanitize(err)
	}
	snap := &discoverySnapshot{
		all:    map[schema.GroupVersionResource]Kind{},
		verbs:  map[schema.GroupVersionResource][]string{},
		groups: map[string]bool{},
	}
	preferred := map[string]string{}
	for _, g := range groups {
		if g == nil {
			continue
		}
		snap.groups[g.Name] = true
		preferred[g.Name] = g.PreferredVersion.GroupVersion
	}
	for _, list := range lists {
		if list == nil {
			continue
		}
		gv, err := schema.ParseGroupVersion(list.GroupVersion)
		if err != nil {
			continue
		}
		for _, r := range list.APIResources {
			if strings.Contains(r.Name, "/") {
				continue
			}
			k := Kind{Group: gv.Group, Version: gv.Version, Resource: r.Name, Kind: r.Kind,
				Namespaced: r.Namespaced, Category: categoryOf(gv.Group, r.Name)}
			snap.all[k.GVR()] = k
			snap.verbs[k.GVR()] = r.Verbs
			if list.GroupVersion != preferred[gv.Group] || excluded(gv.Group, r.Name) ||
				!slices.Contains(r.Verbs, "list") || !slices.Contains(r.Verbs, "watch") {
				continue
			}
			snap.kinds = append(snap.kinds, k)
		}
	}
	slices.SortFunc(snap.kinds, func(a, b Kind) int {
		if n := strings.Compare(a.Group, b.Group); n != 0 {
			return n
		}
		return strings.Compare(a.Resource, b.Resource)
	})
	return snap, nil
}

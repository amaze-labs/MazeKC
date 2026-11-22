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
	kinds  []Kind                               // listable, preferred version, not excluded
	all    map[schema.GroupVersionResource]Kind // every version, subresources excluded
	groups map[string]bool
}

type discoveryCache struct {
	mu       sync.Mutex
	snap     *discoverySnapshot
	fetched  time.Time
	failedAt time.Time
	err      error
}

// Kinds returns every resource that can be listed and watched, preferred
// version only, without subresources, events, metrics, componentstatuses and
// bindings, sorted by group then resource.
func (c *Cluster) Kinds(ctx context.Context) ([]Kind, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snap, err := c.discovered(false)
	if err != nil {
		return nil, err
	}
	return slices.Clone(snap.kinds), nil
}

// Resolve finds the Kind of a resource in any version the server serves.
// group "core" stands for the core group. An unknown resource triggers a
// (rate-limited) discovery refresh before ErrUnknownKind is returned. While
// discovery is unavailable the triage kinds still resolve.
func (c *Cluster) Resolve(ctx context.Context, group, version, resource string) (Kind, error) {
	if group == "core" {
		group = ""
	}
	gvr := schema.GroupVersionResource{Group: group, Version: version, Resource: resource}
	if err := ctx.Err(); err != nil {
		return Kind{}, err
	}
	snap, err := c.discovered(false)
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
	if snap, err = c.discovered(true); err == nil {
		if k, ok := snap.all[gvr]; ok {
			return k, nil
		}
	}
	return Kind{}, fmt.Errorf("%w: %s", ErrUnknownKind, gvr.String())
}

// hasGroup reports whether discovery lists an API group.
func (c *Cluster) hasGroup(group string) bool {
	snap, err := c.discovered(false)
	return err == nil && snap.groups[group]
}

// discovered returns the cached discovery results, refreshing them when they
// are older than discoveryTTL, or when force is set and they are older than
// discoveryRetry. A failed refresh keeps the previous results.
func (c *Cluster) discovered(force bool) (*discoverySnapshot, error) {
	d := &c.kinds
	d.mu.Lock()
	defer d.mu.Unlock()
	now := c.clock.Now()
	if d.snap != nil {
		age := now.Sub(d.fetched)
		if age < discoveryRetry || (!force && age < discoveryTTL) {
			return d.snap, nil
		}
	}
	if !d.failedAt.IsZero() && now.Sub(d.failedAt) < discoveryRetry {
		if d.snap != nil {
			return d.snap, nil
		}
		return nil, d.err
	}
	snap, err := c.fetchDiscovery()
	if err != nil {
		d.failedAt, d.err = now, err
		c.log.Debug("discovery failed", "err", err.Error())
		if d.snap != nil {
			return d.snap, nil
		}
		return nil, err
	}
	d.snap, d.fetched, d.failedAt, d.err = snap, now, time.Time{}, nil
	return snap, nil
}

func (c *Cluster) fetchDiscovery() (*discoverySnapshot, error) {
	groups, lists, err := c.disc.ServerGroupsAndResources()
	// A failed aggregated API (say, metrics-server down) still leaves the
	// other groups usable.
	if err != nil && (!discovery.IsGroupDiscoveryFailedError(err) || len(groups) == 0) {
		return nil, sanitize(err)
	}
	snap := &discoverySnapshot{all: map[schema.GroupVersionResource]Kind{}, groups: map[string]bool{}}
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

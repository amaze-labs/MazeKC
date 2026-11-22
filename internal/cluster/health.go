// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"context"
	"strings"
	"time"
)

const (
	// probeEvery is the health probe period; probeTimeout is set on the
	// probe's own client.
	probeEvery   = 15 * time.Second
	probeTimeout = 5 * time.Second
)

// Health is what the last probe said about a cluster. Version and
// Distribution keep their last known values while the cluster is unreachable.
type Health struct {
	Reachable    bool
	Synced       bool // the triage set has completed its first sync
	Error        string
	LastSeen     time.Time // last successful probe; zero if never
	LatencyMs    int
	Version      string
	Distribution string // "k3s", "eks", "gke" or "k8s"
}

// Health returns the cluster's current health.
func (c *Cluster) Health() Health {
	c.healthMu.RLock()
	h := c.health
	c.healthMu.RUnlock()
	h.Synced = c.synced.Load()
	return h
}

func (c *Cluster) healthLoop(ctx context.Context) {
	tick := time.NewTicker(probeEvery)
	defer tick.Stop()
	for {
		c.probe()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// probe asks the API server for /version (with probeTimeout, set on the
// client) and records the outcome. A change of reachability, error or version
// is published as a summary change.
func (c *Cluster) probe() {
	start := time.Now()
	info, err := c.versionProbe.ServerVersion()
	latency := int(time.Since(start).Milliseconds())

	c.healthMu.Lock()
	old, wasProbed := c.health, c.probed
	h := old
	if err != nil {
		h.Reachable = false
		h.Error = shortError(err)
	} else {
		h.Reachable = true
		h.Error = ""
		h.LastSeen = c.clock.Now()
		h.LatencyMs = latency
		h.Version = info.GitVersion
		h.Distribution = distribution(info.GitVersion)
	}
	c.health, c.probed = h, true
	c.healthMu.Unlock()

	changed := !wasProbed || h.Reachable != old.Reachable || h.Error != old.Error || h.Version != old.Version
	if !changed {
		return
	}
	switch {
	case !h.Reachable:
		c.log.Warn("cluster unreachable", "err", h.Error)
	case !old.Reachable:
		c.log.Info("cluster reachable", "version", h.Version)
	}
	c.publishSummary()
}

// distribution guesses the Kubernetes distribution from the server's
// GitVersion.
func distribution(gitVersion string) string {
	switch {
	case strings.Contains(gitVersion, "+k3s"):
		return "k3s"
	case strings.Contains(gitVersion, "-eks-"):
		return "eks"
	case strings.Contains(gitVersion, "-gke."):
		return "gke"
	}
	return "k8s"
}

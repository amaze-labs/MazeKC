// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/util/validation"
)

// metricsEvery is the metrics-server poll period.
const metricsEvery = 30 * time.Second

const metricsGroup = "metrics.k8s.io"

// Usage is a node's current resource use: CPU in cores, memory in bytes.
type Usage struct {
	CPU    float64
	Memory int64
}

// ContainerUsage is one container's current resource use.
type ContainerUsage struct {
	Container string
	CPU       float64
	Memory    int64
}

type usageJSON map[string]resource.Quantity

func (u usageJSON) cpu() float64 {
	q := u["cpu"]
	return float64(q.ScaledValue(resource.Nano)) / 1e9
}

func (u usageJSON) memory() int64 {
	q := u["memory"]
	return q.Value()
}

// NodeUsage returns per-node usage from the last metrics poll, or nil when
// metrics-server is absent or failing. The map is never modified after it is
// returned: treat it as read-only.
func (c *Cluster) NodeUsage() map[string]Usage {
	c.usageMu.RLock()
	defer c.usageMu.RUnlock()
	return c.nodeUsage
}

func (c *Cluster) metricsLoop(ctx context.Context) {
	tick := time.NewTicker(metricsEvery)
	defer tick.Stop()
	for {
		c.pollMetrics(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// pollMetrics reads node usage from metrics.k8s.io/v1beta1 and publishes a
// summary change when it differs from the last poll.
func (c *Cluster) pollMetrics(ctx context.Context) {
	var usage map[string]Usage
	if c.hasGroup(ctx, metricsGroup) {
		var err error
		if usage, err = c.fetchNodeUsage(ctx); err != nil {
			c.log.Debug("metrics poll failed", "err", shortError(err))
			usage = nil
		}
	}
	c.usageMu.Lock()
	old := c.nodeUsage
	c.nodeUsage = usage
	c.usageMu.Unlock()
	if (old == nil) != (usage == nil) || !maps.Equal(old, usage) {
		c.publishSummary()
	}
}

func (c *Cluster) fetchNodeUsage(ctx context.Context) (map[string]Usage, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	raw, err := c.fetchRaw(ctx, "/apis/metrics.k8s.io/v1beta1/nodes", nil)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Usage usageJSON `json:"usage"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	out := make(map[string]Usage, len(list.Items))
	for _, it := range list.Items {
		out[it.Metadata.Name] = Usage{CPU: it.Usage.cpu(), Memory: it.Usage.memory()}
	}
	return out, nil
}

// PodUsage returns a pod's per-container usage from metrics-server, read
// with a list of the namespace's PodMetrics restricted to the pod's name
// (the reader role grants list, not get). It returns nil, nil when
// metrics-server is absent or has no sample for the pod (yet).
func (c *Cluster) PodUsage(ctx context.Context, namespace, name string) ([]ContainerUsage, error) {
	// The namespace goes into a URL path: accept only valid object names.
	if len(validation.IsDNS1123Label(namespace)) > 0 || len(validation.IsDNS1123Subdomain(name)) > 0 {
		return nil, errors.New("invalid pod reference")
	}
	if !c.hasGroup(ctx, metricsGroup) {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	raw, err := c.fetchRaw(ctx, "/apis/metrics.k8s.io/v1beta1/namespaces/"+namespace+"/pods",
		url.Values{"fieldSelector": {fields.OneTermEqualSelector("metadata.name", name).String()}})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, sanitize(err)
	}
	var list struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Containers []struct {
				Name  string    `json:"name"`
				Usage usageJSON `json:"usage"`
			} `json:"containers"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	for _, pm := range list.Items {
		if pm.Metadata.Name != name {
			continue
		}
		out := make([]ContainerUsage, 0, len(pm.Containers))
		for _, ct := range pm.Containers {
			out = append(out, ContainerUsage{Container: ct.Name, CPU: ct.Usage.cpu(), Memory: ct.Usage.memory()})
		}
		return out, nil
	}
	return nil, nil
}

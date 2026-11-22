// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"

	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/amaze-labs/KubeMaze/internal/config"
)

// Version goes into the User-Agent of every request (kubemaze/<Version>).
// cmd/kubemaze sets it before calling NewManager.
var Version = "dev"

// Client rate limits per cluster: enough for informers plus a burst of
// on-demand lists, gentle on small control planes.
const (
	clientQPS   = 20
	clientBurst = 40
)

// Manager holds every configured cluster and the change bus they share.
type Manager struct {
	clusters []*Cluster
	byName   map[string]*Cluster
	bus      *Bus
}

// NewManager builds a client for every configured cluster. It never contacts
// a cluster, so an unreachable one cannot make it fail; it fails only when a
// kubeconfig or context cannot be read (or the in-cluster environment is
// missing).
func NewManager(cfg *config.Config, log *slog.Logger) (*Manager, error) {
	m := &Manager{byName: map[string]*Cluster{}, bus: NewBus()}
	for _, cc := range cfg.Clusters {
		c, err := connect(cc, m.bus, log)
		if err != nil {
			return nil, fmt.Errorf("cluster %s: %w", cc.Name, err)
		}
		m.clusters = append(m.clusters, c)
		m.byName[cc.Name] = c
	}
	return m, nil
}

// Start starts every cluster and returns at once.
func (m *Manager) Start(ctx context.Context) {
	for _, c := range m.clusters {
		c.Start(ctx)
	}
}

// Clusters returns the clusters in configuration order.
func (m *Manager) Clusters() []*Cluster { return slices.Clone(m.clusters) }

// Get returns the cluster with the given name.
func (m *Manager) Get(name string) (*Cluster, bool) {
	c, ok := m.byName[name]
	return c, ok
}

// Bus returns the change bus every cluster publishes to.
func (m *Manager) Bus() *Bus { return m.bus }

// restConfig loads the connection for cc and the context name in use. Errors
// from clientcmd name files and contexts, never credentials.
func restConfig(cc config.ClusterConfig) (*rest.Config, string, error) {
	if cc.InCluster {
		rc, err := rest.InClusterConfig()
		if err != nil {
			return nil, "", fmt.Errorf("in-cluster config: %w", err)
		}
		return rc, "", nil
	}
	rules := &clientcmd.ClientConfigLoadingRules{ExplicitPath: cc.Kubeconfig}
	overrides := &clientcmd.ConfigOverrides{CurrentContext: cc.Context}
	loader := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, overrides)
	rc, err := loader.ClientConfig()
	if err != nil {
		return nil, "", fmt.Errorf("kubeconfig: %w", err)
	}
	name := cc.Context
	if name == "" {
		raw, err := loader.RawConfig()
		if err != nil {
			return nil, "", fmt.Errorf("kubeconfig: %w", err)
		}
		name = raw.CurrentContext
	}
	return rc, name, nil
}

func connect(cc config.ClusterConfig, bus *Bus, log *slog.Logger) (*Cluster, error) {
	rc, ctxName, err := restConfig(cc)
	if err != nil {
		return nil, err
	}
	rc.QPS, rc.Burst = clientQPS, clientBurst
	rc.UserAgent = "kubemaze/" + Version

	// The informer clients have no overall timeout (watches are long-lived);
	// discovery and the probe get their own, bounded copies.
	kube, err := kubernetes.NewForConfig(rc)
	if err != nil {
		return nil, fmt.Errorf("client: %w", sanitize(err))
	}
	dyn, err := dynamic.NewForConfig(rc)
	if err != nil {
		return nil, fmt.Errorf("client: %w", sanitize(err))
	}
	discCfg := rest.CopyConfig(rc)
	discCfg.Timeout = requestTimeout
	disc, err := discovery.NewDiscoveryClientForConfig(discCfg)
	if err != nil {
		return nil, fmt.Errorf("client: %w", sanitize(err))
	}
	probeCfg := rest.CopyConfig(rc)
	probeCfg.Timeout = probeTimeout
	probe, err := discovery.NewDiscoveryClientForConfig(probeCfg)
	if err != nil {
		return nil, fmt.Errorf("client: %w", sanitize(err))
	}
	raw := disc.RESTClient()
	return newCluster(clusterDeps{
		name: cc.Name, color: cc.Color, context: ctxName,
		kube: kube, dyn: dyn, disc: disc, versionProbe: probe,
		fetchRaw: func(ctx context.Context, path string, query url.Values) ([]byte, error) {
			req := raw.Get().AbsPath(path)
			for k, vs := range query {
				for _, v := range vs {
					req = req.Param(k, v)
				}
			}
			return req.Do(ctx).Raw()
		},
		bus: bus, log: log,
	}), nil
}

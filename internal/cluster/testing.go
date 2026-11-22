// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// NewForTest builds a cluster around the given (fake) clients, for the tests
// of other packages. The fake discovery client also answers the health probe.
// Metrics are absent: NodeUsage stays nil and PodUsage returns nil.
func NewForTest(name, color string, kube kubernetes.Interface, dyn dynamic.Interface, disc discovery.DiscoveryInterface) *Cluster {
	c := newClusterForTest(name, kube, dyn, disc)
	if color != "" {
		c.color = color
	}
	return c
}

// NewManagerForTest groups clusters built with NewForTest (and not started
// yet) into a Manager whose bus they all publish to.
func NewManagerForTest(clusters ...*Cluster) *Manager {
	m := &Manager{byName: map[string]*Cluster{}, bus: NewBus()}
	for _, c := range clusters {
		c.bus = m.bus
		m.clusters = append(m.clusters, c)
		m.byName[c.name] = c
	}
	return m
}

// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/status"
)

// Quantity is a resource's use: cpu in cores, memory in bytes. Used is null
// without metrics-server.
type Quantity struct {
	Used        *float64 `json:"used"`
	Allocatable float64  `json:"allocatable"`
	Requested   float64  `json:"requested"`
}

// PodSlots is how many pods run against how many the nodes allow.
type PodSlots struct {
	Used        int `json:"used"`
	Allocatable int `json:"allocatable"`
}

// ClusterUsage is the capacity block of a summary.
type ClusterUsage struct {
	CPU    Quantity `json:"cpu"`
	Memory Quantity `json:"memory"`
	Pods   PodSlots `json:"pods"`
}

// NodeCounts counts nodes.
type NodeCounts struct {
	Total int `json:"total"`
	Ready int `json:"ready"`
	// Status is the "ready/total nodes ready" badge; omitted while the
	// cluster is unreachable or has no node.
	Status *status.Status `json:"status,omitempty"`
}

// PodCounts counts pods by state.
type PodCounts struct {
	Total     int `json:"total"`
	Running   int `json:"running"`
	Pending   int `json:"pending"`
	Failing   int `json:"failing"`
	Completed int `json:"completed"`
}

// Issue is the worst thing in a cluster.
type Issue struct {
	Ref    Ref           `json:"ref"`
	Status status.Status `json:"status"`
}

// Summary is the spec's ClusterSummary.
type Summary struct {
	Name         string        `json:"name"`
	Color        string        `json:"color"`
	Context      string        `json:"context,omitempty"`
	Reachable    bool          `json:"reachable"`
	Synced       bool          `json:"synced"`
	Error        string        `json:"error,omitempty"`
	LastSeen     string        `json:"lastSeen,omitempty"`
	LatencyMs    *int          `json:"latencyMs,omitempty"`
	Version      string        `json:"version,omitempty"`
	Distribution string        `json:"distribution,omitempty"`
	Status       status.Status `json:"status"`
	Nodes        NodeCounts    `json:"nodes"`
	Pods         PodCounts     `json:"pods"`
	Namespaces   int           `json:"namespaces"`
	Usage        *ClusterUsage `json:"usage"`
	Issues       int           `json:"issues"`
	TopIssue     *Issue        `json:"topIssue,omitempty"`
}

// Summarize computes c's summary from its caches and health: it never
// contacts the API server. An unreachable cluster keeps its last known
// counts, with reachable false, its error and when it was last seen.
func Summarize(c *cluster.Cluster, now time.Time) Summary {
	h := c.Health()
	s := Summary{
		Name: c.Name(), Color: c.Color(), Context: c.Context(),
		Reachable: h.Reachable, Synced: h.Synced, Error: h.Error, LastSeen: rfc3339(h.LastSeen),
		Version: h.Version, Distribution: h.Distribution,
	}
	if h.Reachable {
		s.LatencyMs = new(h.LatencyMs)
	}
	t := c.Triage()
	nodes, _ := t.Nodes().List(labels.Everything())
	pods, _ := t.Pods().List(labels.Everything())
	if nss, err := t.Namespaces().List(labels.Everything()); err == nil {
		s.Namespaces = len(nss)
	}
	s.Nodes.Total = len(nodes)
	for _, n := range nodes {
		if nodeReady(n) {
			s.Nodes.Ready++
		}
	}
	s.Pods = countPods(pods, now)
	s.Usage = clusterUsage(nodes, pods, c.NodeUsage())

	// One per cause: a failed Job and its pods are one issue.
	items := causes(issues(c, now))
	s.Issues = len(items)
	if len(items) > 0 {
		s.TopIssue = &Issue{Ref: items[0].Ref, Status: items[0].Status}
	}
	s.Status = status.Cluster(status.ClusterCounts{
		Reachable: s.Reachable, Synced: s.Synced,
		NodesTotal: s.Nodes.Total, NodesReady: s.Nodes.Ready,
		PodsFailing: s.Pods.Failing, Issues: s.Issues,
	})
	if s.Reachable && s.Nodes.Total > 0 {
		s.Nodes.Status = new(status.ClusterNodes(s.Nodes.Ready, s.Nodes.Total))
	}
	return s
}

func nodeReady(n *corev1.Node) bool {
	for _, c := range n.Status.Conditions {
		if c.Type == corev1.NodeReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// countPods buckets pods by display state: bad = failing, warn "Pending" =
// pending, done = completed, ok/progress = running.
func countPods(pods []*corev1.Pod, now time.Time) PodCounts {
	pc := PodCounts{Total: len(pods)}
	for _, p := range pods {
		st := status.Of(p, now)
		switch {
		case st.State == status.Bad:
			pc.Failing++
		case st.State == status.Warn && st.Label == "Pending":
			pc.Pending++
		case st.State == status.Done:
			pc.Completed++
		case st.State == status.OK || st.State == status.Progress:
			pc.Running++
		}
	}
	return pc
}

// clusterUsage sums node allocatable, pod requests (pods still holding
// resources) and node usage (null without metrics). It is null when no node
// is known.
func clusterUsage(nodes []*corev1.Node, pods []*corev1.Pod, usage map[string]cluster.Usage) *ClusterUsage {
	if len(nodes) == 0 {
		return nil
	}
	u := &ClusterUsage{}
	var usedCPU, usedMem float64
	for _, n := range nodes {
		cpu, mem, slots := allocatable(n)
		u.CPU.Allocatable += cpu
		u.Memory.Allocatable += mem
		u.Pods.Allocatable += slots
		if nu, ok := usage[n.Name]; ok {
			usedCPU += nu.CPU
			usedMem += float64(nu.Memory)
		}
	}
	if usage != nil {
		u.CPU.Used, u.Memory.Used = new(usedCPU), new(usedMem)
	}
	for _, p := range pods {
		if p.Status.Phase == corev1.PodRunning {
			u.Pods.Used++
		}
		if podTerminated(p) {
			continue
		}
		cpu, mem := podRequests(p)
		u.CPU.Requested += cpu
		u.Memory.Requested += mem
	}
	return u
}

func allocatable(n *corev1.Node) (cpu, mem float64, pods int) {
	a := n.Status.Allocatable
	if q, ok := a[corev1.ResourceCPU]; ok {
		cpu = float64(q.MilliValue()) / 1000
	}
	if q, ok := a[corev1.ResourceMemory]; ok {
		mem = float64(q.Value())
	}
	if q, ok := a[corev1.ResourcePods]; ok {
		pods = int(q.Value())
	}
	return cpu, mem, pods
}

// podRequests is the cpu (cores) and memory (bytes) a pod requests, the way
// the scheduler counts it: containers plus sidecars, or the largest regular
// init container if that is more.
func podRequests(p *corev1.Pod) (cpu, mem float64) {
	req := func(c *corev1.Container) (float64, float64) {
		var c1, m1 float64
		if q, ok := c.Resources.Requests[corev1.ResourceCPU]; ok {
			c1 = float64(q.MilliValue()) / 1000
		}
		if q, ok := c.Resources.Requests[corev1.ResourceMemory]; ok {
			m1 = float64(q.Value())
		}
		return c1, m1
	}
	for i := range p.Spec.Containers {
		c1, m1 := req(&p.Spec.Containers[i])
		cpu, mem = cpu+c1, mem+m1
	}
	var initCPU, initMem float64
	for i := range p.Spec.InitContainers {
		ic := &p.Spec.InitContainers[i]
		c1, m1 := req(ic)
		if ic.RestartPolicy != nil && *ic.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			cpu, mem = cpu+c1, mem+m1
			continue
		}
		initCPU, initMem = max(initCPU, c1), max(initMem, m1)
	}
	return max(cpu, initCPU), max(mem, initMem)
}

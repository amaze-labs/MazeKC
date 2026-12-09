// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import "fmt"

// ClusterCounts is what a cluster's verdict reads: its health and the counts
// of its summary.
type ClusterCounts struct {
	Reachable   bool
	Synced      bool
	NodesTotal  int
	NodesReady  int
	PodsFailing int
	Issues      int
}

// Cluster is the one badge a cluster wears. An unreachable cluster says only
// that, whatever its last known counts were: they are not live. A reachable
// one names its worst reason: failing pods, then not-ready nodes, then the
// other issues, then still syncing; otherwise it is healthy.
func Cluster(c ClusterCounts) Status {
	notReady := c.NodesTotal - c.NodesReady
	switch {
	case !c.Reachable:
		return Status{State: Unknown, Label: "Unreachable"}
	case c.PodsFailing > 0:
		return Status{State: Bad, Label: fmt.Sprintf("%d failing", c.PodsFailing)}
	case notReady > 0:
		return Status{State: Bad, Label: count(notReady, "node") + " not ready"}
	case c.Issues > 0:
		return Status{State: Warn, Label: count(c.Issues, "issue")}
	case !c.Synced:
		return Status{State: Progress, Label: "Syncing"}
	}
	return Status{State: OK, Label: "Healthy"}
}

// ClusterNodes is the "ready/total nodes ready" badge: ok when every node is
// ready, bad otherwise.
func ClusterNodes(ready, total int) Status {
	st := OK
	if ready < total {
		st = Bad
	}
	return Status{State: st, Label: fmt.Sprintf("%d/%d nodes ready", ready, total)}
}

// count is "1 node", "2 nodes".
func count(n int, one string) string {
	return fmt.Sprintf("%d %s", n, plural(int32(n), one, one+"s"))
}

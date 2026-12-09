// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import "testing"

func healthy() ClusterCounts {
	return ClusterCounts{Reachable: true, Synced: true, NodesTotal: 1, NodesReady: 1}
}

func TestClusterHealthy(t *testing.T) {
	expect(t, Cluster(healthy()), OK, "Healthy")
}

func TestClusterFailingPods(t *testing.T) {
	c := healthy()
	c.PodsFailing, c.Issues = 3, 3
	expect(t, Cluster(c), Bad, "3 failing")
}

func TestClusterNodesNotReady(t *testing.T) {
	c := healthy()
	c.NodesTotal, c.NodesReady, c.Issues = 3, 2, 1
	expect(t, Cluster(c), Bad, "1 node not ready")
	c.NodesReady = 1
	expect(t, Cluster(c), Bad, "2 nodes not ready")
}

func TestClusterFailingPodsBeforeNodes(t *testing.T) {
	c := healthy()
	c.NodesTotal, c.NodesReady, c.PodsFailing = 3, 2, 1
	expect(t, Cluster(c), Bad, "1 failing")
}

func TestClusterUnreachableIgnoresLastCounts(t *testing.T) {
	c := healthy()
	c.Reachable, c.PodsFailing, c.Issues = false, 2, 2
	expect(t, Cluster(c), Unknown, "Unreachable")
}

func TestClusterIssues(t *testing.T) {
	c := healthy()
	c.Issues = 1
	expect(t, Cluster(c), Warn, "1 issue")
	c.Issues = 2
	expect(t, Cluster(c), Warn, "2 issues")
}

func TestClusterSyncing(t *testing.T) {
	c := healthy()
	c.Synced = false
	expect(t, Cluster(c), Progress, "Syncing")
	c.Issues = 1
	expect(t, Cluster(c), Warn, "1 issue")
}

func TestClusterNodes(t *testing.T) {
	expect(t, ClusterNodes(3, 3), OK, "3/3 nodes ready")
	expect(t, ClusterNodes(2, 3), Bad, "2/3 nodes ready")
}

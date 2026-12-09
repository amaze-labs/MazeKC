// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * Worst first. The server reports clusters in configuration order and items
 * in name order; what needs a look comes to the top here. Nothing below
 * computes a state: objects and clusters carry the status the server
 * computed, and this file only orders by it.
 */
import type { ClusterSummary, State, Status } from './api'

// Failing above unreachable, as the Clusters render orders them: a failing
// cluster can be acted on now, with live data. A cluster's status is one of
// bad (failing pods or nodes), unknown (unreachable), warn (other issues),
// progress (syncing) and ok (healthy).
const CLUSTER_RANK: Record<State, number> = { bad: 0, unknown: 1, warn: 2, progress: 3, ok: 4, done: 4 }

/** A cluster's place in the list; lower is worse. */
export const clusterRank = (c: ClusterSummary): number => CLUSTER_RANK[c.status.state] ?? 1

/** Worst first (failing, unreachable, warning, syncing, healthy); more failing pods first inside a rank; otherwise config order. */
export function sortClusters(list: readonly ClusterSummary[]): ClusterSummary[] {
  return list
    .map((c, i) => ({ c, i, r: clusterRank(c) }))
    .sort((a, b) => a.r - b.r || b.c.pods.failing - a.c.pods.failing || a.i - b.i)
    .map((x) => x.c)
}

const STATE_RANK: Record<State, number> = { bad: 0, warn: 1, progress: 2, unknown: 3, ok: 4, done: 5 }

export const stateRank = (s: State): number => STATE_RANK[s] ?? 3

/** Worst state first, stable inside a state. */
export function sortByState<T extends { status: Status }>(items: readonly T[]): T[] {
  return items
    .map((it, i) => ({ it, i }))
    .sort((a, b) => stateRank(a.it.status.state) - stateRank(b.it.status.state) || a.i - b.i)
    .map((x) => x.it)
}

// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * Worst first. The server reports clusters in configuration order and items
 * in name order; what needs a look comes to the top here. Nothing below
 * recomputes an object's state: object states come from the server, and a
 * cluster's verdict is only a reading of the counts it sends.
 */
import type { ClusterSummary, State, Status } from './api'

/** A cluster's place in the list; lower is worse. */
export const Rank = {
  // Failing above unreachable, as the Clusters render orders them: a
  // failing cluster can be acted on now, with live data.
  Failing: 0,
  Unreachable: 1,
  Warning: 2,
  Syncing: 3,
  Healthy: 4,
} as const
export type Rank = (typeof Rank)[keyof typeof Rank]

const notReady = (c: ClusterSummary) => c.nodes.total - c.nodes.ready

export function clusterRank(c: ClusterSummary): Rank {
  if (!c.reachable) return Rank.Unreachable
  if (c.pods.failing > 0 || notReady(c) > 0) return Rank.Failing
  if (c.issues > 0) return Rank.Warning
  if (!c.synced) return Rank.Syncing
  return Rank.Healthy
}

/** Worst first (failing, unreachable, warning, syncing, healthy); more failing pods first inside a rank; otherwise config order. */
export function sortClusters(list: readonly ClusterSummary[]): ClusterSummary[] {
  return list
    .map((c, i) => ({ c, i, r: clusterRank(c) }))
    .sort((a, b) => a.r - b.r || b.c.pods.failing - a.c.pods.failing || a.i - b.i)
    .map((x) => x.c)
}

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`

/** The one badge a cluster card wears. */
export function clusterVerdict(c: ClusterSummary): Status {
  switch (clusterRank(c)) {
    case Rank.Unreachable:
      return { state: 'unknown', label: 'Unreachable' }
    case Rank.Failing:
      return c.pods.failing > 0
        ? { state: 'bad', label: `${c.pods.failing} failing` }
        : { state: 'bad', label: `${plural(notReady(c), 'node')} not ready` }
    case Rank.Warning:
      return { state: 'warn', label: plural(c.issues, 'issue') }
    case Rank.Syncing:
      return { state: 'progress', label: 'Syncing' }
    default:
      return { state: 'ok', label: 'Healthy' }
  }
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

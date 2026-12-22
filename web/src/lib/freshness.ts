// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * Whether one object's detail on screen can be read as current. TanStack
 * keeps the last data when a refetch fails, so without this a deleted pod
 * would go on saying "Running". Pure.
 */
import { ApiError, type ClusterSummary } from './api'
import { ago } from './format'

/**
 * - `gone`: the server says the object is not there (404): the detail is
 *   replaced by the not-found state, whatever was loaded before.
 * - `unreachable`: its cluster does not answer; the detail is the last
 *   known state and a strip above it says how old.
 * - `stale`: the last refetch failed for another reason; same strip, with
 *   when the data on screen was loaded.
 */
export type DetailNotice = { kind: 'gone' } | { kind: 'unreachable' | 'stale'; text: string } | null

export function detailNotice(
  o: {
    /** The query's error: null after a successful fetch. */
    error: unknown
    hasData: boolean
    dataUpdatedAt: number
    /** The object's cluster from the clusters list, when it is known. */
    cluster?: Pick<ClusterSummary, 'reachable' | 'lastSeen'>
  },
  now: Date = new Date(),
): DetailNotice {
  if (o.error instanceof ApiError && o.error.status === 404) return { kind: 'gone' }
  if (!o.hasData) return null
  if (o.cluster && !o.cluster.reachable) {
    const when = o.cluster.lastSeen ? `, ${ago(o.cluster.lastSeen, now)}` : ''
    return { kind: 'unreachable', text: `Cluster unreachable · last known state${when}` }
  }
  if (o.error) {
    const when = o.dataUpdatedAt ? ` · last loaded ${ago(new Date(o.dataUpdatedAt).toISOString(), now)}` : ''
    return { kind: 'stale', text: `Not current${when}` }
  }
  return null
}

/**
 * For a screen that gathers several clusters from the server's caches
 * (Events, Attention, Search): how old a cluster's part is when the cluster
 * does not answer — "last known 5m ago", or "not reachable" if it never
 * answered — and "" while it answers or has not been probed yet (no error).
 * The server keeps serving such a cluster's last known state: it must never
 * read as live.
 */
export function lastKnown(c: Pick<ClusterSummary, 'reachable' | 'lastSeen' | 'error'> | undefined, now: Date = new Date()): string {
  if (!c || c.reachable) return ''
  if (c.lastSeen) return `last known ${ago(c.lastSeen, now)}`
  return c.error ? 'not reachable' : ''
}

/**
 * What a screen shows for a query: its data as soon as there is any, also
 * when a later refetch failed (the summary line then says how old it is);
 * the error only while there is nothing else.
 */
export function loadState(q: { data: unknown; isError: boolean }): 'loading' | 'failed' | 'ready' {
  if (q.data !== undefined) return 'ready'
  return q.isError ? 'failed' : 'loading'
}

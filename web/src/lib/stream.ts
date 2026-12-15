// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * The live stream: /api/stream says what changed, never how; this turns each
 * event into TanStack Query invalidations, and only active queries refetch.
 *
 * - `clusters` → the clusters list, attention, the pod grid, the images,
 *   every overview, events, kinds, list and detail (a cluster that went
 *   away or came back changes them all).
 * - `images` → the images screen and its details (a registry was read).
 * - `changed {cluster, group, version, resource, namespace}` → that
 *   cluster's overview and kinds, the lists of that kind, the details in
 *   that namespace (their related objects live there); the events lists for
 *   a change to events; attention and the clusters list for a change to a
 *   triage kind, and the search results for a change to a triage kind or a
 *   namespace. A pod's detail also follows its nodes, a claim's its
 *   volumes (the cluster-scoped objects it shows). A change to events
 *   refreshes a detail only while its
 *   Events tab is open (watchDetailEvents): events change all the time in a
 *   busy namespace, and every other tab would refetch for nothing.
 *
 * The EventSource is closed while the page is hidden or the device offline;
 * on the way back it reopens and, once it is open again, everything is
 * invalidated exactly once, because events were missed meanwhile. Its state
 * is what the screens call "live": nothing else may.
 */
import { useSyncExternalStore } from 'react'
import type { QueryClient, QueryKey } from '@tanstack/react-query'
import { groupOf, network, session, type Changed } from './api'
import { ago } from './format'

/** The kinds the server caches for triage, as group/resource: their changes move attention and the cluster summaries. */
const TRIAGE = new Set(['/pods', '/nodes', 'apps/deployments', 'apps/statefulsets', 'apps/daemonsets', 'batch/jobs', 'batch/cronjobs'])
/** What a cluster-scoped change can move in a namespaced detail: the related objects it shows (podRelated, the PVC's bound-to). */
const SHOWN_ACROSS: Record<string, string> = { pods: 'nodes', persistentvolumeclaims: 'persistentvolumes' }
const isEvents = (ch: Changed) => ch.resource === 'events' && (ch.group === '' || ch.group === 'events.k8s.io')

/**
 * Whether a `changed` event makes the query under `key` stale. Pure.
 * `eventsShown` says the query is a detail whose Events tab is open.
 */
export function affectedBy(key: QueryKey, ch: Changed, eventsShown = false): boolean {
  const [kind, cluster] = key
  switch (kind) {
    case 'attention':
    case 'clusters':
      return TRIAGE.has(`${ch.group}/${ch.resource}`)
    case 'search':
      // ['search', q]: names and statuses of the cached triage set, namespaces included.
      return TRIAGE.has(`${ch.group}/${ch.resource}`) || (ch.group === '' && ch.resource === 'namespaces')
    case 'images':
    case 'image':
      // The images running come from the cached workloads and pods.
      return TRIAGE.has(`${ch.group}/${ch.resource}`) && ch.resource !== 'nodes'
    case 'podgrid':
      // Counts of pods per node: only pods and nodes move it.
      return ch.group === '' && (ch.resource === 'pods' || ch.resource === 'nodes')
    case 'events':
      // ['events', cluster, type]; cluster "" = every cluster.
      return isEvents(ch) && (!cluster || cluster === ch.cluster)
  }
  if (cluster !== ch.cluster) return false
  switch (kind) {
    case 'overview':
    case 'kinds':
      return true
    case 'list': {
      const [, , group, , resource, ns] = key as readonly unknown[]
      if (groupOf(String(group)) !== ch.group || resource !== ch.resource) return false
      return !ns || ns === ch.namespace || ch.namespace === ''
    }
    case 'detail': {
      const ns = String(key[5] ?? '_')
      const scope = ns === '_' ? '' : ns
      // A cluster-scoped object's events (a node's) live in any namespace.
      if (isEvents(ch)) return eventsShown && (scope === '' || scope === ch.namespace)
      // ['detail', cluster, group, version, resource, ns, name]
      if (scope !== '' && ch.namespace === '' && ch.group === '' && groupOf(String(key[2])) === '') {
        return SHOWN_ACROSS[String(key[4])] === ch.resource
      }
      return scope === ch.namespace
    }
    default:
      return false
  }
}

/** The detail queries whose Events tab is open, by key, with how many screens show it. */
const eventsTabs = new Map<string, number>()
const keyId = (key: QueryKey) => JSON.stringify(key)

/**
 * Marks the detail under `key` as showing its events: changes to events
 * then refresh it. Returns the function that unmarks it.
 */
export function watchDetailEvents(key: QueryKey): () => void {
  const id = keyId(key)
  eventsTabs.set(id, (eventsTabs.get(id) ?? 0) + 1)
  let done = false
  return () => {
    if (done) return
    done = true
    const n = (eventsTabs.get(id) ?? 1) - 1
    if (n > 0) eventsTabs.set(id, n)
    else eventsTabs.delete(id)
  }
}

/** Whether the detail under `key` has its Events tab open somewhere. */
export const eventsShown = (key: QueryKey) => eventsTabs.has(keyId(key))

export type LiveState = 'connecting' | 'live' | 'offline'

let state: LiveState = 'connecting'
const listeners = new Set<() => void>()
function setState(next: LiveState) {
  if (state === next) return
  state = next
  for (const l of listeners) l()
}

const subscribe = (l: () => void) => {
  listeners.add(l)
  const off = network.subscribe(l)
  return () => {
    listeners.delete(l)
    off()
  }
}
const snapshot = (): LiveState => (network.down() || !navigator.onLine ? 'offline' : state)

/** "live" only while the stream is open and the network answers. */
export const useLive = (): LiveState => useSyncExternalStore(subscribe, snapshot)

/** What a screen loaded: a TanStack query result fits as it is. */
export interface Loaded {
  dataUpdatedAt: number
  /** The last fetch failed: what is on screen is older than the stream says. */
  isError: boolean
  /** false when the server says its own data is not backed by a live watch (a list's `live`). */
  live?: boolean
  /**
   * When the data is older than its fetch (the server answered from its
   * cache for a cluster it cannot reach): when the data was last current,
   * i.e. the cluster's lastSeen. The age shown is then this one.
   */
  asOf?: string
}

/**
 * The word at the end of a summary line: "live" only while the stream is
 * open, the screen's last fetch worked and the server's data is live;
 * otherwise what the data is and how old.
 */
export function liveLabel(live: LiveState, loaded: Loaded, now: Date = new Date()): string {
  const word = live !== 'live' ? live : loaded.live === false ? 'not live' : loaded.isError ? 'not current' : 'live'
  if (word === 'live') return word
  const at = loaded.asOf ?? (loaded.dataUpdatedAt ? new Date(loaded.dataUpdatedAt).toISOString() : '')
  return at ? `${word} · ${ago(at, now)}` : word
}

/** What every `clusters` event makes stale (only the active queries refetch). */
const CLUSTER_WIDE: QueryKey[] = [['clusters'], ['attention'], ['podgrid'], ['images'], ['image'], ['overview'], ['events'], ['list'], ['detail'], ['kinds'], ['search']]

/**
 * Starts following /api/stream for as long as the session lasts. Returns the
 * function that stops it (called on logout and on unmount).
 */
export function startStream(qc: QueryClient): () => void {
  let es: EventSource | null = null
  let retry: ReturnType<typeof setTimeout> | undefined
  let backoff = 1000
  let missed = false
  let stopped = false

  const invalidateAll = () => void qc.invalidateQueries()

  const close = () => {
    clearTimeout(retry)
    es?.close()
    es = null
  }

  const open = () => {
    close()
    if (stopped || document.hidden) return
    if (!navigator.onLine) {
      setState('offline')
      return
    }
    setState('connecting')
    const src = new EventSource('/api/stream')
    es = src
    src.onopen = () => {
      backoff = 1000
      setState('live')
      if (missed) {
        missed = false
        invalidateAll()
      }
    }
    src.addEventListener('clusters', () => {
      for (const queryKey of CLUSTER_WIDE) void qc.invalidateQueries({ queryKey })
    })
    src.addEventListener('images', () => {
      void qc.invalidateQueries({ queryKey: ['images'] })
      void qc.invalidateQueries({ queryKey: ['image'] })
    })
    src.addEventListener('changed', (e) => {
      let ch: Changed
      try {
        ch = JSON.parse((e as MessageEvent<string>).data) as Changed
      } catch {
        return
      }
      void qc.invalidateQueries({ predicate: (q) => affectedBy(q.queryKey, ch, eventsShown(q.queryKey)) })
    })
    src.onerror = () => {
      missed = true
      if (src.readyState === EventSource.CLOSED) {
        // The browser gave up (a non-200, such as a dead session). Ask the
        // session endpoint: a 401 there sends the app to /login.
        setState(navigator.onLine ? 'connecting' : 'offline')
        void session().catch(() => {})
        retry = setTimeout(open, backoff)
        backoff = Math.min(backoff * 2, 30_000)
      } else {
        // EventSource reconnects by itself; until it does this is not live.
        setState(navigator.onLine ? 'connecting' : 'offline')
      }
    }
  }

  const onVisibility = () => {
    if (document.hidden) {
      close()
      missed = true
    } else {
      // `missed` makes onopen invalidate everything, once, when the stream
      // is back: invalidating here too would refetch twice, the first time
      // racing the reconnect.
      open()
    }
  }
  const onOffline = () => {
    close()
    missed = true
    setState('offline')
  }
  const onOnline = () => {
    open() // see onVisibility: onopen does the one invalidate-all
  }

  document.addEventListener('visibilitychange', onVisibility)
  window.addEventListener('offline', onOffline)
  window.addEventListener('online', onOnline)
  open()

  return () => {
    stopped = true
    close()
    setState('connecting')
    document.removeEventListener('visibilitychange', onVisibility)
    window.removeEventListener('offline', onOffline)
    window.removeEventListener('online', onOnline)
  }
}

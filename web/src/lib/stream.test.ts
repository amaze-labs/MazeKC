// SPDX-License-Identifier: AGPL-3.0-or-later
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { QueryClient } from '@tanstack/react-query'
import { keys } from './queries'
import { affectedBy, eventsShown, liveLabel, startStream, watchDetailEvents } from './stream'

const pods = { cluster: 'homelab', group: '', version: 'v1', resource: 'pods', namespace: 'media' }
const deploys = { cluster: 'homelab', group: 'apps', version: 'v1', resource: 'deployments', namespace: 'media' }
const nodes = { cluster: 'homelab', group: '', version: 'v1', resource: 'nodes', namespace: '' }

describe('affectedBy', () => {
  it('refreshes the images on a change to a workload or a pod in any cluster, not to nodes or events', () => {
    expect(affectedBy(keys.images(''), pods)).toBe(true)
    expect(affectedBy(keys.images('edge-pi'), deploys)).toBe(true)
    expect(affectedBy(keys.image('docker.io/library/postgres', ''), deploys)).toBe(true)
    expect(affectedBy(keys.images(''), nodes)).toBe(false)
    expect(affectedBy(keys.images(''), { ...pods, resource: 'events' })).toBe(false)
    expect(affectedBy(keys.images(''), { ...pods, resource: 'configmaps' })).toBe(false)
  })
  it('invalidates the cluster overview and kinds on any change in that cluster only', () => {
    expect(affectedBy(keys.overview('homelab'), pods)).toBe(true)
    expect(affectedBy(keys.kinds('homelab'), pods)).toBe(true)
    expect(affectedBy(keys.overview('edge-pi'), pods)).toBe(false)
    // Counted in a namespace or not, they are refetched alike.
    expect(affectedBy(keys.overview('homelab', 'photo-ml'), pods)).toBe(true)
    expect(affectedBy(keys.kinds('homelab', 'photo-ml'), pods)).toBe(true)
  })
  it('matches a list by group and resource, the core group whichever way it is written', () => {
    expect(affectedBy(keys.list('homelab', '', 'v1', 'pods', ''), pods)).toBe(true)
    expect(affectedBy(keys.list('homelab', 'core', 'v1', 'pods', ''), pods)).toBe(true)
    expect(affectedBy(keys.list('homelab', 'apps', 'v1', 'deployments', ''), pods)).toBe(false)
    expect(affectedBy(keys.list('homelab', 'apps', 'v1', 'deployments', ''), deploys)).toBe(true)
    expect(affectedBy(keys.list('edge-pi', '', 'v1', 'pods', ''), pods)).toBe(false)
  })
  it('matches a namespaced list only for its namespace, an all-namespaces list for any', () => {
    expect(affectedBy(keys.list('homelab', '', 'v1', 'pods', 'media'), pods)).toBe(true)
    expect(affectedBy(keys.list('homelab', '', 'v1', 'pods', 'search'), pods)).toBe(false)
    expect(affectedBy(keys.list('homelab', '', 'v1', 'nodes', ''), nodes)).toBe(true)
  })
  it('refreshes a server-filtered list like the list it filters', () => {
    expect(affectedBy(keys.list('homelab', '', 'v1', 'pods', '', 'photo'), pods)).toBe(true)
    expect(affectedBy(keys.list('homelab', '', 'v1', 'pods', 'search', 'photo'), pods)).toBe(false)
  })
  it('refreshes a detail on a change to events only while its Events tab is open', () => {
    const ev = { cluster: 'homelab', group: '', version: 'v1', resource: 'events', namespace: 'media' }
    const pod = keys.detail('homelab', '', 'v1', 'pods', 'media', 'photo-ml-0')
    expect(affectedBy(pod, ev)).toBe(false)
    expect(affectedBy(pod, ev, true)).toBe(true)
    expect(affectedBy(pod, { ...ev, namespace: 'search' }, true)).toBe(false)
    // A node's events are recorded in some namespace, never in its (none).
    const node = keys.detail('homelab', '', 'v1', 'nodes', '_', 'homelab-01')
    expect(affectedBy(node, { ...ev, namespace: 'default' })).toBe(false)
    expect(affectedBy(node, { ...ev, namespace: 'default' }, true)).toBe(true)
  })
  it("refreshes a pod's detail when its node changes, a claim's when its volume does", () => {
    const pod = keys.detail('homelab', '', 'v1', 'pods', 'media', 'photo-ml-0')
    const pvc = keys.detail('homelab', 'core', 'v1', 'persistentvolumeclaims', 'media', 'photos')
    const pv = { cluster: 'homelab', group: '', version: 'v1', resource: 'persistentvolumes', namespace: '' }
    expect(affectedBy(pod, nodes)).toBe(true)
    expect(affectedBy(pod, pv)).toBe(false)
    expect(affectedBy(pvc, pv)).toBe(true)
    expect(affectedBy(pvc, nodes)).toBe(false)
    expect(affectedBy(keys.detail('homelab', 'apps', 'v1', 'deployments', 'media', 'photo-ml'), nodes)).toBe(false)
    expect(affectedBy(keys.detail('edge-pi', '', 'v1', 'pods', 'media', 'photo-ml-0'), nodes)).toBe(false)
  })
  it('refreshes search results on a change to a triage kind or a namespace', () => {
    expect(affectedBy(keys.search('photo'), pods)).toBe(true)
    expect(affectedBy(keys.search('photo'), { ...nodes, resource: 'namespaces' })).toBe(true)
    expect(affectedBy(keys.search('photo'), { ...pods, resource: 'configmaps' })).toBe(false)
  })
  it('tracks which details show their events', () => {
    const key = keys.detail('homelab', '', 'v1', 'pods', 'media', 'photo-ml-0')
    expect(eventsShown(key)).toBe(false)
    const a = watchDetailEvents(key)
    const b = watchDetailEvents(key) // the same object in two panes
    expect(eventsShown(key)).toBe(true)
    a()
    a() // idempotent
    expect(eventsShown(key)).toBe(true)
    b()
    expect(eventsShown(key)).toBe(false)
  })
  it('refreshes a detail on any change in its namespace (its related objects live there)', () => {
    expect(affectedBy(keys.detail('homelab', 'apps', 'v1', 'deployments', 'media', 'photo-ml'), pods)).toBe(true)
    expect(affectedBy(keys.detail('homelab', 'apps', 'v1', 'deployments', 'search', 'x'), pods)).toBe(false)
    expect(affectedBy(keys.detail('homelab', '', 'v1', 'nodes', '_', 'homelab-01'), nodes)).toBe(true)
    expect(affectedBy(keys.detail('homelab', '', 'v1', 'nodes', '_', 'homelab-01'), pods)).toBe(false)
  })
  it('refreshes events lists on a change to events, for that cluster or all clusters', () => {
    const ev = { cluster: 'homelab', group: '', version: 'v1', resource: 'events', namespace: 'media' }
    const ev2 = { ...ev, group: 'events.k8s.io' }
    expect(affectedBy(keys.events(), ev)).toBe(true)
    expect(affectedBy(keys.events('homelab', 'all'), ev2)).toBe(true)
    expect(affectedBy(keys.events('edge-pi'), ev)).toBe(false)
    expect(affectedBy(keys.events(), pods)).toBe(false)
  })
  it('refreshes attention and the clusters list on a change to a triage kind', () => {
    for (const [group, resource] of [
      ['', 'pods'],
      ['', 'nodes'],
      ['apps', 'deployments'],
      ['apps', 'statefulsets'],
      ['apps', 'daemonsets'],
      ['batch', 'jobs'],
      ['batch', 'cronjobs'],
    ]) {
      const ch = { cluster: 'edge-pi', group, version: 'v1', resource, namespace: 'x' }
      expect(affectedBy(keys.attention(), ch), resource).toBe(true)
      expect(affectedBy(keys.clusters(), ch), resource).toBe(true)
    }
    const cm = { cluster: 'homelab', group: '', version: 'v1', resource: 'configmaps', namespace: 'media' }
    expect(affectedBy(keys.attention(), cm)).toBe(false)
    expect(affectedBy(keys.clusters(), cm)).toBe(false)
    // A same-named resource in another group is not the triage kind.
    expect(affectedBy(keys.attention(), { ...cm, group: 'example.com', resource: 'pods' })).toBe(false)
  })
  it('refreshes the pod grid on a change to pods or nodes only', () => {
    const ch = (resource: string, group = '') => ({ cluster: 'edge-pi', group, version: 'v1', resource, namespace: 'x' })
    expect(affectedBy(keys.podgrid(), ch('pods'))).toBe(true)
    expect(affectedBy(keys.podgrid(), ch('nodes'))).toBe(true)
    expect(affectedBy(keys.podgrid(), ch('deployments', 'apps'))).toBe(false)
    expect(affectedBy(keys.podgrid(), ch('configmaps'))).toBe(false)
  })
  it('refreshes a node-filtered pod list like the list it filters', () => {
    const ch = { cluster: 'homelab', group: '', version: 'v1', resource: 'pods', namespace: 'media' }
    expect(affectedBy(keys.list('homelab', '', 'v1', 'pods', '', '', 'worker-03'), ch)).toBe(true)
  })
})

describe('liveLabel', () => {
  const now = new Date('2026-11-22T12:00:00Z')
  const ok = (ago: number) => ({ dataUpdatedAt: now.getTime() - ago, isError: false })
  it('says live only for an open stream', () => {
    expect(liveLabel('live', ok(600_000), now)).toBe('live')
    expect(liveLabel('live', { ...ok(600_000), live: true }, now)).toBe('live')
  })
  it('otherwise says what the data is and how old', () => {
    expect(liveLabel('offline', ok(180_000), now)).toBe('offline · 3m ago')
    expect(liveLabel('connecting', ok(5_000), now)).toBe('connecting · 5s ago')
    expect(liveLabel('offline', { dataUpdatedAt: 0, isError: false }, now)).toBe('offline')
  })
  it('does not say live when the last refetch failed, even with the stream open', () => {
    expect(liveLabel('live', { ...ok(120_000), isError: true }, now)).toBe('not current · 2m ago')
  })
  it('says how old a list the server does not keep live is', () => {
    expect(liveLabel('live', { ...ok(60_000), live: false }, now)).toBe('not live · 1m ago')
    expect(liveLabel('live', { dataUpdatedAt: 0, isError: false, live: false }, now)).toBe('not live')
    // A cached answer for an unreachable cluster is as old as the cluster's
    // lastSeen, not as old as the fetch that brought it.
    const seen = new Date(now.getTime() - 240_000).toISOString()
    expect(liveLabel('live', { ...ok(1_000), live: false, asOf: seen }, now)).toBe('not live · 4m ago')
    // A closed stream is the bigger reason.
    expect(liveLabel('offline', { ...ok(60_000), live: false }, now)).toBe('offline · 1m ago')
  })
})

/** Just enough of the browser for startStream: EventSource, document, window, navigator. */
class FakeES {
  static all: FakeES[] = []
  static readonly CLOSED = 2
  readyState = 0
  closed = false
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  listeners = new Map<string, (e: { data: string }) => void>()
  constructor(readonly url: string) {
    FakeES.all.push(this)
  }
  addEventListener(type: string, fn: (e: { data: string }) => void) {
    this.listeners.set(type, fn)
  }
  close() {
    this.closed = true
    this.readyState = 2
  }
  open() {
    this.readyState = 1
    this.onopen?.()
  }
}

describe('startStream', () => {
  const docListeners = new Map<string, () => void>()
  const winListeners = new Map<string, () => void>()
  const doc = {
    hidden: false,
    addEventListener: (t: string, fn: () => void) => docListeners.set(t, fn),
    removeEventListener: (t: string) => docListeners.delete(t),
  }
  const nav = { onLine: true }
  let invalidate: ReturnType<typeof vi.fn>
  let stop: () => void
  /** Calls of invalidateQueries() with no filter: "everything is stale". */
  const invalidateAlls = () => invalidate.mock.calls.filter((c) => c.length === 0 || c[0] === undefined).length

  beforeEach(() => {
    FakeES.all = []
    doc.hidden = false
    nav.onLine = true
    vi.stubGlobal('EventSource', FakeES)
    vi.stubGlobal('document', doc)
    vi.stubGlobal('navigator', nav)
    vi.stubGlobal('window', {
      addEventListener: (t: string, fn: () => void) => winListeners.set(t, fn),
      removeEventListener: (t: string) => winListeners.delete(t),
    })
    invalidate = vi.fn(() => Promise.resolve())
    stop = startStream({ invalidateQueries: invalidate } as unknown as QueryClient)
  })
  afterEach(() => {
    stop()
    vi.unstubAllGlobals()
  })

  it('does not invalidate on the first open', () => {
    FakeES.all[0].open()
    expect(invalidate).not.toHaveBeenCalled()
  })

  it('invalidates everything exactly once on return from hidden, after the stream is open', () => {
    FakeES.all[0].open()
    doc.hidden = true
    docListeners.get('visibilitychange')!()
    expect(FakeES.all[0].closed).toBe(true)
    doc.hidden = false
    docListeners.get('visibilitychange')!()
    expect(FakeES.all).toHaveLength(2)
    expect(invalidateAlls()).toBe(0) // not before the stream is back
    FakeES.all[1].open()
    expect(invalidateAlls()).toBe(1)
  })

  it('invalidates everything exactly once on return from offline, after the stream is open', () => {
    FakeES.all[0].open()
    nav.onLine = false
    winListeners.get('offline')!()
    expect(FakeES.all[0].closed).toBe(true)
    nav.onLine = true
    winListeners.get('online')!()
    expect(invalidateAlls()).toBe(0)
    FakeES.all[1].open()
    expect(invalidateAlls()).toBe(1)
  })

  it('makes every cluster-dependent screen stale on a clusters event', () => {
    FakeES.all[0].open()
    FakeES.all[0].listeners.get('clusters')!({ data: '{}' })
    const invalidated = invalidate.mock.calls.map((c) => (c[0] as { queryKey: readonly unknown[] }).queryKey[0])
    expect(invalidated).toEqual(expect.arrayContaining(['clusters', 'attention', 'podgrid', 'overview', 'events', 'list', 'detail', 'kinds', 'search']))
    // Prefixes: each key covers every query of its kind.
    for (const c of invalidate.mock.calls) expect((c[0] as { queryKey: readonly unknown[] }).queryKey).toHaveLength(1)
  })

  it('turns a changed event on a triage kind into a predicate invalidation', () => {
    FakeES.all[0].open()
    FakeES.all[0].listeners.get('changed')!({ data: JSON.stringify(pods) })
    expect(invalidate).toHaveBeenCalledTimes(1)
    const { predicate } = invalidate.mock.calls[0][0] as { predicate: (q: { queryKey: readonly unknown[] }) => boolean }
    expect(predicate({ queryKey: keys.attention() })).toBe(true)
    expect(predicate({ queryKey: keys.list('homelab', '', 'v1', 'pods', '') })).toBe(true)
    expect(predicate({ queryKey: keys.search('x') })).toBe(true)
  })

  it('does not refetch an open detail on every new event unless its Events tab shows them', () => {
    FakeES.all[0].open()
    const ev = { cluster: 'homelab', group: '', version: 'v1', resource: 'events', namespace: 'media' }
    const detail = keys.detail('homelab', '', 'v1', 'pods', 'media', 'photo-ml-0')
    FakeES.all[0].listeners.get('changed')!({ data: JSON.stringify(ev) })
    const { predicate } = invalidate.mock.calls[0][0] as { predicate: (q: { queryKey: readonly unknown[] }) => boolean }
    expect(predicate({ queryKey: detail })).toBe(false)
    expect(predicate({ queryKey: keys.events('homelab', 'all') })).toBe(true)
    const off = watchDetailEvents(detail)
    expect(predicate({ queryKey: detail })).toBe(true)
    off()
    expect(predicate({ queryKey: detail })).toBe(false)
  })
})

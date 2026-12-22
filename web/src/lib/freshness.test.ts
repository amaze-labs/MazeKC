// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { detailNotice, lastKnown, loadState } from './freshness'

const now = new Date('2026-11-22T12:00:00Z')
const loaded = now.getTime() - 120_000

describe('detailNotice', () => {
  it('says nothing for a fresh detail on a reachable cluster', () => {
    expect(detailNotice({ error: null, hasData: true, dataUpdatedAt: loaded, cluster: { reachable: true } }, now)).toBeNull()
    expect(detailNotice({ error: null, hasData: true, dataUpdatedAt: loaded }, now)).toBeNull()
  })
  it('replaces the detail on a 404, even with old data on screen', () => {
    const err = new ApiError(404, 'pods "photo-ml-0" not found')
    expect(detailNotice({ error: err, hasData: true, dataUpdatedAt: loaded }, now)).toEqual({ kind: 'gone' })
    expect(detailNotice({ error: err, hasData: false, dataUpdatedAt: 0 }, now)).toEqual({ kind: 'gone' })
  })
  it('leaves a failed first load to the error state', () => {
    expect(detailNotice({ error: new ApiError(502, 'bad gateway'), hasData: false, dataUpdatedAt: 0 }, now)).toBeNull()
  })
  it('marks the last known state of an unreachable cluster with its age', () => {
    const cluster = { reachable: false, lastSeen: '2026-11-22T11:46:00Z' }
    expect(detailNotice({ error: null, hasData: true, dataUpdatedAt: loaded, cluster }, now)).toEqual({
      kind: 'unreachable',
      text: 'Cluster unreachable · last known state, 14m ago',
    })
    // It wins over a failed refetch: the cluster is the reason.
    expect(detailNotice({ error: new Error('timeout'), hasData: true, dataUpdatedAt: loaded, cluster }, now)?.kind).toBe('unreachable')
    expect(detailNotice({ error: null, hasData: true, dataUpdatedAt: loaded, cluster: { reachable: false } }, now)).toEqual({
      kind: 'unreachable',
      text: 'Cluster unreachable · last known state',
    })
  })
  it('marks data kept after a failed refetch as not current, with when it was loaded', () => {
    const err = new ApiError(500, 'boom')
    expect(detailNotice({ error: err, hasData: true, dataUpdatedAt: loaded, cluster: { reachable: true } }, now)).toEqual({
      kind: 'stale',
      text: 'Not current · last loaded 2m ago',
    })
    expect(detailNotice({ error: new TypeError('Failed to fetch'), hasData: true, dataUpdatedAt: loaded }, now)?.kind).toBe('stale')
  })
})

describe('lastKnown', () => {
  it('says nothing for a reachable cluster, or one not probed yet', () => {
    expect(lastKnown({ reachable: true, lastSeen: '2026-11-22T11:58:00Z' }, now)).toBe('')
    expect(lastKnown({ reachable: false }, now)).toBe('')
    expect(lastKnown(undefined, now)).toBe('')
  })
  it('gives the age of what an unreachable cluster last showed', () => {
    expect(lastKnown({ reachable: false, lastSeen: '2026-11-22T11:55:00Z', error: 'timeout' }, now)).toBe('last known 5m ago')
  })
  it('says not reachable for a cluster that never answered', () => {
    expect(lastKnown({ reachable: false, error: 'timeout' }, now)).toBe('not reachable')
  })
})

describe('loadState', () => {
  it('waits for the first answer, or says it failed', () => {
    expect(loadState({ data: undefined, isError: false })).toBe('loading')
    expect(loadState({ data: undefined, isError: true })).toBe('failed')
  })
  it('keeps what is loaded when a refetch fails', () => {
    expect(loadState({ data: ['a'], isError: false })).toBe('ready')
    expect(loadState({ data: [], isError: true })).toBe('ready')
  })
})

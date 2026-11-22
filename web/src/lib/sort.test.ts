// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import type { ClusterSummary, State } from './api'
import { clusterRank, clusterVerdict, Rank, sortByState, sortClusters, stateRank } from './sort'

const cluster = (name: string, over: Partial<ClusterSummary> = {}): ClusterSummary => ({
  name,
  color: '#7b61ff',
  reachable: true,
  synced: true,
  nodes: { total: 1, ready: 1 },
  pods: { total: 10, running: 10, pending: 0, failing: 0, completed: 0 },
  namespaces: 3,
  usage: null,
  issues: 0,
  ...over,
})

const pods = (failing: number, pending = 0) => ({ total: 10, running: 10 - failing - pending, pending, failing, completed: 0 })

describe('clusterRank', () => {
  it('ranks an unreachable cluster just below a failing one', () => {
    expect(clusterRank(cluster('a', { reachable: false }))).toBe(Rank.Unreachable)
  })
  it('puts failing pods or not-ready nodes first', () => {
    expect(clusterRank(cluster('a', { pods: pods(2), issues: 2 }))).toBe(Rank.Failing)
    expect(clusterRank(cluster('a', { nodes: { total: 3, ready: 2 }, issues: 1 }))).toBe(Rank.Failing)
  })
  it('orders failing before unreachable before warning', () => {
    expect(Rank.Failing).toBeLessThan(Rank.Unreachable)
    expect(Rank.Unreachable).toBeLessThan(Rank.Warning)
  })
  it('then anything else the server counts as an issue', () => {
    expect(clusterRank(cluster('a', { pods: pods(0, 1), issues: 1 }))).toBe(Rank.Warning)
    expect(clusterRank(cluster('a', { issues: 1 }))).toBe(Rank.Warning)
  })
  it('then a cluster still syncing, then a healthy one', () => {
    expect(clusterRank(cluster('a', { synced: false }))).toBe(Rank.Syncing)
    expect(clusterRank(cluster('a'))).toBe(Rank.Healthy)
  })
})

describe('sortClusters', () => {
  it('orders worst first, more failing first within a rank, config order otherwise', () => {
    const list = [
      cluster('ok-1'),
      cluster('warn', { issues: 1, pods: pods(0, 1) }),
      cluster('fail-1', { pods: pods(1), issues: 1 }),
      cluster('down', { reachable: false }),
      cluster('fail-3', { pods: pods(3), issues: 3 }),
      cluster('ok-2'),
    ]
    expect(sortClusters(list).map((c) => c.name)).toEqual(['fail-3', 'fail-1', 'down', 'warn', 'ok-1', 'ok-2'])
  })
  it('does not reorder its argument', () => {
    const list = [cluster('ok'), cluster('down', { reachable: false })]
    sortClusters(list)
    expect(list.map((c) => c.name)).toEqual(['ok', 'down'])
  })
})

describe('clusterVerdict', () => {
  it('names the grave state for failing pods', () => {
    expect(clusterVerdict(cluster('a', { pods: pods(3), issues: 3 }))).toEqual({ state: 'bad', label: '3 failing' })
  })
  it('says unreachable, not healthy, for a cluster it cannot see', () => {
    expect(clusterVerdict(cluster('a', { reachable: false }))).toEqual({ state: 'unknown', label: 'Unreachable' })
  })
  it('names not-ready nodes when no pod is failing', () => {
    expect(clusterVerdict(cluster('a', { nodes: { total: 3, ready: 2 }, issues: 1 }))).toEqual({
      state: 'bad',
      label: '1 node not ready',
    })
  })
  it('counts the other issues as a warning', () => {
    expect(clusterVerdict(cluster('a', { issues: 2, pods: pods(0, 2) }))).toEqual({ state: 'warn', label: '2 issues' })
    expect(clusterVerdict(cluster('a', { issues: 1 }))).toEqual({ state: 'warn', label: '1 issue' })
  })
  it('says syncing, then healthy', () => {
    expect(clusterVerdict(cluster('a', { synced: false }))).toEqual({ state: 'progress', label: 'Syncing' })
    expect(clusterVerdict(cluster('a'))).toEqual({ state: 'ok', label: 'Healthy' })
  })
})

describe('stateRank / sortByState', () => {
  it('ranks bad, warn, progress, unknown, ok, done', () => {
    const states: State[] = ['ok', 'done', 'unknown', 'progress', 'warn', 'bad']
    expect([...states].sort((a, b) => stateRank(a) - stateRank(b))).toEqual(['bad', 'warn', 'progress', 'unknown', 'ok', 'done'])
  })
  it('sorts items worst first, keeping the given order inside a state', () => {
    const items = [
      { name: 'a', status: { state: 'ok' as State, label: 'Running' } },
      { name: 'b', status: { state: 'bad' as State, label: 'Error' } },
      { name: 'c', status: { state: 'ok' as State, label: 'Running' } },
      { name: 'd', status: { state: 'warn' as State, label: 'Pending' } },
    ]
    expect(sortByState(items).map((i) => i.name)).toEqual(['b', 'd', 'a', 'c'])
  })
})

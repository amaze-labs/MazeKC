// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import type { ClusterSummary, State, Status } from './api'
import { clusterRank, sortByState, sortClusters, stateRank } from './sort'

const st = (state: State, label: string = state): Status => ({ state, label })

const cluster = (name: string, status: Status = st('ok', 'Healthy'), failing = 0): ClusterSummary => ({
  name,
  color: '#7b61ff',
  reachable: status.state !== 'unknown',
  synced: true,
  status,
  nodes: { total: 1, ready: 1 },
  pods: { total: 10, running: 10 - failing, pending: 0, failing, completed: 0 },
  namespaces: 3,
  usage: null,
  issues: failing,
})

describe('clusterRank', () => {
  it('reads the server status: failing, unreachable, warning, syncing, healthy', () => {
    const ranks = (['bad', 'unknown', 'warn', 'progress', 'ok'] as State[]).map((s) => clusterRank(cluster('a', st(s))))
    expect(ranks).toEqual([...ranks].sort((a, b) => a - b))
    expect(new Set(ranks).size).toBe(5)
  })
})

describe('sortClusters', () => {
  it('orders worst first, more failing first within a rank, config order otherwise', () => {
    const list = [
      cluster('ok-1'),
      cluster('warn', st('warn', '1 issue')),
      cluster('fail-1', st('bad', '1 failing'), 1),
      cluster('down', st('unknown', 'Unreachable')),
      cluster('fail-3', st('bad', '3 failing'), 3),
      cluster('sync', st('progress', 'Syncing')),
      cluster('ok-2'),
    ]
    expect(sortClusters(list).map((c) => c.name)).toEqual(['fail-3', 'fail-1', 'down', 'warn', 'sync', 'ok-1', 'ok-2'])
  })
  it('does not reorder its argument', () => {
    const list = [cluster('ok'), cluster('down', st('unknown', 'Unreachable'))]
    sortClusters(list)
    expect(list.map((c) => c.name)).toEqual(['ok', 'down'])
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

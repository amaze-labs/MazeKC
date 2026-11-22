// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import type { CellCounts, PodGrid } from './api'
import { addCounts, cellRuns, cellTotal, groupLabel, legendTotals, NO_COUNTS } from './podgrid'

// Invented data.
const c = (over: Partial<CellCounts>): CellCounts => ({ ...NO_COUNTS, ...over })
const grid = (cluster: string, reachable: boolean, counts: CellCounts): PodGrid => ({
  cluster,
  reachable,
  synced: true,
  counts,
  nodes: [],
  unscheduled: null,
  namespaces: [],
})

describe('cellRuns', () => {
  it('lists the states worst first and leaves out the empty ones', () => {
    expect(cellRuns(c({ ok: 3, bad: 1, done: 2, unknown: 1 }))).toEqual([
      { state: 'bad', n: 1 },
      { state: 'unknown', n: 1 },
      { state: 'ok', n: 3 },
      { state: 'done', n: 2 },
    ])
    expect(cellRuns(NO_COUNTS)).toEqual([])
  })
})

describe('cellTotal and addCounts', () => {
  it('count every square', () => {
    expect(cellTotal(c({ ok: 3, warn: 2, progress: 1 }))).toBe(6)
    expect(addCounts(c({ ok: 1, bad: 1 }), c({ ok: 2, done: 4 }))).toEqual(c({ ok: 3, bad: 1, done: 4 }))
  })
})

describe('legendTotals', () => {
  it('counts an unreachable cluster apart, as last seen', () => {
    const t = legendTotals([grid('homelab', true, c({ ok: 5, bad: 1 })), grid('staging', false, c({ ok: 4, warn: 1 })), grid('edge-pi', true, c({ ok: 2 }))])
    expect(t.live).toEqual(c({ ok: 7, bad: 1 }))
    expect(t.stale).toBe(5)
  })
})

describe('groupLabel', () => {
  it('says the group in words, worst first, without empty states', () => {
    expect(groupLabel('worker-03', c({ ok: 47, bad: 1, warn: 1, done: 2 }))).toBe('worker-03: 51 pods, 1 failing, 1 pending, 47 running, 2 completed')
  })
  it('says one pod, and no pods', () => {
    expect(groupLabel('cp-01', c({ ok: 1 }))).toBe('cp-01: 1 pod, 1 running')
    expect(groupLabel('worker-02', NO_COUNTS)).toBe('worker-02: no pods')
  })
})

// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * The pod grid of the Clusters screen: one square per pod, from the counts
 * of /api/podgrid. Pure helpers; the server already sorted the rows.
 */
import type { CellCounts, PodGrid } from './api'

export type CellState = keyof CellCounts

/** Squares are drawn worst first, in this order. */
export const CELL_ORDER: readonly CellState[] = ['bad', 'warn', 'progress', 'unknown', 'ok', 'done']

/** The word for each state, in the legend and in what a screen reader says. */
export const CELL_WORD: Record<CellState, string> = {
  bad: 'failing',
  warn: 'pending',
  progress: 'starting',
  unknown: 'unknown',
  ok: 'running',
  done: 'completed',
}

export const NO_COUNTS: CellCounts = { bad: 0, warn: 0, progress: 0, ok: 0, done: 0, unknown: 0 }

/** The runs of squares, worst first, empty states left out. */
export const cellRuns = (c: CellCounts) => CELL_ORDER.filter((s) => c[s] > 0).map((state) => ({ state, n: c[state] }))

export const cellTotal = (c: CellCounts) => CELL_ORDER.reduce((n, s) => n + c[s], 0)

export const addCounts = (a: CellCounts, b: CellCounts): CellCounts =>
  Object.fromEntries(CELL_ORDER.map((s) => [s, a[s] + b[s]])) as unknown as CellCounts

/**
 * The legend: squares of the clusters seen now, by state; an unreachable
 * cluster's pods are its last known state, so they only count as stale.
 */
export function legendTotals(grids: PodGrid[]): { live: CellCounts; stale: number } {
  let live = NO_COUNTS
  let stale = 0
  for (const g of grids) {
    if (g.reachable) live = addCounts(live, g.counts)
    else stale += cellTotal(g.counts)
  }
  return { live, stale }
}

/** What a row says to a screen reader: `worker-03: 51 pods, 1 failing, …`. */
export function groupLabel(name: string, c: CellCounts): string {
  const total = cellTotal(c)
  if (total === 0) return `${name}: no pods`
  const parts = cellRuns(c).map((r) => `${r.n} ${CELL_WORD[r.state]}`)
  return `${name}: ${total} ${total === 1 ? 'pod' : 'pods'}, ${parts.join(', ')}`
}

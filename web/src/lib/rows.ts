// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * How a list row is written and ordered. The server sends each object's
 * state and a few cells; this only arranges them: the first column and the
 * age to the right, the namespace and the other cells under the name, the
 * one-line why (the hint) last, and the worst objects first.
 */
import type { Column, Item, ResourceList } from './api'
import { DASH } from './format'
import { stateRank } from './sort'

export type SortBy = 'issues' | 'name' | 'newest'

export interface RowFacts {
  /** Under the name: the namespace, then the cells. */
  sub: string[]
  /** The one-line why, written after `sub` in the state's colour. */
  hint?: string
  /** To the right, under the badge: the first column and the age. */
  aside: string[]
}

const NUMBER = /^\d+$/

/** A cell as a fact: a bare number takes its column's name (`3 keys`); a zero or an unknown is left out. */
function fact(value: string | undefined, label: string): string | null {
  if (!value || value === DASH) return null
  if (NUMBER.test(value)) {
    if (value === '0') return null
    const name = label.toLowerCase()
    return `${value} ${value === '1' ? name.replace(/s$/, '') : name}`
  }
  return value
}

export function rowFacts(item: Item, columns: readonly Column[]): RowFacts {
  const cols = columns.filter((c) => c.id !== 'age')
  const [first, ...rest] = cols
  const hint = item.hint || undefined
  const aside = [first && fact(item.cells[first.id], first.label), item.cells.age].filter((v): v is string => !!v && v !== DASH)
  const sub = [item.namespace, ...rest.map((c) => fact(item.cells[c.id], c.label))].filter(
    (v): v is string => !!v && v !== hint,
  )
  return hint ? { sub, hint, aside } : { sub, aside }
}

const byName = (a: Item, b: Item) => a.name.localeCompare(b.name) || (a.namespace ?? '').localeCompare(b.namespace ?? '')

export function sortItems(items: readonly Item[], by: SortBy): Item[] {
  const list = [...items]
  if (by === 'name') return list.sort(byName)
  if (by === 'newest') return list.sort((a, b) => Date.parse(b.created) - Date.parse(a.created) || byName(a, b))
  return list.sort((a, b) => stateRank(a.status.state) - stateRank(b.status.state) || byName(a, b))
}

/** Whether the filter text is in the name, namespace, hint or a cell; a blank filter matches all. */
export function matchesFilter(item: Item, q: string): boolean {
  const needle = q.trim().toLowerCase()
  if (!needle) return true
  return [item.name, item.namespace, item.hint, ...Object.values(item.cells)].some((v) => !!v && v.toLowerCase().includes(needle))
}

/**
 * The line under a capped list: how much of it is shown, and the way to the
 * rest (a namespace, or the filter, which the server then applies too).
 */
export function truncatedNote(list: Pick<ResourceList, 'items' | 'total'>, filtering: boolean): string {
  const shown = `showing ${list.items.length} of ${list.total}`
  return filtering ? `${shown} matches — refine the filter` : `${shown} — pick a namespace or filter`
}

// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import type { Column, Item } from './api'
import { matchesFilter, rowFacts, sortItems, truncatedNote } from './rows'

const podCols: Column[] = [
  { id: 'ready', label: 'Ready' },
  { id: 'restarts', label: 'Restarts' },
  { id: 'node', label: 'Node' },
  { id: 'age', label: 'Age' },
]
const item = (name: string, state: Item['status']['state'], over: Partial<Item> = {}): Item => ({
  name,
  namespace: 'media',
  status: { state, label: state },
  created: '2026-11-22T01:00:00Z',
  cells: {},
  ...over,
})

describe('rowFacts', () => {
  it('puts the first column and the age aside, the namespace and the rest below the name', () => {
    const x = item('photo-ml', 'bad', { cells: { ready: '0/1', restarts: '11', node: 'gpu-01', age: '41m' }, hint: '11 restarts' })
    expect(rowFacts(x, podCols)).toEqual({ sub: ['media', 'gpu-01'], hint: '11 restarts', aside: ['0/1', '41m'] })
  })
  it('names bare numbers by their column and drops zeros and unknowns', () => {
    const x = item('web', 'ok', { cells: { ready: '1/1', restarts: '0', node: '—', age: '3d' } })
    expect(rowFacts(x, podCols)).toEqual({ sub: ['media'], aside: ['1/1', '3d'] })
    const cm = item('cfg', 'unknown', { cells: { keys: '3', age: '2d' } })
    expect(rowFacts(cm, [{ id: 'keys', label: 'Keys' }, { id: 'age', label: 'Age' }])).toEqual({ sub: ['media'], aside: ['3 keys', '2d'] })
    const one = item('cfg', 'unknown', { cells: { keys: '1', age: '2d' } })
    expect(rowFacts(one, [{ id: 'keys', label: 'Keys' }, { id: 'age', label: 'Age' }]).aside).toEqual(['1 key', '2d'])
  })
  it('has no namespace for a cluster-scoped object and copes with an age-only kind', () => {
    const n = item('cog', 'ok', { namespace: undefined, cells: { age: '9d' } })
    expect(rowFacts(n, [{ id: 'age', label: 'Age' }])).toEqual({ sub: [], aside: ['9d'] })
  })
  it('treats a null hint as none', () => {
    const x = item('web', 'ok', { cells: { age: '1d' }, hint: null as unknown as string })
    expect(rowFacts(x, [{ id: 'age', label: 'Age' }]).hint).toBeUndefined()
  })
})

describe('sortItems', () => {
  const list = [
    item('b', 'ok', { created: '2026-11-20T00:00:00Z' }),
    item('a', 'warn', { created: '2026-11-21T00:00:00Z' }),
    item('c', 'bad', { created: '2026-11-19T00:00:00Z' }),
    item('a', 'ok', { namespace: 'apps', created: '2026-11-22T00:00:00Z' }),
  ]
  it('issues first, then by name and namespace', () => {
    expect(sortItems(list, 'issues').map((i) => `${i.namespace}/${i.name}`)).toEqual(['media/c', 'media/a', 'apps/a', 'media/b'])
  })
  it('by name, then namespace', () => {
    expect(sortItems(list, 'name').map((i) => `${i.namespace}/${i.name}`)).toEqual(['apps/a', 'media/a', 'media/b', 'media/c'])
  })
  it('newest first', () => {
    expect(sortItems(list, 'newest').map((i) => i.name)).toEqual(['a', 'a', 'b', 'c'])
  })
})

describe('matchesFilter', () => {
  const x = item('photo-ml-6c9f', 'bad', { cells: { node: 'gpu-01' }, hint: 'CrashLoopBackOff' })
  it('matches name, namespace, hint and cell values, ignoring case', () => {
    expect(matchesFilter(x, 'PHOTO')).toBe(true)
    expect(matchesFilter(x, 'media')).toBe(true)
    expect(matchesFilter(x, 'crashloop')).toBe(true)
    expect(matchesFilter(x, 'gpu')).toBe(true)
    expect(matchesFilter(x, 'search')).toBe(false)
    expect(matchesFilter(x, '  ')).toBe(true)
  })
})

describe('truncatedNote', () => {
  const items = Array.from({ length: 3 }, (_, i) => ({ name: `p-${i}` }) as Item)
  it('says how much of a capped list is shown and how to reach the rest', () => {
    expect(truncatedNote({ items, total: 5200 }, false)).toBe('showing 3 of 5200 — pick a namespace or filter')
    expect(truncatedNote({ items, total: 40 }, true)).toBe('showing 3 of 40 matches — refine the filter')
  })
})

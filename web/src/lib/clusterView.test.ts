// SPDX-License-Identifier: AGPL-3.0-or-later
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { getClusterView, getGridGroup, setClusterView, setGridGroup } from './clusterView'

beforeEach(() => {
  const m = new Map<string, string>()
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
    clear: () => m.clear(),
  })
})
afterEach(() => vi.unstubAllGlobals())

describe('clusterView', () => {
  it('starts as a list grouped by node', () => {
    expect(getClusterView()).toBe('list')
    expect(getGridGroup()).toBe('node')
  })
  it('remembers the choice', () => {
    setClusterView('grid')
    setGridGroup('namespace')
    expect(getClusterView()).toBe('grid')
    expect(getGridGroup()).toBe('namespace')
    expect(localStorage.getItem('mazekc.clusters.view')).toBe('grid')
  })
  it('ignores a stored value it does not know', () => {
    localStorage.setItem('mazekc.clusters.group', 'pod')
    expect(getGridGroup()).toBe('node')
  })
  it('keeps the choice for the session when storage throws', () => {
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new Error('denied')
      },
      setItem: () => {
        throw new Error('denied')
      },
      removeItem: () => {},
      clear: () => {},
    })
    setGridGroup('cluster')
    expect(getGridGroup()).toBe('cluster')
  })
  it('follows the choice when storage reads but will not write (quota full)', () => {
    vi.stubGlobal('localStorage', {
      getItem: () => 'grid',
      setItem: () => {
        throw new Error('QuotaExceededError')
      },
      removeItem: () => {},
      clear: () => {},
    })
    setClusterView('list')
    expect(getClusterView()).toBe('list')
  })
})

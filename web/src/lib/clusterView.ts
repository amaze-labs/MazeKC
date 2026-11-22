// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * How the Clusters screen is shown — a list or the pod grid, and how the
 * grid is grouped — remembered per viewer in localStorage. With storage
 * unavailable the choice lasts the session.
 */
import { useCallback, useSyncExternalStore } from 'react'

export type ClusterView = 'list' | 'grid'
export type GridGroup = 'node' | 'namespace' | 'cluster'

const listeners = new Set<() => void>()
const memory = new Map<string, string>()
/** Keys whose last write storage refused: memory holds the choice for them. */
const unsaved = new Set<string>()

function choice<T extends string>(key: string, allowed: readonly T[], fallback: T) {
  const get = (): T => {
    let v: string | null | undefined
    try {
      v = unsaved.has(key) ? memory.get(key) : localStorage.getItem(key)
    } catch {
      v = memory.get(key)
    }
    return allowed.includes(v as T) ? (v as T) : fallback
  }
  const set = (v: T) => {
    memory.set(key, v)
    try {
      localStorage.setItem(key, v)
      unsaved.delete(key)
    } catch {
      unsaved.add(key) // kept in memory for this session
    }
    for (const l of listeners) l()
  }
  return [get, set] as const
}

export const [getClusterView, setClusterView] = choice<ClusterView>('mazekc.clusters.view', ['list', 'grid'], 'list')
export const [getGridGroup, setGridGroup] = choice<GridGroup>('mazekc.clusters.group', ['node', 'namespace', 'cluster'], 'node')

const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => {
    listeners.delete(l)
  }
}

export function useClusterView(): [ClusterView, (v: ClusterView) => void] {
  return [useSyncExternalStore(subscribe, getClusterView), useCallback((v: ClusterView) => setClusterView(v), [])]
}

export function useGridGroup(): [GridGroup, (g: GridGroup) => void] {
  return [useSyncExternalStore(subscribe, getGridGroup), useCallback((g: GridGroup) => setGridGroup(g), [])]
}

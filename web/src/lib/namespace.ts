// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * The namespace picked for each cluster, remembered in localStorage under
 * `kubemaze.ns.<cluster>`. "" means all namespaces, the default.
 */
import { useCallback, useSyncExternalStore } from 'react'

const key = (cluster: string) => `kubemaze.ns.${cluster}`
const listeners = new Set<() => void>()
const memory = new Map<string, string>() // when storage is unavailable

export function getNamespace(cluster: string): string {
  try {
    return localStorage.getItem(key(cluster)) ?? ''
  } catch {
    return memory.get(cluster) ?? ''
  }
}

export function setNamespace(cluster: string, ns: string) {
  memory.set(cluster, ns)
  try {
    if (ns) localStorage.setItem(key(cluster), ns)
    else localStorage.removeItem(key(cluster))
  } catch {
    /* kept in memory for this session */
  }
  for (const l of listeners) l()
}

/** [namespace, setNamespace] for one cluster; "" = all namespaces. */
export function useNamespace(cluster: string): [string, (ns: string) => void] {
  const ns = useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => getNamespace(cluster),
  )
  const set = useCallback((v: string) => setNamespace(cluster, v), [cluster])
  return [ns, set]
}

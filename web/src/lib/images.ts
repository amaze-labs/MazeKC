// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * The Images screen's small pieces: the cluster filter, remembered in
 * localStorage under `mazekc.images.off` as the clusters left out (so a
 * cluster added later shows by default), and how ages, dates and the
 * workloads behind an image are said. States come from the server.
 */
import { useCallback, useSyncExternalStore } from 'react'
import { useClusters } from './queries'

const KEY = 'mazekc.images.off'
const listeners = new Set<() => void>()
let memory: string[] = [] // when storage is unavailable
let snapshot: { raw: string; off: string[] } = { raw: '', off: [] }

function read(): string {
  try {
    return localStorage.getItem(KEY) ?? ''
  } catch {
    return JSON.stringify(memory)
  }
}

/** The clusters left out of the Images screen. */
export function getExcluded(): string[] {
  const raw = read()
  if (raw === snapshot.raw) return snapshot.off
  let off: string[] = []
  try {
    const v: unknown = JSON.parse(raw || '[]')
    if (Array.isArray(v)) off = v.filter((x): x is string => typeof x === 'string')
  } catch {
    off = []
  }
  snapshot = { raw, off }
  return off
}

export function setExcluded(off: string[]) {
  memory = [...new Set(off)].sort()
  try {
    if (memory.length === 0) localStorage.removeItem(KEY)
    else localStorage.setItem(KEY, JSON.stringify(memory))
  } catch {
    // kept in memory for this session
  }
  for (const l of listeners) l()
}

/** [clusters left out, toggle one in or out]. */
export function useExcluded(): [string[], (cluster: string) => void] {
  const off = useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    getExcluded,
  )
  const toggle = useCallback((cluster: string) => {
    const cur = getExcluded()
    setExcluded(cur.includes(cluster) ? cur.filter((c) => c !== cluster) : [...cur, cluster])
  }, [])
  return [off, toggle]
}

/**
 * What to ask the server for: null (every cluster) when none is left out,
 * else the configured clusters still in, in their order. Names left out
 * that are no longer configured do not count.
 */
export function pickedClusters(all: string[], off: string[]): string[] | null {
  const out = all.filter((c) => !off.includes(c))
  return out.length === all.length ? null : out
}

const PLURAL: Record<string, string> = {
  Deployment: 'deployments',
  StatefulSet: 'statefulsets',
  DaemonSet: 'daemonsets',
  CronJob: 'cronjobs',
  Job: 'jobs',
  Pod: 'pods',
}

/** "1 deployment", "2 statefulsets"; "3 workloads" when the kinds are mixed. */
export function workloadsLabel(kinds: Record<string, number>, workloads: number): string {
  const entries = Object.entries(kinds).filter(([, n]) => n > 0)
  if (entries.length === 1) {
    const [kind, n] = entries[0]
    const plural = PLURAL[kind] ?? `${kind.toLowerCase()}s`
    return `${n} ${n === 1 ? plural.replace(/s$/, '') : plural}`
  }
  return `${workloads} ${workloads === 1 ? 'workload' : 'workloads'}`
}

/** A release date the way the screen says it: "2 Oct 2025"; "" when unknown. */
export function releaseDate(iso: string | undefined): string {
  if (!iso) return ''
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return ''
  return new Date(t).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })
}

/** How old a release is, as the server says ages: "3 d", "14 mo", "8 yr"; "" when unknown. */
export function releaseAge(iso: string | undefined, now: Date = new Date()): string {
  if (!iso) return ''
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return ''
  const days = Math.max(0, Math.floor((now.getTime() - t) / 86_400_000))
  if (days < 90) return `${days} d`
  if (days < 730) return `${Math.floor((days * 12) / 365)} mo`
  return `${Math.floor(days / 365)} yr`
}

/** The route of one image's detail. */
export const imagePath = (repo: string) => `/images/detail?repo=${encodeURIComponent(repo)}`

/** The repository's registry and path without its name: "docker.io/library". */
export function repoHome(repo: string): string {
  const i = repo.lastIndexOf('/')
  return i > 0 ? repo.slice(0, i) : repo
}

/**
 * The clusters to ask the server for. A pick needs the cluster list: until
 * it is there `ready` is false, and `error` says why it cannot come.
 */
export function pickOf(
  off: string[],
  clusters: { data: { name: string }[] | undefined; error: Error | null },
): { picked: string[] | null; ready: boolean; error: Error | null } {
  // Nothing left out: every cluster, no need to wait for the list.
  if (off.length === 0) return { picked: null, ready: true, error: null }
  if (!clusters.data) return { picked: [], ready: false, error: clusters.error }
  return { picked: pickedClusters(clusters.data.map((c) => c.name), off), ready: true, error: null }
}

/** The clusters picked on the Images screen, as the server is asked for them. */
export function usePickedClusters() {
  const clusters = useClusters()
  const [off, toggle] = useExcluded()
  return { ...pickOf(off, clusters), toggle }
}

/** What a filter that matches no image says. */
export const noneShown = (show: 'newer' | 'unmaintained') => (show === 'newer' ? 'No image has a newer release' : 'No image looks unmaintained')

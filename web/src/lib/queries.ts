// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * TanStack Query keys and hooks. The SSE stream invalidates by these keys
 * (lib/stream.ts), so every screen must read through them. Groups in keys
 * are always the JSON form: "" for core.
 */
import { QueryClient, useQuery } from '@tanstack/react-query'
import {
  ApiError,
  getAttention,
  getClusters,
  getEvents,
  getKinds,
  getObject,
  getOverview,
  getPodGrid,
  groupOf,
  listResources,
  search,
} from './api'

const g = (group: string) => groupOf(group)

export const keys = {
  clusters: () => ['clusters'] as const,
  overview: (c: string) => ['overview', c] as const,
  kinds: (c: string) => ['kinds', c] as const,
  /** ns "" = all namespaces; q "" = no server-side filter; node "" = any node, "_" = none (pods only). */
  list: (c: string, group: string, v: string, r: string, ns: string, q = '', node = '') =>
    ['list', c, g(group), v, r, ns, q, node] as const,
  /** ns "_" (or "") = cluster scope. */
  detail: (c: string, group: string, v: string, r: string, ns: string, name: string) =>
    ['detail', c, g(group), v, r, ns || '_', name] as const,
  attention: () => ['attention'] as const,
  podgrid: () => ['podgrid'] as const,
  events: (cluster = '', type: 'Warning' | 'all' = 'Warning') => ['events', cluster, type] as const,
  search: (q: string) => ['search', q] as const,
}

export function makeQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        // The stream says when something changed; until then the cache is
        // right. A slow poll covers a stream that silently stalled.
        staleTime: 30_000,
        refetchInterval: 60_000,
        refetchOnWindowFocus: false,
        retry: (n, err) => !(err instanceof ApiError && [401, 403, 404].includes(err.status)) && n < 2,
      },
    },
  })
}

export const useClusters = () => useQuery({ queryKey: keys.clusters(), queryFn: ({ signal }) => getClusters(signal) })

export const useOverview = (c: string) =>
  useQuery({ queryKey: keys.overview(c), queryFn: ({ signal }) => getOverview(c, signal), enabled: !!c })

export const useKinds = (c: string) => useQuery({ queryKey: keys.kinds(c), queryFn: ({ signal }) => getKinds(c, signal), enabled: !!c })

export const useList = (c: string, group: string, v: string, r: string, ns = '', q = '', enabled = true, node = '') =>
  useQuery({
    queryKey: keys.list(c, group, v, r, ns, q, node),
    queryFn: ({ signal }) => listResources(c, group, v, r, ns, signal, q, node),
    enabled: enabled && !!c && !!r,
  })

export const useDetail = (c: string, group: string, v: string, r: string, ns: string, name: string) =>
  useQuery({
    queryKey: keys.detail(c, group, v, r, ns, name),
    queryFn: ({ signal }) => getObject(c, { group, version: v, resource: r, namespace: ns === '_' ? '' : ns, name }, signal),
    enabled: !!c && !!name,
  })

export const usePodGrid = (enabled = true) =>
  useQuery({ queryKey: keys.podgrid(), queryFn: ({ signal }) => getPodGrid(signal), enabled })

export const useAttention = () => useQuery({ queryKey: keys.attention(), queryFn: ({ signal }) => getAttention(signal) })

export const useEvents = (cluster = '', type: 'Warning' | 'all' = 'Warning') =>
  useQuery({ queryKey: keys.events(cluster, type), queryFn: ({ signal }) => getEvents({ cluster, type }, signal) })

export const useSearch = (q: string) =>
  useQuery({ queryKey: keys.search(q), queryFn: ({ signal }) => search(q, signal), enabled: q.trim().length > 0 })

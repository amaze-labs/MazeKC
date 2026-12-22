// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * The MazeKC API, typed. Shapes follow the design spec and what the server
 * actually sends (see the Task 4 notes): JSON `group` is "" for the core
 * group while URLs say `core`; cluster-scoped objects have no namespace and
 * use `_` in URLs; unknown counts are null, never 0. An optional field
 * (`field?: T`) is left out when empty, never sent as null: only the fields
 * typed `T | null` can be null (the server's json_test guards this).
 */

export type State = 'ok' | 'progress' | 'warn' | 'bad' | 'done' | 'unknown'
export interface Status {
  state: State
  label: string
  reason?: string
  message?: string
}

export interface ResourceRef {
  group: string
  version: string
  resource: string
  kind: string
  namespace?: string
  name: string
}

export interface Event {
  cluster: string
  type: 'Normal' | 'Warning'
  reason: string
  message: string
  count: number
  firstSeen: string
  lastSeen: string
  object: ResourceRef
  /** The tag's tone, graded by the server: a grave Warning is bad, another warn, Normal unknown. */
  tone: Extract<State, 'bad' | 'warn' | 'unknown'>
}

/** cpu in cores, memory in bytes; used is null without metrics-server. */
export interface Quantity {
  used: number | null
  allocatable: number
  requested: number
}

export interface ClusterSummary {
  name: string
  color: string
  context?: string
  reachable: boolean
  synced: boolean
  error?: string
  lastSeen?: string
  latencyMs?: number
  version?: string
  distribution?: string
  /** The cluster's one badge, computed by the server. */
  status: Status
  /** status: the "ready/total nodes ready" badge; absent while unreachable or without nodes. */
  nodes: { total: number; ready: number; status?: Status }
  pods: { total: number; running: number; pending: number; failing: number; completed: number }
  namespaces: number
  usage: { cpu: Quantity; memory: Quantity; pods: { used: number; allocatable: number } } | null
  issues: number
  topIssue?: { ref: ResourceRef; status: Status }
}

/** Pods per display state: one grid square each. */
export interface CellCounts {
  bad: number
  warn: number
  progress: number
  ok: number
  done: number
  unknown: number
}

/** One cluster of /api/podgrid: counts only, rows worst first. */
export interface PodGrid {
  cluster: string
  reachable: boolean
  synced: boolean
  lastSeen?: string
  error?: string
  counts: CellCounts
  nodes: { name: string; status: Status; counts: CellCounts }[]
  /** Pods no node runs; null when there are none. */
  unscheduled: CellCounts | null
  namespaces: { name: string; counts: CellCounts }[]
}

export interface ClusterNode {
  name: string
  roles: string[]
  status: Status
  cpu: Quantity
  memory: Quantity
  pods: number
  podsAllocatable: number
  version: string
  info: string
}

export type CategoryId = 'workloads' | 'network' | 'config' | 'storage' | 'cluster' | 'custom'
export interface Category {
  id: CategoryId
  count: number | null
  failing: number | null
  pending: number | null
}

export interface Overview {
  cluster: ClusterSummary
  nodes: ClusterNode[]
  categories: Category[]
  warnings: Event[]
}

export interface Kind {
  group: string
  version: string
  resource: string
  kind: string
  namespaced: boolean
  category: CategoryId
  count: number | null
  issues: number | null
}

export interface Column {
  id: string
  label: string
}

export interface Item {
  name: string
  namespace?: string
  status: Status
  created: string
  cells: Record<string, string>
  hint?: string
}

/**
 * A list is capped (1000 items) after sorting worst first: bad and warn
 * items are never cut. `total` is how many objects matched; `truncated`
 * says `items` holds fewer.
 */
export interface ResourceList {
  kind: string
  namespaced: boolean
  columns: Column[]
  items: Item[]
  total: number
  truncated?: boolean
  live: boolean
  forbidden?: boolean
}

export interface Fact {
  label: string
  value: string
  ref?: ResourceRef
}

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  good: boolean
}

export interface Container {
  name: string
  init: boolean
  /** An init container that runs for the pod's whole life. */
  sidecar?: boolean
  image: string
  state: Status
  ready: boolean
  restarts: number
  lastTermination?: { reason: string; exitCode: number; startedAt: string; finishedAt: string }
  requests: { cpu?: string; memory?: string }
  limits: { cpu?: string; memory?: string }
}

export interface Detail {
  ref: ResourceRef
  status: Status
  created: string
  object: Record<string, unknown>
  facts: Fact[]
  owners: ResourceRef[]
  related: { rel: string; ref: ResourceRef; status?: Status }[]
  containers?: Container[]
  conditions: Condition[]
  events: Event[]
  secret?: { keys: { name: string; bytes: number }[]; revealable: boolean }
  usage?: { container: string; cpu: number; memory: number }[]
}

export interface LogLine {
  ts: string
  text: string
}
export interface Logs {
  lines: LogLine[]
  truncated: boolean
}

/**
 * One cause: an object in bad/warn, with the failing pods (and, under a
 * CronJob, the Jobs) of that object folded into it and counted.
 */
export interface AttentionItem {
  cluster: string
  ref: ResourceRef
  status: Status
  since?: string
  pods?: number
  jobs?: number
}
export interface Attention {
  items: AttentionItem[]
  /** lastSeen is "" when the cluster was never seen. */
  unreachable: { cluster: string; error: string; lastSeen: string }[]
}

export interface SearchResult {
  cluster: string
  ref: ResourceRef
  status: Status
}

/** A tag and when it came out; released is absent when the registry did not say. */
export interface Release {
  tag: string
  released?: string
}

/** One repository on the Images screen, over the clusters picked. */
export interface ImageRow {
  repo: string
  name: string
  /** The mirror the images are pulled through, if any. */
  via?: string
  /** The age of the oldest release in use, graded by the server. */
  status: Status
  /** The oldest release in use; a digest-only image says "@<12 hex>". */
  inUse: Release
  otherTags?: number
  newest?: Release
  /** The newest release with the same major version, when newest is in another one. */
  inLine?: Release
  upToDate: boolean
  lastRelease?: string
  unmaintained: boolean
  clusters: string[]
  workloads: number
  kinds: Record<string, number>
  /** Why the registry could not be read; dates of an earlier read may still be shown. */
  error?: string
  readAt?: string
}

export interface ImageCluster {
  name: string
  images: number
  reachable: boolean
  selected: boolean
  lastSeen?: string
}

export interface Images {
  /** false: the server does not read registries (images.enabled: false). */
  lookups: boolean
  clusters: ImageCluster[]
  summary: { total: number; bad: number; warn: number; ok: number; unknown: number; newer: number; unmaintained: number }
  images: ImageRow[]
  readAt?: string
}

export interface ImageUse {
  cluster: string
  ref: ResourceRef
  container: string
  tag: string
  digest?: string
  released?: string
  status: Status
}

export interface ImageRelease {
  tag: string
  released?: string
  /** The clusters running it. */
  inUse?: string[]
  newest?: boolean
  inLine?: boolean
}

export interface ImageDetail {
  image: ImageRow
  uses: ImageUse[]
  releases: ImageRelease[]
  moreReleases?: number
  lookups: boolean
  nextCheck?: string
}

/** The `changed` event of /api/stream; group "" is core, namespace "" is cluster scope. */
export interface Changed {
  cluster: string
  group: string
  version: string
  resource: string
  namespace: string
}

// ---------------------------------------------------------------- transport

export class ApiError extends Error {
  readonly status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

/**
 * The server marks its own session rejections with this header, so a 401
 * from anything else can never look like a dead session.
 */
export const AUTH_HEADER = 'X-MazeKC-Auth'

let onUnauthenticated: () => void = () => {}
/** Registered by the auth provider so a dead session lands on /login. */
export function setUnauthenticatedHandler(fn: () => void) {
  onUnauthenticated = fn
}

/** Set when the network itself failed, cleared by the next answer. */
let networkDown = false
const netListeners = new Set<() => void>()
function setNetworkDown(v: boolean) {
  if (networkDown === v) return
  networkDown = v
  for (const l of netListeners) l()
}
export const network = {
  down: () => networkDown,
  subscribe: (l: () => void) => {
    netListeners.add(l)
    return () => {
      netListeners.delete(l)
    }
  },
}

async function errorText(res: Response): Promise<string> {
  const text = await res.text()
  try {
    const body = JSON.parse(text) as { error?: string }
    return body.error ?? text
  } catch {
    return text.trim() || res.statusText
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      credentials: 'same-origin',
      ...init,
      headers: { Accept: 'application/json', ...(init?.body ? { 'Content-Type': 'application/json' } : {}), ...init?.headers },
    })
  } catch (err) {
    if ((err as Error).name !== 'AbortError') setNetworkDown(true)
    throw err
  }
  setNetworkDown(false)
  if (res.status === 401 && res.headers.get(AUTH_HEADER)) {
    onUnauthenticated()
    throw new ApiError(401, 'session expired')
  }
  if (!res.ok) throw new ApiError(res.status, await errorText(res))
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

const get = <T>(path: string, signal?: AbortSignal) => request<T>(path, { signal })
const enc = encodeURIComponent

/** The URL segment for a group: `core` stands for the JSON "". */
export const groupSeg = (group: string) => (group === '' ? 'core' : group)
/** And back: `core` in a URL is the JSON "". */
export const groupOf = (seg: string) => (seg === 'core' ? '' : seg)
/** The URL segment for a namespace: `_` for cluster scope. */
export const nsSeg = (ns: string | undefined) => (ns ? ns : '_')

const clusterBase = (c: string) => `/api/clusters/${enc(c)}`
const resBase = (c: string, g: string, v: string, r: string) =>
  `${clusterBase(c)}/r/${enc(groupSeg(g))}/${enc(v)}/${enc(r)}`

// ---------------------------------------------------------------- endpoints

export const getClusters = (signal?: AbortSignal) =>
  get<{ clusters: ClusterSummary[] }>('/api/clusters', signal).then((b) => b.clusters)

export const getPodGrid = (signal?: AbortSignal) => get<{ clusters: PodGrid[] }>('/api/podgrid', signal).then((b) => b.clusters)

/** `?namespace=` when one is picked: "" = all namespaces. */
const nsQuery = (namespace: string) => (namespace ? `?${new URLSearchParams({ namespace })}` : '')

/** `namespace` narrows the categories only; the summary, nodes and warnings are the whole cluster's. */
export const getOverview = (cluster: string, namespace = '', signal?: AbortSignal) =>
  get<Overview>(`${clusterBase(cluster)}/overview${nsQuery(namespace)}`, signal)

/** With a `namespace`, namespaced kinds count that namespace only; cluster-scoped ones the whole cluster. */
export const getKinds = (cluster: string, namespace = '', signal?: AbortSignal) =>
  get<{ kinds: Kind[] }>(`${clusterBase(cluster)}/kinds${nsQuery(namespace)}`, signal).then((b) => b.kinds)

/**
 * `namespace` empty or undefined = all namespaces. `group` may be "" or
 * "core". `q` keeps the objects whose name, namespace, hint or a cell
 * contains it, on the server, before the cap: it finds what a truncated list
 * left out. `node`
 * (pods only) keeps the pods on that node, `_` the pods on none.
 */
export const listResources = (
  cluster: string,
  group: string,
  version: string,
  resource: string,
  namespace?: string,
  signal?: AbortSignal,
  q?: string,
  node?: string,
) => {
  const p = new URLSearchParams()
  if (namespace) p.set('namespace', namespace)
  if (q) p.set('q', q)
  if (node) p.set('node', node)
  const s = p.toString()
  return get<ResourceList>(`${resBase(cluster, groupOf(group), version, resource)}${s ? `?${s}` : ''}`, signal)
}

export const getObject = (cluster: string, ref: Pick<ResourceRef, 'group' | 'version' | 'resource' | 'namespace' | 'name'>, signal?: AbortSignal) =>
  get<Detail>(`${resBase(cluster, groupOf(ref.group), ref.version, ref.resource)}/${enc(nsSeg(ref.namespace))}/${enc(ref.name)}`, signal)

export interface LogOptions {
  container?: string
  previous?: boolean
  tail?: number
}
const logQuery = (o: LogOptions) => {
  const p = new URLSearchParams()
  if (o.container) p.set('container', o.container)
  if (o.previous) p.set('previous', '1')
  if (o.tail !== undefined) p.set('tail', String(o.tail))
  const s = p.toString()
  return s ? `?${s}` : ''
}

export const getLogs = (cluster: string, namespace: string, pod: string, opts: LogOptions = {}, signal?: AbortSignal) =>
  get<Logs>(`${clusterBase(cluster)}/logs/${enc(namespace)}/${enc(pod)}${logQuery(opts)}`, signal)

/** The URL of the follow stream (SSE `line` {ts,text} and `end` {}), for an EventSource. */
export const logStreamURL = (cluster: string, namespace: string, pod: string, container?: string, tail = 0) =>
  `${clusterBase(cluster)}/logs/${enc(namespace)}/${enc(pod)}/stream${logQuery({ container, tail })}`

/** A revealed Secret value; a value that is not UTF-8 text comes base64-encoded. */
export interface Revealed {
  value: string
  encoding?: 'base64'
}

/** One Secret value; never cached. 403 when the server does not allow it. */
export const revealSecret = (cluster: string, namespace: string, name: string, key: string) =>
  get<Revealed>(`${clusterBase(cluster)}/r/core/v1/secrets/${enc(namespace)}/${enc(name)}/reveal?key=${enc(key)}`)

export const getAttention = (signal?: AbortSignal) => get<Attention>('/api/attention', signal)

export const getEvents = (opts: { cluster?: string; type?: 'Warning' | 'all' } = {}, signal?: AbortSignal) => {
  const p = new URLSearchParams()
  if (opts.cluster) p.set('cluster', opts.cluster)
  if (opts.type) p.set('type', opts.type)
  const s = p.toString()
  return get<{ events: Event[] }>(`/api/events${s ? `?${s}` : ''}`, signal).then((b) => b.events)
}

/** `clusters` null = every cluster; a list (maybe empty) = those only. */
const clustersQuery = (clusters: string[] | null) => (clusters === null ? '' : `clusters=${enc(clusters.join(','))}`)

export const getImages = (clusters: string[] | null, signal?: AbortSignal) => {
  const q = clustersQuery(clusters)
  return get<Images>(`/api/images${q ? `?${q}` : ''}`, signal)
}

export const getImageDetail = (repo: string, clusters: string[] | null, signal?: AbortSignal) => {
  const q = clustersQuery(clusters)
  return get<ImageDetail>(`/api/images/detail?repo=${enc(repo)}${q ? `&${q}` : ''}`, signal)
}

export const search = (q: string, signal?: AbortSignal) =>
  get<{ results: SearchResult[] }>(`/api/search?q=${enc(q)}`, signal).then((b) => b.results)

export const login = (password: string) =>
  request<void>('/api/login', { method: 'POST', body: JSON.stringify({ password }) })

export const logout = () => request<void>('/api/logout', { method: 'POST' })

/** Resolves true with a live session, false without one; throws on any other failure. */
export const session = async (): Promise<boolean> => {
  try {
    await get<{ authenticated: boolean }>('/api/session')
    return true
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) return false
    throw err
  }
}

export const getVersion = () => get<{ version: string }>('/api/version').then((b) => b.version)

// The route helpers live in paths.ts; re-exported so callers of the API
// find them next to the refs they take.
export { categoryPath, clusterPath, listPath, refPath } from './paths'

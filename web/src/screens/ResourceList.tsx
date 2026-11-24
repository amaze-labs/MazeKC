// SPDX-License-Identifier: AGPL-3.0-or-later
import { useEffect, useMemo, useRef, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { ChevronDown, Inbox, Lock, Search as SearchIcon, WifiOff, X } from 'lucide-react'
import type { Column, Item, Kind, ResourceList as List } from '../lib/api'
import { ApiError, groupOf } from '../lib/api'
import { DASH } from '../lib/format'
import { kindPlural } from '../lib/kinds'
import { useWidth } from '../lib/media'
import { getNamespace, useNamespace } from '../lib/namespace'
import { backState } from '../lib/nav'
import { clusterPath, refPath } from '../lib/paths'
import { keys, useClusters, useKinds, useList } from '../lib/queries'
import { matchesFilter, rowFacts, sortItems, truncatedNote, type SortBy } from '../lib/rows'
import { useSelectedPath } from '../lib/selected'
import { liveLabel, useLive } from '../lib/stream'
import { STRIPE, TEXT } from '../lib/tone'
import { Badge } from '../components/Badge'
import { Card } from '../components/Card'
import { Empty } from '../components/Empty'
import { NamespacePicker } from '../components/NamespacePicker'
import { GroupHead, ResourceRow } from '../components/ResourceRow'
import { TopBar } from '../components/TopBar'

/** `/c/:cluster/r/:group/:version/:resource`: one kind's objects, on its own. */
export function ResourceList() {
  const { cluster = '', group = '', version = '', resource = '' } = useParams()
  const kinds = useKinds(cluster)
  const g = groupOf(group)
  const kind = kinds.data?.find((k) => k.group === g && k.resource === resource)
  const [ns] = useNamespace(cluster)
  // The pod grid's node rows open the pods of one node (`_` = of none).
  const [params, setParams] = useSearchParams()
  const node = g === '' && resource === 'pods' ? (params.get('node') ?? '') : ''
  const list = useList(cluster, g, version, resource, node || kind?.namespaced === false ? '' : ns, '', true, node)
  const name = kind?.kind ?? list.data?.kind
  const title = name ? kindPlural(name) : resource
  return (
    <div className="px-4 pb-6">
      <TopBar back={{ to: clusterPath(cluster), label: cluster }} right={<NamespacePicker cluster={cluster} />} />
      <h1 className="t-title mt-2">{title}</h1>
      <ListSummary cluster={cluster} list={list.data} updatedAt={list.dataUpdatedAt} failed={list.isError} />
      {node && (
        <div className="mt-3 flex">
          <button
            type="button"
            onClick={() => setParams({}, { replace: true })}
            aria-label="Show the pods of every node"
            className="t-mono inline-flex items-center gap-1.5 rounded-badge border border-ink bg-ink px-2 py-1 text-[11px] text-on-ink"
          >
            {node === '_' ? 'no node' : `node: ${node}`} · all namespaces
            <X size={13} aria-hidden="true" />
          </button>
        </div>
      )}
      <div className="mt-4">
        <ListBody key={`${g}/${resource}/${node}`} cluster={cluster} group={g} version={version} resource={resource} namespaced={kind?.namespaced} node={node} />
      </div>
    </div>
  )
}

/** "homelab · 17 · 6 need a look · live 3s ago" under a list's title. */
export function ListSummary({ cluster, list, updatedAt, failed }: { cluster: string; list?: List; updatedAt: number; failed: boolean }) {
  const live = useLive()
  // An unreachable cluster's list comes from the server's cache: as old as
  // the cluster's lastSeen, however recent the fetch.
  const c = useClusters().data?.find((x) => x.name === cluster)
  const asOf = c && !c.reachable && c.lastSeen ? c.lastSeen : undefined
  if (!list) return <p className="t-sub mt-1">{cluster}</p>
  // A capped list still holds every bad and warn item: these counts are whole.
  const bad = list.items.filter((i) => i.status.state === 'bad').length
  const warn = list.items.filter((i) => i.status.state === 'warn').length
  return (
    <p className="t-sub mt-1">
      {cluster} · {list.total}
      {bad > 0 && <span className="text-bad"> · {bad} failing</span>}
      {warn > 0 && <span className="text-warn"> · {warn} pending</span>}
      {' · '}
      {liveLabel(live, { dataUpdatedAt: updatedAt, isError: failed, live: list.live, asOf })}
    </p>
  )
}

const SORTS: { value: SortBy; label: string }[] = [
  { value: 'issues', label: 'issues first' },
  { value: 'name', label: 'by name' },
  { value: 'newest', label: 'newest first' },
]

/** From this width the list is a table with a column per cell (the desktop middle pane). */
const TABLE_FROM = 560

/**
 * The objects of one kind: a filter, the order, and the rows — issues
 * first, grouped under "needs attention" on a phone; a table where there is
 * room. The namespace picked for the cluster applies to namespaced kinds.
 */
export function ListBody({
  cluster,
  group,
  version,
  resource,
  namespaced,
  node = '',
}: {
  cluster: string
  group: string
  version: string
  resource: string
  namespaced?: boolean
  /** Pods only: the node whose pods to list, `_` = none; it shows every namespace. */
  node?: string
}) {
  const [ns, setNs] = useNamespace(cluster)
  const scopedNs = namespaced === false || node ? '' : ns
  const base = useList(cluster, group, version, resource, scopedNs, '', true, node)
  const [filter, setFilter] = useState('')
  // A list too long to send whole is filtered on the server too, so the
  // filter finds what the cap left out; a short one only here.
  const serverQ = useDebounced(filter.trim(), 300)
  const serverFilter = !!base.data?.truncated && serverQ !== ''
  const filtered = useList(cluster, group, version, resource, scopedNs, serverQ, serverFilter, node)
  const q = serverFilter && filtered.data ? filtered : base
  // An empty answer to the server's filter means nothing matched, not an empty kind.
  const filteredOnServer = q === filtered
  const [sort, setSort] = useState<SortBy>('issues')
  const box = useRef<HTMLDivElement>(null)
  const width = useWidth(box)
  const input = useRef<HTMLInputElement>(null)
  const live = useLive()
  const qc = useQueryClient()

  // A kind the server had not loaded yet has no count among the kinds; once
  // its list has come, the count exists, so the chips and the rail ask again.
  const loaded = !!q.data && !q.data.forbidden
  useEffect(() => {
    if (!loaded) return
    const kinds = qc.getQueryData<Kind[]>(keys.kinds(cluster, getNamespace(cluster)))
    if (kinds?.some((k) => k.group === group && k.resource === resource && k.count === null)) qc.invalidateQueries({ queryKey: ['kinds', cluster] })
  }, [loaded, qc, cluster, group, resource])

  // "/" jumps to the filter, as on the desktop render.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (e.key !== '/' || e.metaKey || e.ctrlKey || t.closest('input,textarea,select')) return
      e.preventDefault()
      input.current?.focus()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])

  const items = useMemo(() => sortItems((q.data?.items ?? []).filter((i) => matchesFilter(i, filter)), sort), [q.data, filter, sort])
  const kindName = q.data ? kindPlural(q.data.kind) : resource

  let body
  if (q.isPending && live === 'offline') {
    body = (
      <Empty icon={<WifiOff size={22} />} title="Offline">
        This list shows up once the server can be reached.
      </Empty>
    )
  } else if (q.isPending) {
    body = <RowsSkeleton />
  } else if (q.isError && !q.data) {
    const status = q.error instanceof ApiError ? q.error.status : 0
    body = (
      <Empty icon={status === 403 ? <Lock size={22} /> : <WifiOff size={22} />} title={status === 404 ? `No kind "${resource}" here` : status === 403 ? `No access to ${kindName}` : `Cannot load ${kindName}`}>
        {q.error.message}
      </Empty>
    )
  } else if (q.data?.forbidden) {
    body = (
      <Empty icon={<Lock size={22} />} title={`No access to ${kindName}`}>
        The cluster does not let MazeKC list {kindName.toLowerCase()}. Grant <span className="t-mono">list</span> and <span className="t-mono">watch</span> on them to its account to see them here.
      </Empty>
    )
  } else if (q.data && q.data.items.length === 0 && !filteredOnServer) {
    body = (
      <Empty icon={<Inbox size={22} />} title={`No ${kindName.toLowerCase()}${scopedNs ? ` in ${scopedNs}` : ''}`}>
        {scopedNs ? (
          <button type="button" onClick={() => setNs('')} className="t-mono text-[11.5px] text-text underline underline-offset-2">
            show all namespaces
          </button>
        ) : node ? (
          node === '_' ? 'Every pod has a node.' : `Node ${node} runs no pods.`
        ) : (
          'Nothing of this kind in the cluster.'
        )}
      </Empty>
    )
  } else if (items.length === 0) {
    body = <Empty icon={<SearchIcon size={22} />} title={`Nothing matches "${filter.trim()}"`} />
  } else if (q.data) {
    body =
      width >= TABLE_FROM ? (
        <Table cluster={cluster} group={group} version={version} resource={resource} list={q.data} items={items} showNs={!scopedNs && q.data.namespaced} />
      ) : (
        <Rows cluster={cluster} group={group} version={version} resource={resource} list={q.data} items={items} grouped={sort === 'issues'} />
      )
  }

  return (
    <div ref={box}>
      <div className="flex h-11 items-center rounded-control border border-edge bg-card">
        <SearchIcon size={16} className="ml-3 shrink-0 text-muted" aria-hidden="true" />
        <input
          ref={input}
          type="search"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          placeholder="name, namespace or hint"
          aria-label={`Filter ${kindName.toLowerCase()}`}
          className="t-mono h-full min-w-0 flex-1 bg-transparent px-2.5 text-[13px] outline-none placeholder:text-dim"
        />
        <label className="relative flex h-full shrink-0 items-center gap-1 border-l border-rule pr-3 pl-3 text-muted">
          <span className="t-mono text-[12px]">{SORTS.find((s) => s.value === sort)?.label}</span>
          <ChevronDown size={14} aria-hidden="true" />
          <select aria-label="Order" value={sort} onChange={(e) => setSort(e.target.value as SortBy)} className="absolute inset-0 cursor-pointer opacity-0">
            {SORTS.map((s) => (
              <option key={s.value} value={s.value}>
                {s.label}
              </option>
            ))}
          </select>
        </label>
      </div>
      {q.data?.truncated && <p className="t-mono mt-2 px-1 text-[10.5px] text-muted">{truncatedNote(q.data, serverFilter)}</p>}
      {q.data && !q.data.live && !q.data.forbidden && (
        <p className="t-mono mt-2 px-1 text-[10.5px] text-warn">not live · the server is still loading this kind, or lost its watch</p>
      )}
      <Card className="mt-3">{body}</Card>
    </div>
  )
}

/** value, once it has stopped changing for ms. */
function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

interface RowsProps {
  cluster: string
  group: string
  version: string
  resource: string
  list: List
  items: Item[]
}

const objPath = (p: Omit<RowsProps, 'list' | 'items'>, i: Item) => refPath(p.cluster, { group: p.group, version: p.version, resource: p.resource, namespace: i.namespace, name: i.name })

function Rows(p: RowsProps & { grouped: boolean }) {
  const back = kindPlural(p.list.kind)
  const row = (i: Item) => {
    const f = rowFacts(i, p.list.columns)
    return (
      <li key={`${i.namespace}/${i.name}`}>
        <ResourceRow
          to={objPath(p, i)}
          back={back}
          name={i.name}
          status={i.status}
          sub={
            <>
              {f.sub.join(' · ')}
              {f.hint && (
                <span className={i.status.state === 'bad' ? TEXT.bad : ''}>
                  {f.sub.length > 0 && ' · '}
                  {f.hint}
                </span>
              )}
            </>
          }
          aside={f.aside.join(' · ')}
        />
      </li>
    )
  }
  const needs = p.items.filter((i) => i.status.state === 'bad' || i.status.state === 'warn')
  if (!p.grouped || needs.length === 0) return <ul className="divide-y divide-rule">{p.items.map(row)}</ul>
  const rest = p.items.slice(needs.length)
  return (
    <>
      <GroupHead label="needs attention" n={needs.length} />
      <ul className="divide-y divide-rule">{needs.map(row)}</ul>
      {rest.length > 0 && (
        <>
          <div className="border-t border-rule" />
          <GroupHead label="everything else" n={rest.length} />
          <ul className="divide-y divide-rule">{rest.map(row)}</ul>
        </>
      )}
    </>
  )
}

/** Column widths: the name widest, the namespace next, the cells even, the state fixed. */
const template = (cols: Column[], showNs: boolean) =>
  ['minmax(0,2.2fr)', showNs ? 'minmax(0,1.3fr)' : '', ...cols.map((c) => (c.id === 'age' ? 'minmax(0,0.6fr)' : 'minmax(0,1fr)')), '118px'].filter(Boolean).join(' ')

function Table(p: RowsProps & { showNs: boolean }) {
  const selectedPath = useSelectedPath()
  const back = kindPlural(p.list.kind)
  const cols = p.list.columns
  const gridTemplateColumns = template(cols, p.showNs)
  return (
    <div role="table" aria-label={back}>
      <div role="row" className="grid items-center gap-3 border-b border-rule bg-band px-4 py-2" style={{ gridTemplateColumns }}>
        <span role="columnheader" className="t-label">
          Name
        </span>
        {p.showNs && (
          <span role="columnheader" className="t-label">
            Namespace
          </span>
        )}
        {cols.map((c) => (
          <span key={c.id} role="columnheader" className="t-label truncate">
            {c.label}
          </span>
        ))}
        <span role="columnheader" className="t-label text-right">
          State
        </span>
      </div>
      {p.items.map((i) => {
        const to = objPath(p, i)
        const selected = selectedPath === to
        const stripe = STRIPE[i.status.state]
        const tint = `${i.status.state === 'bad' ? 'bg-bad-soft/55' : ''} ${selected ? 'shadow-[inset_0_0_0_1.5px_var(--color-text)]' : ''}`
        return (
          <Link
            key={`${i.namespace}/${i.name}`}
            role="row"
            to={to}
            state={backState(back)}
            aria-current={selected ? 'true' : undefined}
            className={`press relative grid items-center gap-3 border-b border-rule px-4 py-2.5 last:border-b-0 ${tint}`}
            style={{ gridTemplateColumns }}
          >
            {stripe && <span className={`absolute inset-y-0 left-0 w-[3px] ${stripe}`} aria-hidden="true" />}
            <span role="cell" className="min-w-0">
              <span className={`t-name block truncate text-[14.5px] ${i.status.state === 'bad' ? 'text-bad' : ''}`}>{i.name}</span>
              {i.hint && i.status.state !== 'ok' && <span className={`t-mono block truncate text-[10px] ${TEXT[i.status.state]}`}>{i.hint}</span>}
            </span>
            {p.showNs && (
              <span role="cell" className="t-mono truncate text-[11.5px] text-muted">
                {i.namespace ?? DASH}
              </span>
            )}
            {cols.map((c, n) => (
              <span key={c.id} role="cell" className={`t-mono truncate text-[11.5px] ${n === 0 ? 'font-medium text-text' : 'text-muted'}`} title={i.cells[c.id]}>
                {i.cells[c.id] ?? DASH}
              </span>
            ))}
            <span role="cell" className="flex justify-end">
              <Badge status={i.status} />
            </span>
          </Link>
        )
      })}
    </div>
  )
}

function RowsSkeleton() {
  return (
    <ul aria-hidden="true" className="divide-y divide-rule">
      {[0, 1, 2, 3, 4].map((i) => (
        <li key={i} className="flex items-center gap-3 px-4 py-3.5">
          <div className="flex-1">
            <div className="skel h-4 w-44" />
            <div className="skel mt-2 h-3 w-28" />
          </div>
          <div className="skel h-5 w-16" />
        </li>
      ))}
    </ul>
  )
}

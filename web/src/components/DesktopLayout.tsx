// SPDX-License-Identifier: AGPL-3.0-or-later
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link, matchPath, useLocation, type Location } from 'react-router-dom'
import { Activity, Box, MousePointerClick, Search, SlidersHorizontal, TriangleAlert } from 'lucide-react'
import type { CategoryId, ClusterSummary, Kind } from '../lib/api'
import { groupOf } from '../lib/api'
import { CATEGORY_ORDER, CATEGORY_TITLE } from '../lib/categories'
import { count } from '../lib/format'
import { kindParam, kindShort, sortKinds } from '../lib/kinds'
import { useNamespace } from '../lib/namespace'
import { categoryPath, clusterPath, DETAIL_ROUTE, LIST_ROUTES, listPath } from '../lib/paths'
import { useClusters, useKinds } from '../lib/queries'
import { SelectedPath } from '../lib/selected'
import { sortClusters } from '../lib/sort'
import { DOT } from '../lib/tone'
import { ScreenRoutes } from '../routes'
import { ResourceDetail } from '../screens/ResourceDetail'
import { Brand } from './TopBar'

/** Kinds the rail lists besides the triage set; the rest are a tap away in their category. */
const FEATURED = new Set([
  '/pods',
  'apps/deployments',
  'apps/statefulsets',
  'apps/daemonsets',
  'batch/jobs',
  'batch/cronjobs',
  '/services',
  'networking.k8s.io/ingresses',
  '/configmaps',
  '/secrets',
  '/persistentvolumeclaims',
  '/persistentvolumes',
  'storage.k8s.io/storageclasses',
  '/nodes',
  '/namespaces',
])
/** Custom kinds listed in the rail before "more". */
const CUSTOM_SHOWN = 5

const fallbackLocation = (pathname: string): Location => ({ pathname, search: '', hash: '', state: null, key: 'fallback' })

/**
 * ≥1024 px: the rail (brand, clusters, the current cluster's categories and
 * kinds, the other tabs), the current screen in the middle, and the object
 * on the right. On an object's route the middle keeps the list it was
 * opened from; opened directly, the list of its kind.
 */
export function DesktopLayout({ attention }: { attention: number }) {
  const location = useLocation()
  const detail = matchPath(DETAIL_ROUTE, location.pathname)
  const [mid, setMid] = useState<Location | null>(detail ? null : location)
  // Adjusting state while rendering, React's way: the last non-object location.
  if (!detail && mid !== location) setMid(location)
  const middle = detail ? (mid ?? fallbackLocation(listPath(detail.params.cluster!, detail.params.group!, detail.params.version!, detail.params.resource!))) : location
  const listLike = LIST_ROUTES.some((p) => matchPath(p, middle.pathname))
  // The Images screen lays out its own table and detail across the whole middle.
  const wide = middle.pathname === '/images' || middle.pathname === '/images/detail'
  const clusterMatch = matchPath('/c/:cluster/*', location.pathname) ?? matchPath('/c/:cluster', location.pathname)
  const [lastCluster, setLastCluster] = useState(clusterMatch?.params.cluster ?? '')
  const current = clusterMatch?.params.cluster ?? lastCluster
  if (clusterMatch?.params.cluster && clusterMatch.params.cluster !== lastCluster) setLastCluster(clusterMatch.params.cluster)

  // The middle pane starts at the top on a new screen, not on a new object.
  const midPane = useRef<HTMLElement>(null)
  useEffect(() => {
    midPane.current?.scrollTo(0, 0)
  }, [middle.pathname])
  const rightPane = useRef<HTMLElement>(null)
  useEffect(() => {
    rightPane.current?.scrollTo(0, 0)
  }, [location.pathname])

  return (
    <SelectedPath.Provider value={detail ? location.pathname : ''}>
      <div className={`grid min-h-0 flex-1 gap-3 p-3 ${detail || listLike ? 'grid-cols-[244px_minmax(0,1fr)_400px]' : 'grid-cols-[244px_minmax(0,1fr)]'}`}>
        <Rail current={current} location={location} attention={attention} />
        <main ref={midPane} className="min-h-0 overflow-y-auto rounded-card" data-pane="middle">
          <div className={detail || listLike || wide ? '' : 'mx-auto max-w-[760px]'}>
            <ScreenRoutes location={middle} />
          </div>
        </main>
        {detail ? (
          <aside ref={rightPane} className="min-h-0 overflow-y-auto rounded-card" data-pane="detail" aria-label="Object">
            <ResourceDetail
              key={location.pathname}
              close={middle.pathname + middle.search}
              cluster={detail.params.cluster!}
              group={groupOf(detail.params.group!)}
              version={detail.params.version!}
              resource={detail.params.resource!}
              ns={detail.params.ns!}
              name={detail.params.name!}
            />
          </aside>
        ) : (
          listLike && (
            <aside className="card grid min-h-0 place-items-center p-6 text-center" aria-label="Object">
              <div className="text-dim">
                <MousePointerClick size={22} className="mx-auto" aria-hidden="true" />
                <p className="t-mono mt-3 text-[11.5px]">Pick an object to see it here.</p>
              </div>
            </aside>
          )
        )}
      </div>
    </SelectedPath.Provider>
  )
}

function Rail({ current, location, attention }: { current: string; location: Location; attention: number }) {
  const clusters = useClusters()
  const list = sortClusters(clusters.data ?? [])
  const cluster = current || list[0]?.name || ''
  return (
    <nav aria-label="Main" className="flex min-h-0 flex-col gap-3">
      <Link to="/" className="card block shrink-0 px-3.5 py-3">
        <Brand />
      </Link>
      <div className="card max-h-[30%] shrink-0 overflow-y-auto p-2">
        <div className="t-label px-2 pt-1.5 pb-2">Clusters</div>
        {list.map((c) => (
          <ClusterLink key={c.name} c={c} on={c.name === current} />
        ))}
        {clusters.isPending && <div className="skel mx-2 my-2 h-5" />}
      </div>
      {cluster ? <ClusterNav cluster={cluster} location={location} /> : <div className="flex-1" />}
      <div className="card shrink-0 p-2">
        <RailLink to="/attention" on={location.pathname === '/attention'} icon={<TriangleAlert size={16} />} label="Attention" n={attention} />
        <RailLink to="/images" on={location.pathname.startsWith('/images')} icon={<Box size={16} />} label="Images" />
        <RailLink to="/search" on={location.pathname === '/search'} icon={<Search size={16} />} label="Search" />
        <RailLink to="/events" on={location.pathname === '/events'} icon={<Activity size={16} />} label="Events" />
        <RailLink to="/settings" on={location.pathname === '/settings'} icon={<SlidersHorizontal size={16} />} label="Settings" />
      </div>
    </nav>
  )
}

function ClusterLink({ c, on }: { c: ClusterSummary; on: boolean }) {
  const v = c.status
  return (
    <Link
      to={clusterPath(c.name)}
      aria-current={on ? 'true' : undefined}
      className={`press flex items-center gap-2.5 rounded-segment px-2 py-1.5 ${on ? 'bg-raised' : ''}`}
    >
      <span className={`size-2 shrink-0 rounded-full ${DOT[v.state]}`} role="img" aria-label={v.label} />
      <span className="t-name min-w-0 flex-1 truncate text-[14.5px]">{c.name}</span>
      <span className="t-mono text-[11px] text-dim">{c.reachable ? c.pods.total : '—'}</span>
    </Link>
  )
}

/** Which kind the screen shows, if any: `?kind=` on a category, or a list or object route. */
function shownKind(location: Location, kinds: Kind[]): string | null {
  const cat = matchPath('/c/:cluster/k/:category', location.pathname)
  if (cat) {
    const p = new URLSearchParams(location.search).get('kind')
    if (p) return p
    const first = sortKinds(kinds.filter((k) => k.category === cat.params.category))[0]
    return first ? kindParam(first) : null
  }
  const res = matchPath('/c/:cluster/r/:group/:version/:resource/*', location.pathname) ?? matchPath('/c/:cluster/r/:group/:version/:resource', location.pathname)
  if (res) return kindParam({ group: groupOf(res.params.group!), resource: res.params.resource! })
  return null
}

function ClusterNav({ cluster, location }: { cluster: string; location: Location }) {
  const kinds = useKinds(cluster)
  const [ns] = useNamespace(cluster)
  const all = kinds.data ?? []
  const inCluster = location.pathname.startsWith(`${clusterPath(cluster)}/`) || location.pathname === clusterPath(cluster)
  const shown = inCluster ? shownKind(location, all) : null
  return (
    <div className="card min-h-0 flex-1 overflow-y-auto p-2">
      <div className="t-label truncate px-2 pt-1.5 pb-1">
        {cluster} · {ns || 'all namespaces'}
      </div>
      <RailItem to={clusterPath(cluster)} on={location.pathname === clusterPath(cluster)} label="Overview" />
      {kinds.isError && <p className="t-mono px-2 py-2 text-[11px] text-muted">{kinds.error.message}</p>}
      {kinds.isPending && <div className="skel mx-2 my-2 h-24" />}
      {CATEGORY_ORDER.map((cat) => (
        <Category key={cat} cluster={cluster} cat={cat} kinds={all} shown={shown} location={location} />
      ))}
    </div>
  )
}

function Category({ cluster, cat, kinds, shown, location }: { cluster: string; cat: CategoryId; kinds: Kind[]; shown: string | null; location: Location }) {
  const mine = sortKinds(kinds.filter((k) => k.category === cat))
  if (mine.length === 0) return null
  const listed = cat === 'custom' ? mine.slice(0, CUSTOM_SHOWN) : mine.filter((k) => FEATURED.has(`${k.group}/${k.resource}`))
  const more = mine.length - listed.length
  const catPath = categoryPath(cluster, cat)
  const onCat = location.pathname === catPath
  return (
    <div className="mt-2">
      <Link to={catPath} className="block px-2 pt-1 pb-0.5 text-[14px] font-bold [font-stretch:90%]">
        {CATEGORY_TITLE[cat]}
      </Link>
      {listed.map((k) => {
        const p = kindParam(k)
        return (
          <RailItem
            key={p}
            to={`${catPath}?kind=${encodeURIComponent(p)}`}
            on={shown === p}
            label={kindShort(k.kind)}
            issues={k.issues ?? 0}
            n={k.count}
          />
        )
      })}
      {more > 0 && <RailItem to={catPath} on={onCat && !listed.some((k) => kindParam(k) === shown)} label={`${more} more`} muted />}
    </div>
  )
}

function RailItem({ to, on, label, n, issues = 0, muted = false }: { to: string; on: boolean; label: string; n?: number | null; issues?: number; muted?: boolean }) {
  return (
    <Link
      to={to}
      aria-current={on ? 'page' : undefined}
      className={`t-mono flex items-center justify-between gap-2 rounded-segment px-2 py-[5px] text-[12px] ${
        on ? 'bg-ink text-on-ink' : `press ${muted ? 'text-dim' : 'text-muted'}`
      }`}
    >
      <span className="truncate">{label}</span>
      {(n !== undefined || issues > 0) && (
        <span className={`shrink-0 text-[11px] ${on ? 'opacity-75' : 'text-dim'}`}>
          {issues > 0 && <b className={`font-semibold ${on ? '' : 'text-bad'}`}>{issues}</b>}
          {issues > 0 && n !== null && n !== undefined && ' · '}
          {n !== null && n !== undefined ? count(n) : ''}
        </span>
      )}
    </Link>
  )
}

function RailLink({ to, on, icon, label, n = 0 }: { to: string; on: boolean; icon: ReactNode; label: string; n?: number }) {
  return (
    <Link
      to={to}
      aria-current={on ? 'page' : undefined}
      className={`press relative flex items-center gap-2.5 rounded-segment px-2 py-2 text-[13.5px] ${on ? 'font-semibold text-text' : 'text-muted'}`}
    >
      {/* The brand's one spend, as on the tab bar: the current place. */}
      {on && <span className="absolute inset-y-1.5 left-0 w-[3px] rounded-r-sm bg-brand" aria-hidden="true" />}
      <span aria-hidden="true">{icon}</span>
      <span className="flex-1">{label}</span>
      {n > 0 && (
        <b className="t-mono grid h-[18px] min-w-[18px] place-items-center rounded-full bg-bad px-1 text-[10px] font-semibold text-on-status">{n > 99 ? '99+' : n}</b>
      )}
    </Link>
  )
}

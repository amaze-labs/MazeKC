// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react'
import { Link, useParams } from 'react-router-dom'
import { Box, Check, ChevronRight, CodeXml, Database, FileText, Network, Server, TriangleAlert, WifiOff } from 'lucide-react'
import type { Category, CategoryId, ClusterNode, ClusterSummary, Event, Kind, Overview, Quantity } from '../lib/api'
import { ApiError } from '../lib/api'
import { reasonTone } from '../lib/events'
import { age, ago, byteUnit, bytes, cores, count, DASH, percent, shortVersion } from '../lib/format'
import { categoryPath, listPath, refPath } from '../lib/paths'
import { useKinds, useOverview } from '../lib/queries'
import { clusterVerdict } from '../lib/sort'
import { liveLabel, useLive } from '../lib/stream'
import { Badge } from '../components/Badge'
import { DOT, TEXT } from '../lib/tone'
import { Card, SectionHead } from '../components/Card'
import { Chip } from '../components/Chip'
import { Empty } from '../components/Empty'
import { Meter } from '../components/Meter'
import { NamespacePicker } from '../components/NamespacePicker'
import { TopBar } from '../components/TopBar'

export function Cluster() {
  const { cluster = '' } = useParams()
  const q = useOverview(cluster)
  const kinds = useKinds(cluster)
  const live = useLive()

  return (
    <div className="px-4 pb-6">
      <TopBar back={{ to: '/', label: 'Clusters' }} right={<NamespacePicker cluster={cluster} />} />
      {q.isPending && live === 'offline' && (
        <Card className="mt-3">
          <Empty icon={<WifiOff size={22} />} title="Offline">
            This cluster shows up here once the server can be reached.
          </Empty>
        </Card>
      )}
      {q.isPending && live !== 'offline' && <HeroSkeleton />}
      {q.isError && !q.data && (
        <Card className="mt-3">
          <Empty icon={<WifiOff size={22} />} title={q.error instanceof ApiError && q.error.status === 404 ? 'No such cluster' : 'Cannot load this cluster'}>
            {q.error.message}
          </Empty>
        </Card>
      )}
      {q.data && <Body o={q.data} kinds={kinds.data} liveText={liveLabel(live, q.dataUpdatedAt)} />}
    </div>
  )
}

function Body({ o, kinds, liveText }: { o: Overview; kinds?: Kind[]; liveText: string }) {
  const c = o.cluster
  return (
    <>
      <Hero c={c} liveText={liveText} />
      {c.reachable ? (
        <>
          <Capacity c={c} />
          <Nodes c={c} nodes={o.nodes} />
          <Resources c={c} categories={o.categories} kinds={kinds} />
          <Warnings c={c} warnings={o.warnings} />
        </>
      ) : (
        <Card className="mt-5">
          <Empty icon={<WifiOff size={22} />} title="Not reachable">
            {c.lastSeen
              ? `Last seen ${ago(c.lastSeen)}. Nothing on this screen is shown as live until it answers again.`
              : 'KubeMaze has not reached this cluster since it started.'}
          </Empty>
        </Card>
      )}
    </>
  )
}

function Hero({ c, liveText }: { c: ClusterSummary; liveText: string }) {
  const verdict = clusterVerdict(c)
  const allReady = c.nodes.ready === c.nodes.total
  return (
    <Card bad={verdict.state === 'bad'} className="mt-3">
      <div className="p-3.5">
        <div className="flex flex-wrap items-center gap-1.5">
          {c.version && <Chip>{[c.distribution, shortVersion(c.version)].filter(Boolean).join(' ')}</Chip>}
          {c.context && <Chip>context {c.context}</Chip>}
          <span className="t-mono ml-auto text-[10.5px] text-dim">{c.reachable ? liveText : `last seen ${c.lastSeen ? ago(c.lastSeen) : 'never'}`}</span>
        </div>
        <h1 className="t-hero mt-2.5 break-words">{c.name}</h1>
        <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
          <Badge status={verdict} />
          {c.reachable && c.nodes.total > 0 && (
            <Badge
              status={{ state: allReady ? 'ok' : 'bad', label: `${c.nodes.ready}/${c.nodes.total} nodes ready` }}
              soft
              icon={allReady ? <Check size={11} strokeWidth={3} aria-hidden="true" /> : undefined}
            />
          )}
          {c.latencyMs !== undefined && <Chip className="uppercase">API {c.latencyMs} ms</Chip>}
        </div>
      </div>
      {!c.reachable ? (
        <div className="t-mono flex items-center gap-2 border-t border-rule bg-band px-3.5 py-2.5 text-[11.5px] text-muted">
          <WifiOff size={14} className="shrink-0" aria-hidden="true" />
          <span className="min-w-0 break-words">{c.error || 'not reachable'}</span>
        </div>
      ) : (
        c.topIssue && (
          <Link to={refPath(c.name, c.topIssue.ref)} className={c.topIssue.status.state === 'bad' ? 'why' : 'why why-warn'}>
            <TriangleAlert size={14} className="shrink-0" aria-hidden="true" />
            <span className="truncate">
              {c.topIssue.ref.name} · {c.topIssue.status.label}
            </span>
            {c.issues > 1 && <span className="shrink-0">· +{c.issues - 1} more</span>}
          </Link>
        )
      )}
    </Card>
  )
}

function Capacity({ c }: { c: ClusterSummary }) {
  const u = c.usage
  const metrics = !!u && u.cpu.used !== null
  return (
    <>
      <SectionHead title="Capacity" aside={metrics ? 'from metrics-server' : 'requests only'} />
      <Card>
        {!u ? (
          <Empty title="No nodes known yet" />
        ) : (
          <div className="divide-y divide-rule px-3.5">
            <CapRow
              label="CPU"
              q={u.cpu}
              used={cores(u.cpu.used)}
              of={`${cores(u.cpu.allocatable)} cores`}
              req={`${cores(u.cpu.requested)} requested`}
            />
            <CapRow
              label="Memory"
              q={u.memory}
              used={u.memory.used === null ? DASH : bytes(u.memory.used, byteUnit(u.memory.allocatable)).split(' ')[0]}
              of={bytes(u.memory.allocatable)}
              req={`${bytes(u.memory.requested)} requested`}
            />
            <CapRow label="Pods" q={{ used: u.pods.used, allocatable: u.pods.allocatable, requested: -1 }} used={String(u.pods.used)} of={String(u.pods.allocatable)} />
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 pt-1 pb-3">
              <span className="t-mono flex items-center gap-1.5 text-[10.5px] text-muted">
                <i className="size-2 rounded-[2px] bg-fill" aria-hidden="true" /> used now
              </span>
              <span className="t-mono flex items-center gap-1.5 text-[10.5px] text-muted">
                <i className="h-2.5 w-[2px] rounded-full bg-text" aria-hidden="true" /> requested
              </span>
              {!metrics && <span className="t-mono text-[10.5px] text-dim">metrics-server not installed</span>}
            </div>
          </div>
        )}
      </Card>
    </>
  )
}

function CapRow({ label, q, used, of, req }: { label: string; q: Quantity; used: string; of: string; req?: string }) {
  return (
    <div className="py-3">
      <div className="mb-2 flex items-baseline justify-between gap-3">
        <span className="text-[15px] font-semibold">{label}</span>
        <span className="t-mono text-right text-[11.5px] text-muted">
          <b className="font-semibold text-text">{used}</b> / {of} · {percent(q.used, q.allocatable)}
          {q.used === null && req && <span className="block text-[10.5px] text-dim">{req}</span>}
        </span>
      </div>
      <Meter value={q.used} max={q.allocatable} requested={q.requested >= 0 ? q.requested : undefined} label={label} />
    </div>
  )
}

function Nodes({ c, nodes }: { c: ClusterSummary; nodes: ClusterNode[] }) {
  const notReady = c.nodes.total - c.nodes.ready
  return (
    <>
      <SectionHead
        title="Nodes"
        aside={`${nodes.length} · ${notReady === 0 ? 'all ready' : `${notReady} not ready`}`}
        action={
          <Link to={listPath(c.name, '', 'v1', 'nodes')} className="t-mono flex items-center gap-0.5 text-[11px] text-muted">
            see all <ChevronRight size={12} aria-hidden="true" />
          </Link>
        }
      />
      <Card>
        {nodes.length === 0 ? (
          <Empty title="No nodes" />
        ) : (
          <ul className="divide-y divide-rule">
            {nodes.map((n) => (
              <li key={n.name}>
                <NodeRow cluster={c.name} n={n} />
              </li>
            ))}
          </ul>
        )}
      </Card>
    </>
  )
}

function NodeRow({ cluster, n }: { cluster: string; n: ClusterNode }) {
  const facts = [n.roles.length ? n.roles.join(',') : '', `${cores(n.cpu.allocatable)} cpu`, bytes(n.memory.allocatable), `${n.pods} pods`, n.info].filter(Boolean)
  return (
    <Link to={refPath(cluster, { group: '', version: 'v1', resource: 'nodes', name: n.name })} className="press flex items-center gap-3 px-3.5 py-3">
      <span className={`size-2 shrink-0 rounded-full ${DOT[n.status.state]}`} role="img" aria-label={n.status.label} />
      <div className="min-w-0 flex-1">
        <div className="t-name truncate text-[15px]">{n.name}</div>
        <div className="t-mono truncate text-[10.5px] text-muted">
          {facts.join(' · ')}
          {n.status.state !== 'ok' && <span className={TEXT[n.status.state]}> · {n.status.label}</span>}
        </div>
      </div>
      <div className="flex w-[70px] shrink-0 flex-col gap-1.5">
        <NodeMini label="cpu" q={n.cpu} />
        <NodeMini label="mem" q={n.memory} />
      </div>
    </Link>
  )
}

function NodeMini({ label, q }: { label: string; q: Quantity }) {
  return (
    <div className="flex items-center gap-1.5">
      <span className="t-mono w-6 text-[8.5px] text-dim">{label}</span>
      <div className="flex-1">
        <Meter value={q.used} max={q.allocatable} size="sm" label={`${label} ${percent(q.used, q.allocatable)}`} />
      </div>
    </div>
  )
}

const CATEGORY: Record<CategoryId, { title: string; icon: ReactNode; note: string }> = {
  workloads: { title: 'Workloads', icon: <Box size={16} />, note: 'pods · deployments · jobs' },
  network: { title: 'Network', icon: <Network size={16} />, note: 'services · ingress' },
  config: { title: 'Config', icon: <FileText size={16} />, note: 'configmaps · secrets' },
  storage: { title: 'Storage', icon: <Database size={16} />, note: 'pvc · pv · classes' },
  cluster: { title: 'Cluster', icon: <Server size={16} />, note: 'nodes · ns · rbac' },
  custom: { title: 'Custom', icon: <CodeXml size={16} />, note: 'custom resources' },
}

function Resources({ c, categories, kinds }: { c: ClusterSummary; categories: Category[]; kinds?: Kind[] }) {
  const known = categories.filter((k) => k.count !== null)
  const total = known.reduce((n, k) => n + (k.count ?? 0), 0)
  const partial = known.length < categories.length
  const crds = kinds?.filter((k) => k.category === 'custom').length
  return (
    <>
      <SectionHead title="Resources" aside={`${partial ? '≥ ' : ''}${total} objects`} />
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3">
        {categories.map((k) => {
          const meta = CATEGORY[k.id] ?? { title: k.id, icon: <Box size={16} />, note: '' }
          const failing = k.failing ?? 0
          const pending = k.pending ?? 0
          const note = k.id === 'custom' && crds !== undefined ? `${crds} ${crds === 1 ? 'kind' : 'kinds'}` : meta.note
          return (
            <Link key={k.id} to={categoryPath(c.name, k.id)} className={`card press block p-3 ${failing > 0 ? 'card-bad' : ''}`}>
              <div className="flex items-start justify-between">
                <span className="grid size-[30px] place-items-center rounded-[8px] border border-edge text-text" aria-hidden="true">
                  {meta.icon}
                </span>
                <span className="t-mono text-[22px] leading-none font-medium tracking-[-0.02em]">{count(k.count)}</span>
              </div>
              <div className="t-name mt-3 text-[15px]">{meta.title}</div>
              <div className="t-mono mt-0.5 truncate text-[10.5px] text-muted">
                {failing > 0 || pending > 0 ? (
                  <>
                    {failing > 0 && <span className="text-bad">{failing} failing</span>}
                    {failing > 0 && pending > 0 && ' · '}
                    {pending > 0 && `${pending} pending`}
                  </>
                ) : k.count === null ? (
                  'not loaded yet'
                ) : (
                  note
                )}
              </div>
            </Link>
          )
        })}
      </div>
    </>
  )
}

/** The newest few; the rest are one tap away on Events. */
const WARNINGS_SHOWN = 5

function Warnings({ c, warnings }: { c: ClusterSummary; warnings: Event[] }) {
  return (
    <>
      <SectionHead
        title="Warnings"
        aside="last hour"
        action={
          <Link to={`/events?cluster=${encodeURIComponent(c.name)}`} className="t-mono flex items-center gap-0.5 text-[11px] text-muted">
            all events <ChevronRight size={12} aria-hidden="true" />
          </Link>
        }
      />
      <Card>
        {warnings.length === 0 ? (
          <Empty icon={<Check size={20} />} title="No warnings in the last hour" />
        ) : (
          <ul className="divide-y divide-rule">
            {warnings.slice(0, WARNINGS_SHOWN).map((e, i) => (
              <li key={`${e.object.namespace}/${e.object.name}/${e.reason}/${i}`}>
                <Link to={refPath(c.name, e.object)} className="press block px-3.5 py-3">
                  <div className="flex items-center justify-between gap-3">
                    <Badge status={{ state: reasonTone(e.reason), label: e.reason }} soft />
                    <span className="t-mono shrink-0 text-[10.5px] text-muted">
                      ×{e.count} · {age(e.lastSeen)}
                    </span>
                  </div>
                  <div className="t-name mt-1.5 truncate text-[15px]">{e.object.name}</div>
                  <div className="t-mono truncate text-[11px] text-muted">{e.message}</div>
                </Link>
              </li>
            ))}
            {warnings.length > WARNINGS_SHOWN && (
              <li>
                <Link
                  to={`/events?cluster=${encodeURIComponent(c.name)}`}
                  className="press t-mono flex items-center justify-between px-3.5 py-2.5 text-[11px] text-muted"
                >
                  +{warnings.length - WARNINGS_SHOWN} more in the last hour
                  <ChevronRight size={12} aria-hidden="true" />
                </Link>
              </li>
            )}
          </ul>
        )}
      </Card>
    </>
  )
}

function HeroSkeleton() {
  return (
    <div aria-hidden="true">
      <div className="card mt-3 p-3.5">
        <div className="skel h-4 w-40" />
        <div className="skel mt-3 h-8 w-48" />
        <div className="skel mt-3 h-5 w-56" />
      </div>
      <div className="card mt-12 h-[220px]" />
    </div>
  )
}

// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { RotateCw, TriangleAlert, WifiOff } from 'lucide-react'
import type { ClusterSummary } from '../lib/api'
import { ago, bytes, count, DASH, percent, shortVersion } from '../lib/format'
import { clusterPath, refPath } from '../lib/paths'
import { useClusterView, useGridGroup, type ClusterView, type GridGroup } from '../lib/clusterView'
import { useClusters, usePodGrid } from '../lib/queries'
import { sortClusters } from '../lib/sort'
import { liveLabel, useLive } from '../lib/stream'
import { whyClass } from '../lib/tone'
import { Badge } from '../components/Badge'
import { Card, SectionHead } from '../components/Card'
import { Empty } from '../components/Empty'
import { Meter } from '../components/Meter'
import { PodGrid } from '../components/PodGrid'
import { Segmented } from '../components/Segmented'
import { TopBar } from '../components/TopBar'

const join = (parts: (string | false | undefined | null)[]) => parts.filter(Boolean).join(' · ')

export function Clusters() {
  const qc = useQueryClient()
  const live = useLive()
  const q = useClusters()
  const clusters = sortClusters(q.data ?? [])
  // Totals only from clusters seen now: an unreachable one's numbers are stale.
  const seen = clusters.filter((c) => c.reachable)
  const nodes = seen.reduce((n, c) => n + c.nodes.total, 0)
  const pods = seen.reduce((n, c) => n + c.pods.total, 0)
  const [view, setView] = useClusterView()
  const [group, setGroup] = useGridGroup()
  const grid = usePodGrid(view === 'grid')

  return (
    <div className="px-4">
      <TopBar
        right={
          <button type="button" className="ib" aria-label="Refresh" onClick={() => void qc.invalidateQueries()}>
            <RotateCw size={17} className={q.isFetching ? 'spin' : ''} aria-hidden="true" />
          </button>
        }
      />
      <h1 className="t-title mt-4">Clusters</h1>
      <p className="t-sub mt-1.5">
        {q.data
          ? join([
              `${clusters.length} ${clusters.length === 1 ? 'cluster' : 'clusters'}`,
              `${nodes} ${nodes === 1 ? 'node' : 'nodes'}`,
              `${pods} pods`,
              liveLabel(live, q),
            ])
          : live === 'offline'
            ? 'offline · nothing loaded yet'
            : q.isError
              ? 'cannot load clusters'
              : 'loading…'}
      </p>

      {q.isPending && live === 'offline' && (
        <Card className="mt-5">
          <Empty icon={<WifiOff size={22} />} title="Offline">
            Clusters show up here once the server can be reached.
          </Empty>
        </Card>
      )}
      {q.isPending && live !== 'offline' && <Skeleton />}
      {q.isError && !q.data && (
        <Card className="mt-5">
          <Empty icon={<WifiOff size={22} />} title="Cannot reach MazeKC">
            {q.error.message}
          </Empty>
        </Card>
      )}
      {q.data && clusters.length === 0 && (
        <Card className="mt-5">
          <Empty title="No clusters configured">Add one under `clusters:` in the config file.</Empty>
        </Card>
      )}
      {clusters.length > 0 && (
        <div className="mt-4 flex items-center justify-between gap-2">
          <div className="w-[118px]">
            <Segmented<ClusterView> label="View" options={VIEWS} value={view} onChange={setView} />
          </div>
          {view === 'grid' && (
            <div className="w-[226px]">
              <Segmented<GridGroup> label="Group pods by" options={GROUPS} value={group} onChange={setGroup} />
            </div>
          )}
        </div>
      )}
      {clusters.length > 0 && view === 'grid' && <PodGrid clusters={clusters} grids={grid.data} error={grid.error} group={group} />}
      {clusters.length > 0 && view === 'list' && (
        <>
          <PodSummary clusters={seen} all={clusters} />
          <SectionHead title="Your clusters" action={<span className="t-mono text-[11px] text-muted">issues first</span>} />
          <div className="flex flex-col gap-3 pb-6">
            {clusters.map((c) => (
              <ClusterCard key={c.name} c={c} />
            ))}
          </div>
        </>
      )}
    </div>
  )
}

const VIEWS: { value: ClusterView; label: string }[] = [
  { value: 'list', label: 'List' },
  { value: 'grid', label: 'Grid' },
]
const GROUPS: { value: GridGroup; label: string }[] = [
  { value: 'node', label: 'node' },
  { value: 'namespace', label: 'namespace' },
  { value: 'cluster', label: 'cluster' },
]

/** Pod states across every reachable cluster: a stacked bar and four tiles. */
function PodSummary({ clusters, all }: { clusters: ClusterSummary[]; all: ClusterSummary[] }) {
  const sum = (k: keyof ClusterSummary['pods']) => clusters.reduce((n, c) => n + c.pods[k], 0)
  const failing = sum('failing')
  const pending = sum('pending')
  const completed = sum('completed')
  const running = sum('running')
  const total = failing + pending + completed + running
  // Why it's failing, in the server's own words: the top issue of each cluster.
  const reasons = [...new Set(clusters.flatMap((c) => (c.topIssue && c.topIssue.status.state === 'bad' ? [c.topIssue.status.label] : [])))]
  const worst = all.find((c) => c.reachable && c.topIssue)
  const issues = clusters.reduce((n, c) => n + c.issues, 0)

  const seg = (n: number, cls: string, label: string) =>
    n > 0 && <i key={label} title={`${n} ${label}`} className={`h-full ${cls}`} style={{ flexGrow: n }} />

  return (
    <Card bad={failing > 0} className="mt-3">
      <div className="p-3">
        <div className="flex h-1.5 gap-[2px] overflow-hidden rounded-full bg-track" aria-label={`${total} pods`}>
          {seg(failing, 'bg-bad', 'failing')}
          {seg(pending, 'bg-warn-fill', 'pending')}
          {seg(completed, 'bg-done-fill', 'completed')}
          {seg(running, 'bg-ok', 'running')}
        </div>
        <div className="mt-3 grid grid-cols-2 gap-2">
          <Tile n={failing} label="Failing" note={reasons.slice(0, 2).join(' · ') || 'none'} fill="bg-bad" alarm={failing > 0} />
          <Tile n={pending} label="Pending" note="waiting to run" fill="bg-warn-fill" />
          <Tile n={completed} label="Completed" note="jobs that ended" fill="bg-done-fill" />
          <Tile n={running} label="Running" note="up now" fill="bg-ok" />
        </div>
      </div>
      {worst?.topIssue && (
        <Link to={refPath(worst.name, worst.topIssue.ref)} className={whyClass(worst.topIssue.status.state)}>
          <TriangleAlert size={14} className="shrink-0" aria-hidden="true" />
          <span className="truncate">
            {worst.topIssue.ref.name}: {worst.topIssue.status.label}
            {worst.topIssue.status.reason && worst.topIssue.status.reason !== worst.topIssue.status.label && ` (${worst.topIssue.status.reason})`}
          </span>
          {issues > 1 && <span className="shrink-0">· +{issues - 1}</span>}
        </Link>
      )}
    </Card>
  )
}

function Tile({ n, label, note, fill, alarm = false }: { n: number; label: string; note: string; fill: string; alarm?: boolean }) {
  return (
    <div className={`flex items-center gap-2.5 rounded-[10px] border p-2 ${alarm ? 'border-bad-edge bg-bad-soft' : 'border-rule'}`}>
      <b className={`t-mono grid h-8 min-w-9 place-items-center rounded-[7px] px-1.5 text-[13px] font-semibold ${n > 0 ? `${fill} text-on-status` : 'bg-track text-muted'}`}>
        {n}
      </b>
      <div className="min-w-0">
        <div className="text-[13px] leading-tight font-semibold">{label}</div>
        <div className="t-mono truncate text-[10px] leading-tight text-muted">{note}</div>
      </div>
    </div>
  )
}

function ClusterCard({ c }: { c: ClusterSummary }) {
  const verdict = c.status
  const dist = c.distribution && c.version ? `${c.distribution} ${shortVersion(c.version)}` : c.version ? shortVersion(c.version) : ''
  const counts = join([
    dist,
    `${c.nodes.total} ${c.nodes.total === 1 ? 'node' : 'nodes'}`,
    `${c.pods.total} pods`,
    `${c.namespaces} ns`,
  ])

  if (!c.reachable) {
    const known = c.nodes.total > 0 || !!c.version
    return (
      <Link to={clusterPath(c.name)} className="block">
        <Card className="press">
          <div className="p-3.5">
            <div className="flex items-start justify-between gap-3">
              <h3 className="t-name truncate text-[22px] leading-tight font-bold">{c.name}</h3>
              <Badge status={verdict} />
            </div>
            <p className="t-sub mt-1">
              {known ? (
                <>
                  {counts} <span className="text-dim">(last seen)</span>
                </>
              ) : (
                'never reached'
              )}
            </p>
          </div>
          <div className="t-mono flex items-center gap-2 border-t border-rule bg-band px-3.5 py-2.5 text-[11.5px] text-muted">
            <WifiOff size={14} className="shrink-0" aria-hidden="true" />
            <span className="min-w-0 truncate">{c.error || 'not reachable'}</span>
            <span className="shrink-0">· {c.lastSeen ? ago(c.lastSeen) : 'never seen'}</span>
          </div>
        </Card>
      </Link>
    )
  }

  const u = c.usage
  return (
    <Link to={clusterPath(c.name)} className="block">
      <Card bad={verdict.state === 'bad'} className="press">
        <div className="p-3.5">
          <div className="flex items-start justify-between gap-3">
            <h3 className="t-name truncate text-[22px] leading-tight font-bold">{c.name}</h3>
            <Badge status={verdict} />
          </div>
          <p className="t-sub mt-1">
            {counts}
            {c.latencyMs !== undefined && ` · ${c.latencyMs} ms`}
          </p>
          <div className="mt-3 grid grid-cols-3 gap-3">
            <Mini label="CPU" value={u?.cpu.used ?? null} max={u?.cpu.allocatable ?? 0} text={u ? percent(u.cpu.used, u.cpu.allocatable) : DASH} />
            <Mini
              label="Mem"
              value={u?.memory.used ?? null}
              max={u?.memory.allocatable ?? 0}
              text={u ? percent(u.memory.used, u.memory.allocatable) : DASH}
              title={u && u.memory.used !== null ? `${bytes(u.memory.used)} of ${bytes(u.memory.allocatable)}` : undefined}
            />
            <Mini label="Pods" value={u?.pods.used ?? null} max={u?.pods.allocatable ?? 0} text={count(u?.pods.used)} />
          </div>
        </div>
      </Card>
    </Link>
  )
}

function Mini({ label, value, max, text, title }: { label: string; value: number | null; max: number; text: string; title?: string }) {
  return (
    <div title={title}>
      <div className="mb-1.5 flex items-baseline justify-between">
        <span className="t-label">{label}</span>
        <span className="t-mono text-[10.5px] text-text">{text}</span>
      </div>
      <Meter value={value} max={max} size="sm" label={label} />
    </div>
  )
}

function Skeleton() {
  return (
    <div className="mt-5 flex flex-col gap-3" aria-hidden="true">
      <div className="card h-[150px] p-3">
        <div className="skel h-1.5 w-full" />
      </div>
      {[0, 1, 2].map((i) => (
        <div key={i} className="card h-[118px] p-3.5">
          <div className="skel h-5 w-32" />
          <div className="skel mt-2 h-3 w-52" />
        </div>
      ))}
    </div>
  )
}

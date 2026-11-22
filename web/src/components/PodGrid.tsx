// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from 'react-router-dom'
import { TriangleAlert, WifiOff } from 'lucide-react'
import type { CellCounts, ClusterSummary, PodGrid as Grid, State } from '../lib/api'
import type { GridGroup } from '../lib/clusterView'
import { ago, shortVersion } from '../lib/format'
import { setNamespace } from '../lib/namespace'
import { clusterPath, listPath, podsOnNodePath, refPath } from '../lib/paths'
import { CELL_ORDER, CELL_WORD, cellRuns, cellTotal, groupLabel, legendTotals, type CellState } from '../lib/podgrid'
import { clusterVerdict } from '../lib/sort'
import { DOT, TEXT } from '../lib/tone'
import { Badge } from './Badge'
import { Card } from './Card'
import { Empty } from './Empty'

const CELL: Record<CellState, string> = {
  bad: 'bg-cell-bad',
  warn: 'bg-cell-warn',
  progress: 'bg-cell-progress',
  unknown: 'bg-cell-unknown',
  ok: 'bg-cell-ok',
  done: 'bg-cell-done',
}
const STALE = 'shadow-[inset_0_0_0_1.5px_var(--color-cell-stale)]'
const SQUARE = 'block size-[10px] shrink-0 rounded-[2.5px]'

/** One square per pod, worst first; `stale` draws them as outlines (last known, not live). */
function Cells({ counts, stale = false }: { counts: CellCounts; stale?: boolean }) {
  const squares: string[] = []
  for (const r of cellRuns(counts)) for (let i = 0; i < r.n; i++) squares.push(stale ? STALE : CELL[r.state])
  return (
    <span aria-hidden="true" className="flex min-w-0 flex-1 flex-wrap gap-[2px]">
      {squares.map((cls, i) => (
        <i key={i} className={`${SQUARE} ${cls}`} />
      ))}
    </span>
  )
}

/** The legend doubles as the summary: how many squares of each state, across the clusters seen now. */
function Legend({ grids }: { grids: Grid[] }) {
  const { live, stale } = legendTotals(grids)
  const items = CELL_ORDER.filter((s) => live[s] > 0)
  return (
    <Card className="mt-3">
      <div className="t-mono flex flex-wrap gap-x-3.5 gap-y-2 px-3.5 py-3 text-[11px] text-muted">
        {items.length === 0 && stale === 0 && <span>no pods</span>}
        {items.map((s) => (
          <span key={s} className="inline-flex items-center gap-1.5">
            <i aria-hidden="true" className={`${SQUARE} ${CELL[s]}`} />
            <b className="font-semibold text-text">{live[s]}</b>
            {CELL_WORD[s]}
          </span>
        ))}
        {stale > 0 && (
          <span className="inline-flex items-center gap-1.5">
            <i aria-hidden="true" className={`${SQUARE} ${STALE}`} />
            <b className="font-semibold text-text">{stale}</b>
            last seen
          </span>
        )}
      </div>
    </Card>
  )
}

/** A row's name says it holds failing (red) or pending (amber) pods. */
function rowTone(c: CellCounts): string | undefined {
  const worst: State | undefined = cellRuns(c)[0]?.state
  return worst === 'bad' || worst === 'warn' ? `${TEXT[worst]} font-semibold` : undefined
}

function Row({ to, label, name, sub, dot, tone, counts, onClick }: {
  to: string
  label: string
  name: string
  sub?: string
  dot?: string
  tone?: string
  counts: CellCounts
  onClick?: () => void
}) {
  return (
    <Link to={to} onClick={onClick} aria-label={label} className="press flex items-start gap-2 px-3.5 py-[5px]">
      <span className={`t-mono w-[92px] shrink-0 truncate text-[11px] leading-[12px] ${tone ?? 'text-muted'}`}>
        {dot && <i aria-hidden="true" className={`mr-1.5 inline-block size-[7px] rounded-full align-[1px] ${dot}`} />}
        {name}
        {sub && <small className={`mt-[3px] block truncate text-[9.5px] leading-[12px] ${dot ? 'pl-[13px]' : ''}`}>{sub}</small>}
      </span>
      <Cells counts={counts} />
    </Link>
  )
}

const plural = (n: number, one: string) => `${n} ${n === 1 ? one : `${one}s`}`
const join = (parts: (string | false | undefined)[]) => parts.filter(Boolean).join(' · ')

function NodeRows({ g }: { g: Grid }) {
  return (
    <>
      {g.unscheduled && (
        <Row
          to={podsOnNodePath(g.cluster, '_')}
          label={groupLabel('no node', g.unscheduled)}
          name="no node"
          sub="unscheduled"
          dot="shadow-[inset_0_0_0_1.5px_var(--color-dim)]"
          tone={rowTone(g.unscheduled)}
          counts={g.unscheduled}
        />
      )}
      {g.nodes.map((n) => {
        const total = cellTotal(n.counts)
        const st = n.status.state
        const flagged = st === 'bad' || st === 'warn'
        return (
          <Row
            key={n.name}
            to={podsOnNodePath(g.cluster, n.name)}
            label={groupLabel(n.name, n.counts) + (flagged ? `, node ${n.status.label}` : '')}
            name={n.name}
            sub={flagged ? n.status.label : st === 'unknown' ? 'unknown node' : plural(total, 'pod')}
            dot={DOT[st]}
            tone={flagged ? `${TEXT[st]} font-semibold` : 'text-text'}
            counts={n.counts}
          />
        )
      })}
    </>
  )
}

function NamespaceRows({ g }: { g: Grid }) {
  return (
    <>
      {g.namespaces.map((ns) => {
        return (
          <Row
            key={ns.name}
            to={listPath(g.cluster, '', 'v1', 'pods')}
            onClick={() => setNamespace(g.cluster, ns.name)}
            label={groupLabel(ns.name, ns.counts)}
            name={ns.name}
            tone={rowTone(ns.counts)}
            counts={ns.counts}
          />
        )
      })}
    </>
  )
}

function ClusterCard({ s, g, group }: { s: ClusterSummary; g?: Grid; group: GridGroup }) {
  const verdict = clusterVerdict(s)
  const counts = g?.counts
  const total = counts ? cellTotal(counts) : s.pods.total
  const dist = s.distribution && s.version ? `${s.distribution} ${shortVersion(s.version)}` : shortVersion(s.version)
  // A cluster never reached has nothing to count: say only that.
  const known = s.reachable || s.nodes.total > 0 || !!s.version
  const meta = known
    ? join([
        dist,
        plural(total, 'pod'),
        group === 'namespace' ? plural(g?.namespaces.length ?? s.namespaces, 'namespace') : plural(s.nodes.total, 'node'),
        !s.reachable && s.lastSeen && `last seen ${ago(s.lastSeen)}`,
      ])
    : 'never reached'
  const stale = !s.reachable
  const head = (
    <Link to={clusterPath(s.name)} className="press block px-3.5 pt-3 pb-2.5">
      <div className="flex items-start justify-between gap-3">
        <h3 className="t-name truncate text-[20px] leading-tight font-bold">{s.name}</h3>
        <Badge status={verdict} />
      </div>
      <p className="t-sub mt-1">{meta}</p>
    </Link>
  )

  let body
  if (stale && (!g || cellTotal(g.counts) === 0)) {
    body = null
  } else if (!g || (!g.synced && cellTotal(g.counts) === 0)) {
    body = <p className="t-mono px-3.5 pb-3 text-[11px] text-dim">not synced yet</p>
  } else if (stale || group === 'cluster') {
    body = (
      <Link to={clusterPath(s.name)} aria-label={groupLabel(s.name, g.counts) + (stale ? ', last seen' : '')} className="press flex px-3.5 pt-0.5 pb-3.5">
        <Cells counts={g.counts} stale={stale} />
      </Link>
    )
  } else {
    body = <div className="pb-2">{group === 'node' ? <NodeRows g={g} /> : <NamespaceRows g={g} />}</div>
  }

  return (
    <Card bad={verdict.state === 'bad'}>
      {head}
      {body}
      {stale ? (
        <div className="t-mono flex items-center gap-2 border-t border-rule bg-band px-3.5 py-2.5 text-[11.5px] text-muted">
          <WifiOff size={14} className="shrink-0" aria-hidden="true" />
          <span className="min-w-0 truncate">{s.error || 'not reachable'}</span>
        </div>
      ) : (
        group === 'cluster' &&
        s.topIssue && (
          <Link to={refPath(s.name, s.topIssue.ref)} className="why">
            <TriangleAlert size={14} className="shrink-0" aria-hidden="true" />
            <span className="truncate">
              {s.topIssue.ref.name}: {s.topIssue.status.label}
            </span>
            {s.issues > 1 && <span className="shrink-0">· +{s.issues - 1}</span>}
          </Link>
        )
      )}
    </Card>
  )
}

/**
 * The Clusters screen as a grid: the legend, then one card per cluster (in
 * the list's order, worst first) with a square per pod, grouped by node,
 * namespace or not at all.
 */
export function PodGrid({ clusters, grids, error, group }: { clusters: ClusterSummary[]; grids?: Grid[]; error?: Error | null; group: GridGroup }) {
  if (!grids) {
    if (error) {
      return (
        <Card className="mt-3">
          <Empty icon={<WifiOff size={22} />} title="Cannot load the pod grid">
            {error.message}
          </Empty>
        </Card>
      )
    }
    return <div aria-hidden="true" className="card mt-3 h-[52px]" />
  }
  const byName = new Map(grids.map((g) => [g.cluster, g]))
  return (
    <>
      <Legend grids={grids} />
      <div className="mt-3 flex flex-col gap-3 pb-6">
        {clusters.map((s) => (
          <ClusterCard key={s.name} s={s} g={byName.get(s.name)} group={group} />
        ))}
      </div>
    </>
  )
}

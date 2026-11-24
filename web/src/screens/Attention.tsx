// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from 'react-router-dom'
import { Check, WifiOff } from 'lucide-react'
import type { AttentionItem } from '../lib/api'
import { foldedNote } from '../lib/attention'
import { lastKnown } from '../lib/freshness'
import { age, ago } from '../lib/format'
import { clusterPath, refPath } from '../lib/paths'
import { useAttention } from '../lib/queries'
import { liveLabel, useLive } from '../lib/stream'
import { Card, SectionHead } from '../components/Card'
import { Empty } from '../components/Empty'
import { ResourceRow } from '../components/ResourceRow'
import { TopBar } from '../components/TopBar'

/** The short why: the reason when it says more than the badge, else the message. */
const whyOf = (it: AttentionItem) => (it.status.reason && it.status.reason !== it.status.label ? it.status.reason : it.status.message)

/**
 * Everything that needs a look, across clusters: the clusters that cannot
 * be reached first, then each cluster's causes, worst first, as the server
 * ranks them; a row carries the failing pods and Jobs folded under it.
 */
export function Attention() {
  const q = useAttention()
  const live = useLive()
  const a = q.data
  const groups = new Map<string, AttentionItem[]>()
  for (const it of a?.items ?? []) groups.set(it.cluster, [...(groups.get(it.cluster) ?? []), it])
  const total = (a?.items.length ?? 0) + (a?.unreachable.length ?? 0)
  // An unreachable cluster's items are its last known state: its group says how old.
  const stale = new Map((a?.unreachable ?? []).map((u) => [u.cluster, lastKnown({ reachable: false, lastSeen: u.lastSeen || undefined, error: u.error || 'not reachable' })]))

  return (
    <div className="px-4 pb-6">
      <TopBar />
      <h1 className="t-title mt-2">Attention</h1>
      <p className="t-sub mt-1">
        {a ? `${a.items.length} ${a.items.length === 1 ? 'issue' : 'issues'}` : '…'}
        {a && a.unreachable.length > 0 && <span className="text-bad"> · {a.unreachable.length} unreachable</span>}
        {' · '}
        {liveLabel(live, q)}
      </p>

      {q.isPending && <div className="card mt-5 h-[240px]" aria-hidden="true" />}
      {q.isError && !a && (
        <Card className="mt-5">
          <Empty icon={<WifiOff size={22} />} title="Cannot load what needs attention">
            {q.error.message}
          </Empty>
        </Card>
      )}
      {a && total === 0 && (
        <Card className="mt-5">
          <Empty icon={<Check size={22} />} title="Nothing needs a look">
            Every cluster answers and nothing in the triage set is failing or pending.
          </Empty>
        </Card>
      )}

      {a && a.unreachable.length > 0 && (
        <>
          <SectionHead title="Unreachable" aside={a.unreachable.length} />
          <div className="flex flex-col gap-2.5">
            {a.unreachable.map((u) => (
              <Link key={u.cluster} to={clusterPath(u.cluster)} className="card press block overflow-hidden">
                <div className="flex items-center gap-3 px-3.5 py-3">
                  <WifiOff size={16} className="shrink-0 text-unknown" aria-hidden="true" />
                  <span className="t-name min-w-0 flex-1 truncate text-[15px]">{u.cluster}</span>
                  <span className="t-mono shrink-0 text-[10.5px] text-muted">{u.lastSeen ? `last seen ${ago(u.lastSeen)}` : 'never seen'}</span>
                </div>
                <div className="t-mono border-t border-rule bg-band px-3.5 py-2 text-[11px] break-words text-muted">{u.error || 'not reachable'}</div>
              </Link>
            ))}
          </div>
        </>
      )}

      {[...groups.entries()].map(([cluster, items]) => (
        <div key={cluster}>
          <SectionHead
            title={cluster}
            aside={stale.get(cluster) ? `${items.length} · ${stale.get(cluster)}` : items.length}
            action={
              <Link to={clusterPath(cluster)} className="t-mono text-[11px] text-muted">
                cluster ›
              </Link>
            }
          />
          <Card>
            <ul className="divide-y divide-rule">
              {items.map((it) => (
                <li key={`${it.ref.kind}/${it.ref.namespace}/${it.ref.name}`}>
                  <ResourceRow
                    to={refPath(cluster, it.ref)}
                    back="Attention"
                    name={it.ref.name}
                    status={it.status}
                    sub={[it.ref.kind, it.ref.namespace, foldedNote(it), whyOf(it)].filter(Boolean).join(' · ')}
                    aside={it.since ? age(it.since) : undefined}
                  />
                </li>
              ))}
            </ul>
          </Card>
        </div>
      ))}
    </div>
  )
}

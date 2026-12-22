// SPDX-License-Identifier: AGPL-3.0-or-later
import { useSearchParams } from 'react-router-dom'
import { Check, WifiOff } from 'lucide-react'
import { lastKnown, loadState } from '../lib/freshness'
import { useClusters, useEvents } from '../lib/queries'
import { liveLabel, useLive } from '../lib/stream'
import { Card } from '../components/Card'
import { Chip } from '../components/Chip'
import { Empty } from '../components/Empty'
import { EventRow } from '../components/EventRow'
import { Segmented } from '../components/Segmented'
import { TopBar } from '../components/TopBar'

type Type = 'Warning' | 'all'

/**
 * The cluster events the server keeps, newest first: warnings by default,
 * or all; every cluster or one. Both choices are in the URL (replaced).
 */
export function Events() {
  const [params, setParams] = useSearchParams()
  const cluster = params.get('cluster') ?? ''
  const type: Type = params.get('type') === 'all' ? 'all' : 'Warning'
  const q = useEvents(cluster, type)
  const clusters = useClusters()
  const live = useLive()
  const set = (k: string, v: string) =>
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (v) next.set(k, v)
        else next.delete(k)
        return next
      },
      { replace: true },
    )
  const events = q.data ?? []
  const state = loadState(q)
  // The server answers from its caches, unreachable clusters included: their
  // events are as old as their last contact, never live.
  const down = (clusters.data ?? []).filter((c) => (!cluster || c.name === cluster) && lastKnown(c))
  const only = cluster ? down.find((c) => c.name === cluster) : undefined
  const label = only
    ? liveLabel(live, { dataUpdatedAt: q.dataUpdatedAt, isError: q.isError, live: false, asOf: only.lastSeen || undefined })
    : liveLabel(live, q)

  return (
    <div className="px-4 pb-6">
      <TopBar />
      <h1 className="t-title mt-2">Events</h1>
      <p className="t-sub mt-1">
        {q.data ? `${events.length}${events.length >= 300 ? '+' : ''} ${type === 'Warning' ? 'warnings' : 'events'}` : '…'} · {cluster || 'all clusters'} · {label}
        {!only && down.length > 0 && <span className="text-unknown"> · {down.map((c) => `${c.name} ${lastKnown(c)}`).join(' · ')}</span>}
      </p>
      <div className="mt-4">
        <Segmented
          label="Type"
          value={type}
          onChange={(v) => set('type', v === 'all' ? 'all' : '')}
          options={[
            { value: 'Warning', label: 'Warnings' },
            { value: 'all', label: 'All' },
          ]}
        />
      </div>
      {(clusters.data?.length ?? 0) > 1 && (
        <div role="group" aria-label="Cluster" className="-mx-4 mt-2.5 flex gap-1.5 overflow-x-auto px-4 [scrollbar-width:none]">
          <Chip on={!cluster} onClick={() => set('cluster', '')} className="px-2.5! py-1!">
            all clusters
          </Chip>
          {clusters.data?.map((c) => (
            <Chip key={c.name} on={cluster === c.name} onClick={() => set('cluster', c.name)} className="px-2.5! py-1!">
              {c.name}
            </Chip>
          ))}
        </div>
      )}
      <div className="mt-3">
        {state === 'loading' ? (
          <div className="card h-[240px]" aria-hidden="true" />
        ) : state === 'failed' ? (
          <Card>
            <Empty icon={<WifiOff size={22} />} title="Cannot load events">
              {q.error?.message}
            </Empty>
          </Card>
        ) : events.length === 0 ? (
          <Card>
            <Empty icon={<Check size={22} />} title={type === 'Warning' ? 'No warnings' : 'No events'}>
              {type === 'Warning' ? 'Nothing has complained lately.' : 'The clusters keep events for about an hour.'}
            </Empty>
          </Card>
        ) : (
          <Card>
            <ul className="divide-y divide-rule">
              {events.map((e, i) => (
                <li key={`${e.cluster}/${e.object.namespace}/${e.object.name}/${e.reason}/${i}`}>
                  <EventRow e={e} showCluster={!cluster} back="Events" />
                </li>
              ))}
            </ul>
          </Card>
        )}
      </div>
    </div>
  )
}

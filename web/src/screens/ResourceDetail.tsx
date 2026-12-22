// SPDX-License-Identifier: AGPL-3.0-or-later
import { useEffect, useState } from 'react'
import { Link, useLocation, useParams, useSearchParams } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { Check, ChevronDown, Clock, Eye, EyeOff, KeyRound, Lock, TriangleAlert, WifiOff, X } from 'lucide-react'
import type { Container, Detail, Revealed } from '../lib/api'
import { ApiError, groupOf, revealSecret } from '../lib/api'
import { ago } from '../lib/format'
import { detailNotice, type DetailNotice } from '../lib/freshness'
import { kindPlural } from '../lib/kinds'
import { useBack } from '../lib/nav'
import { listPath } from '../lib/paths'
import { keys, useClusters, useDetail } from '../lib/queries'
import { watchDetailEvents } from '../lib/stream'
import { whyClass } from '../lib/tone'
import { Badge } from '../components/Badge'
import { Card, SectionHead } from '../components/Card'
import { Chip } from '../components/Chip'
import { ConditionsGrid } from '../components/ConditionsGrid'
import { ContainerCard } from '../components/ContainerCard'
import { Empty } from '../components/Empty'
import { EventRow } from '../components/EventRow'
import { FactsGrid } from '../components/FactsGrid'
import { RelatedList } from '../components/RelatedList'
import { Segmented } from '../components/Segmented'
import { TopBar } from '../components/TopBar'
import { YamlView } from '../components/YamlView'
import { Logs } from './Logs'

export interface DetailParams {
  cluster: string
  group: string
  version: string
  resource: string
  ns: string
  name: string
}

/** The route form: `/c/:cluster/r/:group/:version/:resource/:ns/:name`. */
export function ResourceDetailRoute() {
  const p = useParams()
  return (
    <ResourceDetail
      cluster={p.cluster ?? ''}
      group={groupOf(p.group ?? '')}
      version={p.version ?? ''}
      resource={p.resource ?? ''}
      ns={p.ns ?? '_'}
      name={p.name ?? ''}
    />
  )
}

type Tab = 'overview' | 'yaml' | 'events' | 'logs'

/**
 * One object: a hero with its state and the one-line why, then Overview ·
 * YAML · Events (· Logs for a pod). The tab is in the URL, replaced, so back
 * leaves the object. `close` turns the screen into the desktop's right
 * pane: a close button instead of the way back.
 */
export function ResourceDetail({ close, ...p }: DetailParams & { close?: string }) {
  const q = useDetail(p.cluster, p.group, p.version, p.resource, p.ns, p.name)
  const [params, setParams] = useSearchParams()
  const location = useLocation()
  const d = q.data
  const clusters = useClusters()
  const notice = detailNotice({
    error: q.error,
    hasData: !!d,
    dataUpdatedAt: q.dataUpdatedAt,
    cluster: clusters.data?.find((c) => c.name === p.cluster),
  })
  // A 404 replaces whatever was loaded before: the object is gone.
  const gone = notice?.kind === 'gone'
  const isPod = p.group === '' && p.resource === 'pods'
  const tabs: { value: Tab; label: string }[] = [
    { value: 'overview', label: 'Overview' },
    { value: 'yaml', label: 'YAML' },
    { value: 'events', label: d && d.events.length ? `Events ${d.events.length}` : 'Events' },
    ...(isPod ? [{ value: 'logs' as Tab, label: 'Logs' }] : []),
  ]
  const asked = params.get('tab') as Tab | null
  const tab: Tab = tabs.some((t) => t.value === asked) ? (asked as Tab) : 'overview'
  const setTab = (t: Tab) =>
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (t === 'overview') next.delete('tab')
        else next.set('tab', t)
        return next
      },
      // Keep the link's state: it says where back goes.
      { replace: true, state: location.state },
    )

  // Changes to events refresh this detail only while its Events tab is open
  // (see lib/stream.ts); opening the tab refreshes it once.
  const qc = useQueryClient()
  const showsEvents = tab === 'events'
  useEffect(() => {
    if (!showsEvents) return
    const key = keys.detail(p.cluster, p.group, p.version, p.resource, p.ns, p.name)
    const off = watchDetailEvents(key)
    const st = qc.getQueryState(key)
    if (st?.status === 'success' && st.fetchStatus === 'idle') void qc.invalidateQueries({ queryKey: key, exact: true })
    return off
  }, [showsEvents, qc, p.cluster, p.group, p.version, p.resource, p.ns, p.name])

  const kindName = d?.ref.kind ? kindPlural(d.ref.kind) : p.resource
  const back = useBack({ to: listPath(p.cluster, p.group, p.version, p.resource), label: kindName })

  return (
    <div className="px-4 pb-6">
      {close ? (
        <div className="flex justify-end pt-3">
          <Link to={close} aria-label="Close" className="ib">
            <X size={16} aria-hidden="true" />
          </Link>
        </div>
      ) : (
        <TopBar back={back} />
      )}
      {q.isPending && <HeroSkeleton />}
      {q.isError && (!d || gone) && (
        <Card className="mt-3">
          <ErrorState err={q.error} kind={kindName} name={p.name} />
        </Card>
      )}
      {d && !gone && (
        <>
          {notice && <NoticeStrip notice={notice} />}
          <Hero d={d} cluster={p.cluster} />
          <div className="mt-3">
            <Segmented label="Sections" options={tabs} value={tab} onChange={setTab} />
          </div>
          <div className="mt-3">
            {tab === 'overview' && <Overview d={d} cluster={p.cluster} />}
            {tab === 'yaml' && <YamlView object={d.object} />}
            {tab === 'events' && <Events d={d} />}
            {tab === 'logs' && isPod && <Logs cluster={p.cluster} namespace={p.ns} pod={p.name} containers={d.containers ?? []} />}
          </div>
        </>
      )}
    </div>
  )
}

function ErrorState({ err, kind, name }: { err: Error; kind: string; name: string }) {
  const status = err instanceof ApiError ? err.status : 0
  if (status === 403)
    return (
      <Empty icon={<Lock size={22} />} title={`No access to ${kind}`}>
        The cluster does not let MazeKC read this object.
      </Empty>
    )
  if (status === 404) return <Empty title={`No ${name} here`}>It may have been deleted. {err.message}</Empty>
  return (
    <Empty icon={<WifiOff size={22} />} title="Cannot load this object">
      {err.message}
    </Empty>
  )
}

/** Above the hero when the detail is not current: the last known state, and how old. */
function NoticeStrip({ notice }: { notice: Exclude<DetailNotice, null | { kind: 'gone' }> }) {
  const Icon = notice.kind === 'unreachable' ? WifiOff : Clock
  return (
    <div role="status" className="card mt-3 flex items-center gap-2 px-3.5 py-2.5">
      <Icon size={14} className="shrink-0 text-unknown" aria-hidden="true" />
      <span className="t-mono min-w-0 text-[11px] break-words text-muted">{notice.text}</span>
    </div>
  )
}

/** The one line that says why: the last crash of a failing container, else the state's own message. */
function why(d: Detail): string | null {
  if (d.status.state !== 'bad' && d.status.state !== 'warn') return null
  const crashed = d.containers?.find((c) => c.state.state === 'bad' && c.lastTermination)
  if (crashed?.lastTermination) {
    const lt = crashed.lastTermination
    return `${crashed.name}: ${lt.reason} · exit ${lt.exitCode} · ${ago(lt.finishedAt)}`
  }
  return d.status.message || d.status.reason || null
}

function Hero({ d, cluster }: { d: Detail; cluster: string }) {
  const main = (d.containers ?? []).filter((c) => !c.init)
  // Sidecars too, as the server counts them in the list.
  const restarts = (d.containers ?? []).filter((c) => !c.init || c.sidecar).reduce((n, c) => n + c.restarts, 0)
  const ready = main.filter((c) => c.ready).length
  const line = why(d)
  const long = d.ref.name.length > 24
  const trouble = d.status.state === 'bad' || d.status.state === 'warn'
  return (
    <Card bad={d.status.state === 'bad'} className="mt-3">
      <div className="p-3.5">
        <div className="flex flex-wrap items-center gap-1.5">
          <Chip>{d.ref.kind}</Chip>
          <Chip>{cluster}</Chip>
          {d.ref.namespace && <Chip>{d.ref.namespace}</Chip>}
          <span className="t-mono ml-auto text-[10.5px] text-dim">{ago(d.created)}</span>
        </div>
        <h1 className={`t-hero mt-2.5 break-all ${long ? 'text-[25px]! [font-stretch:78%]!' : ''}`}>{d.ref.name}</h1>
        <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
          <Badge status={d.status} />
          {restarts > 0 && <Badge status={{ state: trouble ? d.status.state : 'unknown', label: `${restarts} ${restarts === 1 ? 'restart' : 'restarts'}` }} soft />}
          {d.containers && main.length > 0 && (
            <Chip>
              {ready}/{main.length} ready
            </Chip>
          )}
        </div>
      </div>
      {line && (
        <div className={whyClass(d.status.state)}>
          <TriangleAlert size={14} className="shrink-0" aria-hidden="true" />
          <span className="min-w-0 break-words">{line}</span>
        </div>
      )}
    </Card>
  )
}

function Overview({ d, cluster }: { d: Detail; cluster: string }) {
  const meta = (d.object.metadata ?? {}) as { labels?: Record<string, string>; annotations?: Record<string, string> }
  const labels = Object.entries(meta.labels ?? {})
  const annotations = Object.entries(meta.annotations ?? {})
  const containers = d.containers ?? []
  const inits = containers.filter((c) => c.init).length
  const back = d.ref.name
  // A short related list reads as one; a long one (a Deployment's pods) by kind.
  const groups = groupRelated(d.related)
  return (
    <>
      <FactsGrid cluster={cluster} facts={[...d.facts, { label: 'Created', value: `${d.created.slice(0, 10)} · ${ago(d.created)}` }]} owners={d.owners} back={back} />

      {d.secret && <SecretKeys key={`${d.ref.namespace}/${d.ref.name}`} d={d} cluster={cluster} />}

      {containers.length > 0 && (
        <>
          <SectionHead title="Containers" aside={`${containers.length - inits}${inits ? ` · ${inits} init` : ''}`} />
          <div className="flex flex-col gap-2.5">
            {sortContainers(containers).map((c) => (
              <ContainerCard key={c.name} c={c} usage={d.usage?.find((u) => u.container === c.name)} />
            ))}
          </div>
        </>
      )}

      {d.conditions.length > 0 && (
        <>
          <SectionHead title="Conditions" />
          <ConditionsGrid conditions={d.conditions} />
        </>
      )}

      {labels.length > 0 && (
        <>
          <SectionHead title="Labels" aside={labels.length} />
          <Card className="flex flex-wrap gap-1.5 p-3.5">
            {labels.map(([k, v]) => (
              <Chip key={k} className="max-w-full">
                <span className="truncate">
                  {k}={v}
                </span>
              </Chip>
            ))}
          </Card>
        </>
      )}

      {annotations.length > 0 && (
        <details className="group mt-7">
          <summary className="flex cursor-pointer list-none items-baseline justify-between px-1 [&::-webkit-details-marker]:hidden">
            <h2 className="t-h2">
              Annotations<small className="t-mono ml-1.5 text-[11px] font-normal tracking-normal text-muted">{annotations.length}</small>
            </h2>
            <ChevronDown size={16} className="text-muted transition-transform group-open:rotate-180" aria-hidden="true" />
          </summary>
          <Card className="mt-2.5 divide-y divide-rule">
            {annotations.map(([k, v]) => (
              <div key={k} className="px-3.5 py-2.5">
                <div className="t-mono text-[10.5px] break-all text-muted">{k}</div>
                <div className="t-mono mt-0.5 line-clamp-6 text-[11.5px] break-all">{v}</div>
              </div>
            ))}
          </Card>
        </details>
      )}

      {groups.map((g) => (
        <div key={g.title}>
          <SectionHead title={g.title} aside={g.items.length} />
          <RelatedList cluster={cluster} related={g.items} back={back} />
        </div>
      ))}
    </>
  )
}

const sortContainers = (cs: Container[]) => [...cs.filter((c) => !c.init), ...cs.filter((c) => c.init)]

function groupRelated(related: Detail['related']): { title: string; items: Detail['related'] }[] {
  if (related.length === 0) return []
  if (related.length <= 6) return [{ title: 'Related', items: related }]
  const by = new Map<string, Detail['related']>()
  for (const r of related) by.set(r.ref.kind, [...(by.get(r.ref.kind) ?? []), r])
  return [...by.entries()].map(([kind, items]) => ({ title: kindPlural(kind), items }))
}

function Events({ d }: { d: Detail }) {
  const events = [...d.events].sort((a, b) => Date.parse(b.lastSeen) - Date.parse(a.lastSeen))
  if (events.length === 0)
    return (
      <Card>
        <Empty icon={<Check size={20} />} title="No events">
          The cluster keeps events for about an hour.
        </Empty>
      </Card>
    )
  return (
    <Card>
      <ul className="divide-y divide-rule">
        {events.map((e, i) => (
          <li key={`${e.reason}/${e.lastSeen}/${i}`}>
            <EventRow e={e} showObject={false} />
          </li>
        ))}
      </ul>
    </Card>
  )
}

/**
 * A Secret's keys and sizes. Values stay on the server; when it allows it,
 * one value at a time is fetched on request, held only in this component's
 * state (never in the query cache), and dropped on Hide, when leaving, and
 * when the page is hidden (so an app switcher's snapshot never holds it). A
 * value that is not text comes base64-encoded and is labelled so.
 */
function SecretKeys({ d, cluster }: { d: Detail; cluster: string }) {
  const s = d.secret!
  const [shown, setShown] = useState<({ key: string } & Revealed) | null>(null)
  useEffect(() => {
    const onVisibility = () => {
      if (document.hidden) setShown(null)
    }
    document.addEventListener('visibilitychange', onVisibility)
    return () => document.removeEventListener('visibilitychange', onVisibility)
  }, [])
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const reveal = async (key: string) => {
    setBusy(key)
    setError(null)
    try {
      const r = await revealSecret(cluster, d.ref.namespace ?? '', d.ref.name, key)
      // Revealed while the page went to the background: don't keep it.
      setShown(document.hidden ? null : { key, ...r })
    } catch (err) {
      setShown(null)
      setError(err instanceof ApiError && err.status === 403 ? 'The server does not allow revealing values.' : (err as Error).message)
    } finally {
      setBusy(null)
    }
  }

  return (
    <>
      <SectionHead title="Keys" aside={s.keys.length} />
      <Card>
        {s.keys.length === 0 ? (
          <Empty title="No keys" />
        ) : (
          <ul className="divide-y divide-rule">
            {s.keys.map((k) => (
              <li key={k.name} className="px-3.5 py-2.5">
                <div className="flex items-center gap-3">
                  <KeyRound size={14} className="shrink-0 text-dim" aria-hidden="true" />
                  <span className="t-mono min-w-0 flex-1 truncate text-[13px]">{k.name}</span>
                  <span className="t-mono shrink-0 text-[10.5px] text-muted">
                    {k.bytes} {k.bytes === 1 ? 'byte' : 'bytes'}
                  </span>
                  {s.revealable &&
                    (shown?.key === k.name ? (
                      <button type="button" onClick={() => setShown(null)} className="t-mono flex h-8 items-center gap-1.5 rounded-segment border border-edge px-2.5 text-[11.5px]">
                        <EyeOff size={13} aria-hidden="true" /> Hide
                      </button>
                    ) : (
                      <button
                        type="button"
                        onClick={() => reveal(k.name)}
                        disabled={busy !== null}
                        className="t-mono flex h-8 items-center gap-1.5 rounded-segment border border-edge px-2.5 text-[11.5px] disabled:opacity-50"
                      >
                        <Eye size={13} aria-hidden="true" /> {busy === k.name ? '…' : 'Reveal'}
                      </button>
                    ))}
                </div>
                {shown?.key === k.name && (
                  <>
                    {shown.encoding === 'base64' && <p className="t-label mt-2">binary value · base64</p>}
                    <pre className="t-mono mt-2 max-h-60 overflow-auto rounded-[10px] border border-rule bg-band px-3 py-2 text-[12px] break-all whitespace-pre-wrap">{shown.value}</pre>
                  </>
                )}
              </li>
            ))}
          </ul>
        )}
        {error && <p className="t-mono border-t border-rule px-3.5 py-2 text-[11px] text-bad">{error}</p>}
        {!s.revealable && (
          <p className="t-mono border-t border-rule bg-band px-3.5 py-2.5 text-[10.5px] text-muted">
            Values stay on the server. Revealing them is turned off (<span className="text-text">secrets.revealValues</span>).
          </p>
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
        <div className="skel mt-3 h-8 w-56" />
        <div className="skel mt-3 h-5 w-44" />
      </div>
      <div className="skel mt-3 h-[42px] rounded-control" />
      <div className="card mt-3 h-[180px]" />
    </div>
  )
}

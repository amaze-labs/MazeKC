// SPDX-License-Identifier: AGPL-3.0-or-later
import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronDown, Download, RefreshCw, Search as SearchIcon, TriangleAlert, WrapText } from 'lucide-react'
import type { Container, LogLine } from '../lib/api'
import { ApiError, getLogs, logStreamURL } from '../lib/api'
import { NOTHING_FOLLOWED, appendLines, clock, filterLines, levelCounts, logsText, numbered, runLength, type Followed } from '../lib/logs'
import { Empty } from '../components/Empty'
import { LogView } from '../components/LogView'
import { Segmented } from '../components/Segmented'

/** As many lines as the server sends by default; the follow stream starts with as many. */
const TAIL = 500
/** A followed log keeps at most this many lines in memory. */
const KEEP = 5000

type Run = 'current' | 'previous'

function pickContainer(cs: Container[]): string {
  const main = cs.filter((c) => !c.init)
  return (main.find((c) => c.state.state === 'bad') ?? main[0] ?? cs[0])?.name ?? ''
}

function usePageVisible(): boolean {
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  useEffect(() => {
    const on = () => setVisible(document.visibilityState !== 'hidden')
    document.addEventListener('visibilitychange', on)
    return () => document.removeEventListener('visibilitychange', on)
  }, [])
  return visible
}

/**
 * Following: the stream's lines, from the last TAIL on. Closed when off,
 * when the page is hidden (reopened, from the tail again, when it is back)
 * and on unmount. A broken stream is not retried behind the user's back:
 * it stops and says so.
 */
function useFollow(on: boolean, url: string) {
  const [log, setLog] = useState<Followed>(NOTHING_FOLLOWED)
  const [state, setState] = useState<'idle' | 'open' | 'ended' | 'broken'>('idle')
  const visible = usePageVisible()
  useEffect(() => {
    if (!on || !visible) return
    const es = new EventSource(url)
    es.onopen = () => setState('open')
    let buf: LogLine[] = []
    let timer: ReturnType<typeof setTimeout> | undefined
    const flush = () => {
      timer = undefined
      // Numbered once here, so each line keeps its key and its level after
      // older lines are dropped: a flush renders and counts the new lines only.
      const add = numbered(buf)
      buf = []
      setLog((prev) => appendLines(prev, add, KEEP))
    }
    es.addEventListener('line', (e) => {
      try {
        buf.push(JSON.parse((e as MessageEvent<string>).data) as LogLine)
      } catch {
        return
      }
      timer ??= setTimeout(flush, 120)
    })
    es.addEventListener('end', () => {
      es.close()
      flush()
      setState('ended')
    })
    es.onerror = () => {
      es.close()
      flush()
      setState('broken')
    }
    return () => {
      es.close()
      if (timer) clearTimeout(timer)
      // Before the next stream (another container, follow on again, back
      // from hidden): it starts empty, even if it never opens.
      setLog(NOTHING_FOLLOWED)
      setState('idle')
    }
  }, [on, visible, url])
  return { lines: log.lines, counts: log.counts, state }
}

/** A pod's logs: container, current or previous run, follow, filter, download. */
export function Logs({ cluster, namespace, pod, containers }: { cluster: string; namespace: string; pod: string; containers: Container[] }) {
  const [container, setContainer] = useState(() => pickContainer(containers))
  const [run, setRun] = useState<Run>('current')
  const [follow, setFollow] = useState(false)
  const [filter, setFilter] = useState('')
  const [wrap, setWrap] = useState(false)
  const c = containers.find((x) => x.name === container) ?? containers[0]
  const previous = run === 'previous'
  const following = follow && !previous

  const snap = useQuery({
    queryKey: ['logs', cluster, namespace, pod, container, previous],
    queryFn: ({ signal }) => getLogs(cluster, namespace, pod, { container, previous, tail: TAIL }, signal).then((r) => ({ ...r, lines: numbered(r.lines) })),
    enabled: !following && !!container,
    staleTime: 0,
    gcTime: 60_000,
    refetchInterval: false,
    retry: false,
  })
  const stream = useFollow(following, logStreamURL(cluster, namespace, pod, container, TAIL))

  const all = useMemo(() => (following ? stream.lines : (snap.data?.lines ?? [])), [following, stream.lines, snap.data])
  const lines = useMemo(() => filterLines(all, filter), [all, filter])
  // Following, the counts are kept as lines come and go; a snapshot is counted once.
  const snapCounts = useMemo(() => levelCounts(snap.data?.lines ?? []), [snap.data])
  const counts = following ? stream.counts : snapCounts

  // Following sticks to the bottom while the bottom is in view.
  const end = useRef<HTMLDivElement>(null)
  const atEnd = useRef(true)
  useEffect(() => {
    const el = end.current
    if (!el) return
    const io = new IntersectionObserver(([e]) => (atEnd.current = e.isIntersecting))
    io.observe(el)
    return () => io.disconnect()
  }, [])
  useEffect(() => {
    if (following && atEnd.current) end.current?.scrollIntoView({ block: 'end' })
  }, [following, stream.lines])

  const download = () => {
    const blob = new Blob([logsText(all)], { type: 'text/plain;charset=utf-8' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = `${pod}-${container}${previous ? '-previous' : ''}.txt`
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 1000)
  }

  const lt = c?.lastTermination
  const runNo = c ? (previous ? c.restarts : c.restarts + 1) : 0
  const snapError = snap.error instanceof ApiError ? snap.error : null

  let note: string
  if (following)
    note =
      stream.state === 'ended'
        ? 'the container stopped · stream ended'
        : stream.state === 'broken'
          ? 'follow stopped · the stream broke off'
          : stream.state === 'open'
            ? 'following live'
            : 'connecting…'
  else if (snap.data?.truncated) note = `last ${TAIL} lines · may be cut short`
  else note = `last ${TAIL} lines`

  return (
    <div>
      <div className="flex flex-wrap items-center gap-2">
        {containers.length > 1 && (
          <label className="relative flex h-10 items-center gap-1.5 rounded-control border border-edge bg-card pr-2.5 pl-3">
            <span className="t-mono text-[12px] text-muted">container</span>
            <span className="t-mono max-w-[140px] truncate text-[12.5px]">{container}</span>
            <ChevronDown size={14} className="text-muted" aria-hidden="true" />
            <select aria-label="Container" value={container} onChange={(e) => setContainer(e.target.value)} className="absolute inset-0 cursor-pointer opacity-0">
              {containers.map((x) => (
                <option key={x.name} value={x.name}>
                  {x.name}
                  {x.init ? ' (init)' : ''}
                </option>
              ))}
            </select>
          </label>
        )}
        <div className="min-w-[200px] flex-1">
          <Segmented
            label="Run"
            value={run}
            onChange={setRun}
            options={[
              { value: 'current', label: 'Current' },
              { value: 'previous', label: 'Previous run' },
            ]}
          />
        </div>
        <button
          type="button"
          role="switch"
          aria-checked={following}
          disabled={previous}
          onClick={() => setFollow((f) => !f)}
          className="flex h-10 items-center gap-2 rounded-control border border-edge bg-card px-3 disabled:opacity-45"
        >
          <span className="t-mono text-[12px] text-muted">follow</span>
          <span className={`relative h-[18px] w-[30px] rounded-full transition-colors ${following ? 'bg-ink' : 'bg-track'}`} aria-hidden="true">
            <i className={`absolute top-[2px] size-[14px] rounded-full bg-card shadow-sm transition-[left] ${following ? 'left-[14px]' : 'left-[2px]'}`} />
          </span>
        </button>
      </div>

      <div className="mt-2.5 flex h-11 items-center rounded-control border border-edge bg-card">
        <SearchIcon size={16} className="ml-3 shrink-0 text-muted" aria-hidden="true" />
        <input
          type="search"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          placeholder="filter lines"
          aria-label="Filter lines"
          className="t-mono h-full min-w-0 flex-1 bg-transparent px-2.5 text-[13px] outline-none placeholder:text-dim"
        />
        <span className="t-mono shrink-0 pr-3 text-[11px] text-muted">
          <span className={counts.errors ? 'text-bad' : ''}>
            {counts.errors} {counts.errors === 1 ? 'error' : 'errors'}
          </span>
          {' · '}
          <span className={counts.warnings ? 'text-warn' : ''}>
            {counts.warnings} {counts.warnings === 1 ? 'warning' : 'warnings'}
          </span>
        </span>
      </div>

      <div className="mt-3">
        {snapError && !following ? (
          <div className="card">
            <Empty title={previous ? 'No previous run to show' : 'Cannot read the logs'}>{snapError.message}</Empty>
          </div>
        ) : (
          <LogView
            lines={lines}
            wrap={wrap}
            head={
              <div className="t-mono flex items-center justify-between gap-2 border-b border-rule bg-band px-3.5 py-2 text-[10.5px] text-muted">
                <span className="min-w-0 truncate">
                  {runNo > 0 && `run ${runNo}`}
                  {previous && lt?.startedAt && ` · started ${clock(lt.startedAt).slice(0, 8)}`}
                  {runNo > 0 && ' · '}
                  <span className={stream.state === 'broken' && following ? 'text-warn' : ''}>{note}</span>
                </span>
                <span className="flex shrink-0 items-center gap-1">
                  {!following && (
                    <button type="button" onClick={() => snap.refetch()} aria-label="Reload" className="rounded-badge p-1 hover:bg-raised">
                      <RefreshCw size={13} className={snap.isFetching ? 'spin' : ''} aria-hidden="true" />
                    </button>
                  )}
                  <button type="button" onClick={() => setWrap((w) => !w)} aria-pressed={wrap} className="flex items-center gap-1 rounded-badge p-1 hover:bg-raised">
                    <WrapText size={13} aria-hidden="true" />
                    wrap {wrap ? 'on' : 'off'}
                  </button>
                  <button type="button" onClick={download} disabled={all.length === 0} aria-label="Download as text" className="rounded-badge p-1 hover:bg-raised disabled:opacity-40">
                    <Download size={13} aria-hidden="true" />
                  </button>
                </span>
              </div>
            }
            empty={
              <p className="t-mono px-3.5 py-6 text-center text-[11.5px] text-muted">
                {snap.isPending && !following ? 'loading…' : filter.trim() ? `no line matches "${filter.trim()}"` : following ? 'waiting for lines…' : 'no lines'}
              </p>
            }
            foot={
              previous && lt ? (
                <div className={`mx-3 mb-3 flex items-start gap-2 rounded-[10px] border px-3 py-2.5 text-[11.5px] t-mono ${lt.exitCode !== 0 ? 'border-bad-edge bg-bad-soft text-bad' : 'border-rule bg-band text-muted'}`}>
                  <TriangleAlert size={14} className="mt-px shrink-0" aria-hidden="true" />
                  <span>
                    Run ended {clock(lt.finishedAt).slice(0, 8)} · {lt.reason}, exit {lt.exitCode}
                    {runLength(lt.startedAt, lt.finishedAt) && ` · after ${runLength(lt.startedAt, lt.finishedAt)}`}
                  </span>
                </div>
              ) : null
            }
          />
        )}
        {/* Clear of the tab bar on a phone when following scrolls here. */}
        <div ref={end} className="scroll-mb-28 lg:scroll-mb-3" />
      </div>
    </div>
  )
}

// SPDX-License-Identifier: AGPL-3.0-or-later
import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Search as SearchIcon, SearchX, X } from 'lucide-react'
import { lastKnown, loadState } from '../lib/freshness'
import { refPath } from '../lib/paths'
import { useClusters, useSearch } from '../lib/queries'
import { liveLabel, useLive } from '../lib/stream'
import { Card } from '../components/Card'
import { Chip } from '../components/Chip'
import { Empty } from '../components/Empty'
import { ResourceRow } from '../components/ResourceRow'
import { TopBar } from '../components/TopBar'

/** Typing settles for this long before a search is sent. */
const DEBOUNCE = 250

/**
 * One box over every cluster's cached objects, namespaces and nodes. The
 * query lives in the URL (replaced), so coming back finds the results.
 */
export function Search() {
  const [params, setParams] = useSearchParams()
  const [text, setText] = useState(() => params.get('q') ?? '')
  const q = params.get('q') ?? ''

  useEffect(() => {
    const t = setTimeout(() => {
      if (text.trim() !== q) setParams(text.trim() ? { q: text.trim() } : {}, { replace: true })
    }, DEBOUNCE)
    return () => clearTimeout(t)
  }, [text, q, setParams])

  const r = useSearch(q)
  const results = r.data ?? []
  const state = loadState(r)
  const live = useLive()
  // Results come from the server's caches: an unreachable cluster's are its last known state.
  const clusters = useClusters().data
  const stale = (name: string) => lastKnown(clusters?.find((c) => c.name === name))

  return (
    <div className="px-4 pb-6">
      <TopBar />
      <h1 className="t-title mt-2">Search</h1>
      <p className="t-sub mt-1">every cluster · names of objects, namespaces and nodes</p>
      <div className="mt-4 flex h-12 items-center rounded-control border border-edge bg-card">
        <SearchIcon size={17} className="ml-3.5 shrink-0 text-muted" aria-hidden="true" />
        <input
          type="search"
          // The tab exists to type into.
          // oxlint-disable-next-line jsx-a11y/no-autofocus
          autoFocus
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="photo-ml, kube-system, homelab-01…"
          aria-label="Search"
          className="t-mono h-full min-w-0 flex-1 bg-transparent px-3 text-[14px] outline-none placeholder:text-dim [&::-webkit-search-cancel-button]:hidden"
        />
        {text && (
          <button type="button" onClick={() => setText('')} aria-label="Clear" className="mr-2 grid size-8 place-items-center rounded-segment text-muted">
            <X size={16} aria-hidden="true" />
          </button>
        )}
      </div>

      <div className="mt-4">
        {!q ? (
          <Card>
            <Empty icon={<SearchIcon size={22} />} title="Find anything by name">
              Pods, Deployments, Services, namespaces, nodes and every other kind the server has loaded, across all clusters.
            </Empty>
          </Card>
        ) : state === 'loading' ? (
          <div className="card h-[200px]" aria-hidden="true" />
        ) : state === 'failed' ? (
          <Card>
            <Empty title="Search failed">{r.error?.message}</Empty>
          </Card>
        ) : results.length === 0 ? (
          <Card>
            <Empty icon={<SearchX size={22} />} title={`Nothing named like "${q}"`}>
              Only kinds the server has loaded are searched; open a kind once to include it.
            </Empty>
          </Card>
        ) : (
          <>
            <p className="t-mono mb-2 px-1 text-[10.5px] text-muted">
              {results.length} {results.length === 1 ? 'result' : 'results'}
              {results.length >= 50 && ' · the first 50; type more to narrow'}
              {r.isError && ` · ${liveLabel(live, r)}`}
            </p>
            <Card>
              <ul className="divide-y divide-rule">
                {results.map((x) => (
                  <li key={`${x.cluster}/${x.ref.group}/${x.ref.resource}/${x.ref.namespace}/${x.ref.name}`}>
                    <ResourceRow
                      to={refPath(x.cluster, x.ref)}
                      back="Search"
                      name={x.ref.name}
                      status={x.status}
                      sub={[x.ref.kind, x.ref.namespace, stale(x.cluster)].filter(Boolean).join(' · ')}
                      aside={<Chip className="py-0!">{x.cluster}</Chip>}
                    />
                  </li>
                ))}
              </ul>
            </Card>
          </>
        )}
      </div>
    </div>
  )
}

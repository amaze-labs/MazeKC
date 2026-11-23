// SPDX-License-Identifier: AGPL-3.0-or-later
import { useMemo } from 'react'
import { useParams, useSearchParams } from 'react-router-dom'
import { WifiOff } from 'lucide-react'
import type { CategoryId } from '../lib/api'
import { ApiError } from '../lib/api'
import { findKind, kindParam, sortKinds } from '../lib/kinds'
import { CATEGORY_TITLE } from '../lib/categories'
import { useNamespace } from '../lib/namespace'
import { clusterPath } from '../lib/paths'
import { useKinds, useOverview } from '../lib/queries'
import { Card } from '../components/Card'
import { Empty } from '../components/Empty'
import { KindChips } from '../components/KindChips'
import { NamespacePicker } from '../components/NamespacePicker'
import { TopBar } from '../components/TopBar'
import { ListBody } from './ResourceList'

/**
 * `/c/:cluster/k/:category?kind=`: a category's kinds as chips, the
 * selected kind's objects below. The chip is in the URL (replaced, not
 * pushed), so back leaves the category instead of walking the chips.
 */
export function Kinds() {
  const { cluster = '', category = '' } = useParams()
  const [params, setParams] = useSearchParams()
  const kinds = useKinds(cluster)
  const overview = useOverview(cluster)
  const [ns] = useNamespace(cluster)
  const list = useMemo(() => sortKinds((kinds.data ?? []).filter((k) => k.category === category)), [kinds.data, category])
  const selected = findKind(list, params.get('kind')) ?? list[0]
  const cat = overview.data?.categories.find((c) => c.id === category)
  const title = CATEGORY_TITLE[category as CategoryId] ?? category

  return (
    <div className="px-4 pb-6">
      <TopBar back={{ to: clusterPath(cluster), label: cluster }} right={<NamespacePicker cluster={cluster} />} />
      <h1 className="t-title mt-2">{title}</h1>
      <p className="t-sub mt-1">
        {cluster}
        {cat && cat.count !== null && ` · ${cat.count} objects${ns ? ` in ${ns}` : ''}`}
        {!!cat?.failing && <span className="text-bad"> · {cat.failing} failing</span>}
        {!!cat?.pending && <span className="text-warn"> · {cat.pending} pending</span>}
      </p>
      {kinds.isError && !kinds.data ? (
        <Card className="mt-4">
          <Empty icon={<WifiOff size={22} />} title={kinds.error instanceof ApiError && kinds.error.status === 503 ? 'Not reachable' : 'Cannot load the kinds'}>
            {kinds.error.message}
          </Empty>
        </Card>
      ) : kinds.isPending ? (
        <div className="mt-4 flex gap-1.5" aria-hidden="true">
          {[80, 110, 100, 90].map((w) => (
            <div key={w} className="skel h-[34px] rounded-control" style={{ width: w }} />
          ))}
        </div>
      ) : list.length === 0 ? (
        <Card className="mt-4">
          <Empty title={`No ${title.toLowerCase()} kinds`}>This cluster serves no kind in this category.</Empty>
        </Card>
      ) : (
        <>
          <div className="mt-4">
            <KindChips kinds={list} selected={selected && kindParam(selected)} onSelect={(p) => setParams({ kind: p }, { replace: true })} />
          </div>
          {selected && (
            <div className="mt-3">
              <ListBody
                key={kindParam(selected)}
                cluster={cluster}
                group={selected.group}
                version={selected.version}
                resource={selected.resource}
                namespaced={selected.namespaced}
              />
            </div>
          )}
        </>
      )}
    </div>
  )
}

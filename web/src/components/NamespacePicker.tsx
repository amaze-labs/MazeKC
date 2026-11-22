// SPDX-License-Identifier: AGPL-3.0-or-later
import { ChevronDown, ListFilter } from 'lucide-react'
import { useList } from '../lib/queries'
import { useNamespace } from '../lib/namespace'

/**
 * The namespace filter of a cluster, remembered per cluster. A native
 * <select> under the family's button, so a phone gets its own wheel.
 */
export function NamespacePicker({ cluster }: { cluster: string }) {
  const [ns, setNs] = useNamespace(cluster)
  const list = useList(cluster, '', 'v1', 'namespaces')
  const names = (list.data?.items ?? []).map((i) => i.name)
  // A remembered namespace that has gone (or not loaded yet) stays selectable.
  if (ns && !names.includes(ns)) names.unshift(ns)
  return (
    <label className="relative flex h-10 items-center gap-2 rounded-control border border-edge bg-card pr-2.5 pl-3 text-text">
      <ListFilter size={15} className="text-muted" aria-hidden="true" />
      <span className="t-mono max-w-[150px] truncate text-[12.5px]">{ns || 'all namespaces'}</span>
      <ChevronDown size={15} className="text-muted" aria-hidden="true" />
      <select
        aria-label="Namespace"
        value={ns}
        onChange={(e) => setNs(e.target.value)}
        className="absolute inset-0 cursor-pointer opacity-0"
      >
        <option value="">all namespaces</option>
        {names.map((n) => (
          <option key={n} value={n}>
            {n}
          </option>
        ))}
      </select>
    </label>
  )
}

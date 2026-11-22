// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from 'react-router-dom'
import { ChevronRight } from 'lucide-react'
import type { Detail } from '../lib/api'
import { backState } from '../lib/nav'
import { refPath } from '../lib/paths'
import { Badge } from './Badge'

const REL: Record<string, string> = {
  'runs-on': 'runs on',
  mounts: 'mounts',
  uses: 'uses',
  selects: 'selects',
  'selected-by': 'selected by',
  owns: 'owns',
  runs: 'runs',
  'bound-to': 'bound to',
  'used-by': 'used by',
}

/** The objects around this one (its node, the Services selecting it, what it mounts), each a tap away. */
export function RelatedList({ cluster, related, back }: { cluster: string; related: Detail['related']; back: string }) {
  return (
    <ul className="card divide-y divide-rule overflow-hidden">
      {related.map((r, i) => (
        <li key={`${r.rel}/${r.ref.kind}/${r.ref.namespace}/${r.ref.name}/${i}`}>
          <Link to={refPath(cluster, r.ref)} state={backState(back)} className="press flex items-center gap-3 px-3.5 py-3">
            <div className="w-[92px] shrink-0">
              <div className="t-mono truncate text-[11px] text-muted">{r.ref.kind}</div>
              <div className="t-mono truncate text-[9.5px] text-dim">{REL[r.rel] ?? r.rel}</div>
            </div>
            <span className="t-name min-w-0 flex-1 truncate text-[14.5px]">{r.ref.name}</span>
            {r.status && <Badge status={r.status} soft />}
            <ChevronRight size={16} className="shrink-0 text-dim" aria-hidden="true" />
          </Link>
        </li>
      ))}
    </ul>
  )
}

// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from 'react-router-dom'
import type { Event } from '../lib/api'
import { reasonTone } from '../lib/events'
import { age } from '../lib/format'
import { backState } from '../lib/nav'
import { refPath } from '../lib/paths'
import { Badge } from './Badge'
import { Chip } from './Chip'

/**
 * One event: its reason as a tag (red or amber for a warning, grey for a
 * normal event), the object it is about, the message, how often and when.
 * Tapping it opens the object. `back` names the screen it was opened from.
 */
export function EventRow({ e, showCluster = false, showObject = true, back }: { e: Event; showCluster?: boolean; showObject?: boolean; back?: string }) {
  const tone = e.type === 'Warning' ? reasonTone(e.reason) : 'unknown'
  const body = (
    <>
      <div className="flex items-center justify-between gap-3">
        <span className="flex min-w-0 items-center gap-1.5">
          <Badge status={{ state: tone, label: e.reason }} soft />
          {showCluster && <Chip>{e.cluster}</Chip>}
        </span>
        <span className="t-mono shrink-0 text-[10.5px] text-muted">
          ×{e.count} · {age(e.lastSeen)}
        </span>
      </div>
      {showObject && (
        <div className="mt-1.5 flex min-w-0 items-baseline gap-2">
          <span className="t-name truncate text-[15px]">{e.object.name}</span>
          <span className="t-mono shrink-0 text-[10.5px] text-dim">
            {e.object.kind}
            {e.object.namespace ? ` · ${e.object.namespace}` : ''}
          </span>
        </div>
      )}
      <div className={`t-mono text-[11px] text-muted ${showObject ? 'truncate' : 'mt-1.5 break-words'}`}>{e.message}</div>
    </>
  )
  if (!showObject) return <div className="block px-3.5 py-3">{body}</div>
  return (
    <Link to={refPath(e.cluster, e.object)} state={back ? backState(back) : undefined} className="press block px-3.5 py-3">
      {body}
    </Link>
  )
}

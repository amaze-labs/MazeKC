// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react'
import type { Status } from '../lib/api'
import { DASH } from '../lib/format'
import { FILLED_BAD, SOFT } from '../lib/tone'

/**
 * A state, said as a badge. Filled only for the grave one (`bad`), unless
 * `soft` asks for the quiet form (a list of many bad rows, a reason tag).
 */
export function Badge({ status, soft = false, icon, className = '' }: { status: Status; soft?: boolean; icon?: ReactNode; className?: string }) {
  // The server's "no state to speak of" (a ConfigMap, a Role): nothing to wear.
  if (status.label === DASH) return null
  const tone = status.state === 'bad' && !soft ? FILLED_BAD : SOFT[status.state] ?? SOFT.unknown
  return (
    <span
      title={status.message || status.reason || undefined}
      className={`t-mono inline-flex items-center gap-[5px] rounded-badge px-2 py-1 text-[9.5px] leading-none font-semibold tracking-[0.1em] whitespace-nowrap uppercase ${tone} ${className}`}
    >
      {icon}
      {status.label}
    </span>
  )
}

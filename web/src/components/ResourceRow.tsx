// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import type { Status } from '../lib/api'
import { backState } from '../lib/nav'
import { useSelectedPath } from '../lib/selected'
import { STRIPE } from '../lib/tone'
import { Badge } from './Badge'

/**
 * One object in a list: a stripe when it needs a look, its name, a mono
 * line of facts, its state and a short aside (ready · age). Used by the
 * lists, Attention and Search, so an object reads the same everywhere.
 */
export function ResourceRow({
  to,
  name,
  status,
  sub,
  aside,
  back,
}: {
  to: string
  name: string
  status: Status
  sub?: ReactNode
  aside?: ReactNode
  back?: string
}) {
  const selected = useSelectedPath() === to
  const stripe = STRIPE[status.state]
  const tint = `${status.state === 'bad' ? 'bg-bad-soft/55' : ''} ${selected ? 'shadow-[inset_0_0_0_1.5px_var(--color-text)]' : ''}`
  return (
    <Link
      to={to}
      state={back ? backState(back) : undefined}
      aria-current={selected ? 'true' : undefined}
      className={`press relative flex items-center gap-3 py-3 pr-3.5 pl-4 ${tint}`}
    >
      {stripe && <span className={`absolute inset-y-0 left-0 w-[3px] ${stripe}`} aria-hidden="true" />}
      <div className="min-w-0 flex-1">
        <div className="t-name truncate text-[15px]">{name}</div>
        {sub && <div className="t-mono truncate text-[10.5px] text-muted">{sub}</div>}
      </div>
      <div className="flex shrink-0 flex-col items-end gap-1.5">
        <Badge status={status} />
        {aside && <span className="t-mono text-[10.5px] text-muted">{aside}</span>}
      </div>
    </Link>
  )
}

/** A quiet band naming a group of rows, with its count. */
export function GroupHead({ label, n }: { label: string; n: number }) {
  return (
    <div className="t-mono flex justify-between border-b border-rule bg-band px-3.5 py-1.5 text-[10.5px] text-muted">
      <span>{label}</span>
      <span>{n}</span>
    </div>
  )
}

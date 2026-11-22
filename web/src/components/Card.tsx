// SPDX-License-Identifier: AGPL-3.0-or-later
import type { HTMLAttributes, ReactNode } from 'react'

/** White card on the grey ground; `bad` marks a card in trouble. */
export function Card({ bad = false, className = '', children, ...rest }: { bad?: boolean; children: ReactNode } & HTMLAttributes<HTMLDivElement>) {
  return (
    <div {...rest} className={`card overflow-hidden ${bad ? 'card-bad' : ''} ${className}`}>
      {children}
    </div>
  )
}

/** A section heading with its small mono aside and an optional action on the right. */
export function SectionHead({ title, aside, action }: { title: string; aside?: ReactNode; action?: ReactNode }) {
  return (
    <div className="mt-7 mb-2.5 flex items-baseline justify-between gap-3 px-1">
      <h2 className="t-h2">
        {title}
        {aside !== undefined && <small className="t-mono ml-1.5 text-[11px] font-normal tracking-normal text-muted">{aside}</small>}
      </h2>
      {action}
    </div>
  )
}

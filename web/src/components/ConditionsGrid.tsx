// SPDX-License-Identifier: AGPL-3.0-or-later
import { Check, X } from 'lucide-react'
import type { Condition } from '../lib/api'

/**
 * An object's conditions, two to a row: a tick when the server calls it
 * good, a red cross when not, the reason below when there is one.
 */
export function ConditionsGrid({ conditions }: { conditions: Condition[] }) {
  return (
    <div className="card grid grid-cols-2 gap-px overflow-hidden bg-rule">
      {conditions.map((c, i) => (
        <div
          key={c.type}
          title={c.message || undefined}
          className={`flex min-w-0 items-start gap-2 bg-card px-3.5 py-2.5 ${i === conditions.length - 1 && i % 2 === 0 ? 'col-span-2' : ''}`}
        >
          {c.good ? (
            <Check size={15} strokeWidth={2.5} className="mt-px shrink-0 text-ok" aria-label="good" />
          ) : (
            <X size={15} strokeWidth={2.5} className="mt-px shrink-0 text-bad" aria-label="not good" />
          )}
          <div className="min-w-0">
            <div className={`text-[13.5px] font-semibold break-words ${c.good ? '' : 'text-bad'}`}>{c.type}</div>
            {(c.reason || (c.status !== 'True' && c.status !== 'False')) && (
              <div className="t-mono truncate text-[10px] text-muted">{c.reason || c.status}</div>
            )}
          </div>
        </div>
      ))}
    </div>
  )
}

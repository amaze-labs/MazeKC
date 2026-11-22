// SPDX-License-Identifier: AGPL-3.0-or-later
import { Fragment } from 'react'
import { Link } from 'react-router-dom'
import { ChevronRight } from 'lucide-react'
import type { Fact, ResourceRef } from '../lib/api'
import { refShort } from '../lib/kinds'
import { backState } from '../lib/nav'
import { refPath } from '../lib/paths'

/**
 * The facts the server computed for an object, two to a row on a hairline
 * grid: a small label over a mono value, a link when the fact names another
 * object. The owner chain closes it as "Controlled by rs/… › deploy/…".
 */
export function FactsGrid({ cluster, facts, owners, back }: { cluster: string; facts: Fact[]; owners: ResourceRef[]; back: string }) {
  // The server lists the direct owner as a fact too; the chain says it better.
  const shown = owners.length ? facts.filter((f) => f.label !== 'Controlled by') : facts
  return (
    <div className="card grid grid-cols-2 gap-px overflow-hidden bg-rule">
      {shown.map((f, i) => (
        <div key={`${f.label}-${i}`} className={`min-w-0 bg-card px-3.5 py-3 ${i === shown.length - 1 && i % 2 === 0 ? 'col-span-2' : ''}`}>
          <div className="t-label">{f.label}</div>
          <div className="t-mono mt-1 text-[12.5px] break-words">
            {f.ref ? (
              <Link to={refPath(cluster, f.ref)} state={backState(back)} className="underline decoration-edge underline-offset-[3px] hover:decoration-text">
                {f.value}
              </Link>
            ) : (
              f.value || '—'
            )}
          </div>
        </div>
      ))}
      {owners.length > 0 && (
        <div className="col-span-2 min-w-0 bg-card px-3.5 py-3">
          <div className="t-label">Controlled by</div>
          <div className="t-mono mt-1 flex flex-wrap items-center gap-x-1.5 gap-y-1 text-[12.5px]">
            {owners.map((o, i) => (
              <Fragment key={`${o.kind}/${o.name}`}>
                {i > 0 && <ChevronRight size={12} className="text-dim" aria-label="controlled by" />}
                <Link to={refPath(cluster, o)} state={backState(back)} className="break-all underline decoration-edge underline-offset-[3px] hover:decoration-text">
                  {refShort(o)}
                </Link>
              </Fragment>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

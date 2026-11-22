// SPDX-License-Identifier: AGPL-3.0-or-later
import { useEffect, useRef } from 'react'
import type { Kind } from '../lib/api'
import { kindParam, kindShort } from '../lib/kinds'

/**
 * The kinds of a category as a row of chips that scrolls sideways; the
 * selected one is solid ink. A chip says how many objects there are (none
 * when the server has not counted them yet) and, in red, how many need a
 * look.
 */
export function KindChips({ kinds, selected, onSelect }: { kinds: Kind[]; selected?: string; onSelect: (param: string) => void }) {
  const row = useRef<HTMLDivElement>(null)
  // The selected chip in view, also when the URL picked one far to the right.
  useEffect(() => {
    const el = row.current?.querySelector<HTMLElement>('[aria-pressed="true"]')
    if (el && row.current) row.current.scrollLeft = Math.max(0, el.offsetLeft - row.current.clientWidth / 2 + el.clientWidth / 2)
  }, [selected])
  return (
    <div ref={row} role="group" aria-label="Kinds" className="relative -mx-4 flex gap-1.5 overflow-x-auto px-4 pb-1 [scrollbar-width:none]">
      {kinds.map((k) => {
        const p = kindParam(k)
        const on = p === selected
        const issues = k.issues ?? 0
        return (
          <button
            key={p}
            type="button"
            aria-pressed={on}
            onClick={() => onSelect(p)}
            title={k.group ? `${k.kind} (${k.group})` : k.kind}
            className={`t-mono flex h-[34px] shrink-0 items-center gap-1.5 rounded-control border px-3 text-[12.5px] whitespace-nowrap ${
              on ? 'border-ink bg-ink text-on-ink' : 'border-edge bg-card text-text'
            }`}
          >
            {kindShort(k.kind)}
            <span className={`text-[11px] ${on ? 'opacity-75' : 'text-dim'}`}>
              {issues > 0 && (
                <>
                  <b className={`font-semibold ${on ? '' : 'text-bad'}`} aria-label={`${issues} need a look`}>
                    {issues}
                  </b>
                  {k.count !== null && ' · '}
                </>
              )}
              {k.count}
            </span>
          </button>
        )
      })}
    </div>
  )
}

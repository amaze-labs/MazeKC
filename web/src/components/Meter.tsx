// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * A capacity bar: `value` of `max`, the used part in ink (warn colour from
 * `warnAt`, a fraction of max, 0.8 by default). `requested` draws a marker
 * where the requests reach. A null value draws an empty track: unknown, not
 * zero. The marker is ink with a card-coloured halo, not the brand violet,
 * which is kept for the logo and the current tab.
 */
export function Meter({
  value,
  max,
  warnAt = 0.8,
  requested,
  size = 'md',
  label,
}: {
  value: number | null
  max: number
  warnAt?: number
  requested?: number
  size?: 'sm' | 'md'
  label?: string
}) {
  const frac = value === null || !max ? 0 : Math.min(1, Math.max(0, value / max))
  const req = requested === undefined || !max ? null : Math.min(1, Math.max(0, requested / max))
  const h = size === 'sm' ? 'h-1' : 'h-2'
  const fill = value !== null && max && value / max >= warnAt ? 'bg-warn-fill' : 'bg-fill'
  return (
    <div
      role="meter"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={max}
      aria-valuenow={value ?? undefined}
      className={`relative ${h} rounded-full bg-track`}
    >
      {value !== null && <i className={`absolute inset-y-0 left-0 rounded-full ${fill}`} style={{ width: `${frac * 100}%` }} />}
      {req !== null && (
        <u
          aria-hidden="true"
          className="absolute -top-[3px] -bottom-[3px] w-[2px] -translate-x-1/2 rounded-full bg-text outline-2 outline-card"
          style={{ left: `${req * 100}%` }}
        />
      )}
    </div>
  )
}

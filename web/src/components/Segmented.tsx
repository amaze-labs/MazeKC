// SPDX-License-Identifier: AGPL-3.0-or-later

/** A segmented control; the selected segment is solid ink. */
export function Segmented<T extends string>({
  options,
  value,
  onChange,
  label,
  fit = false,
}: {
  options: { value: T; label: string }[]
  value: T
  onChange: (v: T) => void
  label?: string
  /** Segments as wide as their labels, on one line (labels of unequal length). */
  fit?: boolean
}) {
  return (
    <div role="radiogroup" aria-label={label} className="flex gap-0.5 rounded-control border border-edge bg-card p-[3px]">
      {options.map((o) => {
        const on = o.value === value
        return (
          <button
            key={o.value}
            type="button"
            role="radio"
            aria-checked={on}
            onClick={() => onChange(o.value)}
            className={`t-mono rounded-segment py-1.5 text-[12px] ${fit ? 'flex-auto px-2 whitespace-nowrap' : 'flex-1 px-2.5'} ${on ? 'bg-ink text-on-ink' : 'text-muted'}`}
          >
            {o.label}
          </button>
        )
      })}
    </div>
  )
}

// SPDX-License-Identifier: AGPL-3.0-or-later

/** A segmented control; the selected segment is solid ink. */
export function Segmented<T extends string>({
  options,
  value,
  onChange,
  label,
}: {
  options: { value: T; label: string }[]
  value: T
  onChange: (v: T) => void
  label?: string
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
            className={`t-mono flex-1 rounded-segment px-2.5 py-1.5 text-[12px] ${on ? 'bg-ink text-on-ink' : 'text-muted'}`}
          >
            {o.label}
          </button>
        )
      })}
    </div>
  )
}

// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react'

/**
 * A machine fact in an outline (`k3s 1.36.6`, `context homelab`), or a
 * toggle when given onClick: `on` is the solid-ink selected form.
 */
export function Chip({
  children,
  on = false,
  onClick,
  className = '',
}: {
  children: ReactNode
  on?: boolean
  onClick?: () => void
  className?: string
}) {
  const tone = on ? 'border-ink bg-ink text-on-ink' : 'border-edge bg-card text-muted'
  const cls = `t-mono inline-flex items-center gap-1 rounded-badge border px-[7px] py-0.5 text-[10.5px] leading-[16px] whitespace-nowrap ${tone} ${className}`
  if (onClick) {
    return (
      <button type="button" aria-pressed={on} onClick={onClick} className={cls}>
        {children}
      </button>
    )
  }
  return <span className={cls}>{children}</span>
}

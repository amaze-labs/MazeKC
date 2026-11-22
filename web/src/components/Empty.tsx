// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react'

/** A quiet message where content would be: nothing here, or not yet. */
export function Empty({ icon, title, children }: { icon?: ReactNode; title: string; children?: ReactNode }) {
  return (
    <div className="flex flex-col items-center px-6 py-10 text-center">
      {icon && <div className="mb-3 text-dim">{icon}</div>}
      <p className="t-name text-[15px]">{title}</p>
      {children && <div className="t-sub mt-1 max-w-[34ch]">{children}</div>}
    </div>
  )
}

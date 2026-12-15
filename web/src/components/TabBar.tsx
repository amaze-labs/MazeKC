// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { Activity, Box, LayoutGrid, Search, SlidersHorizontal, TriangleAlert } from 'lucide-react'

interface Tab {
  to: string
  label: string
  icon: ReactNode
  /** Which paths keep this tab lit, besides its own. */
  owns?: (path: string) => boolean
  count?: number
}

const tabs = (attention: number): Tab[] => [
  { to: '/', label: 'Clusters', icon: <LayoutGrid size={21} aria-hidden="true" />, owns: (p) => p.startsWith('/c/') },
  { to: '/attention', label: 'Attention', icon: <TriangleAlert size={21} aria-hidden="true" />, count: attention },
  { to: '/images', label: 'Images', icon: <Box size={21} aria-hidden="true" />, owns: (p) => p.startsWith('/images/') },
  { to: '/search', label: 'Search', icon: <Search size={21} aria-hidden="true" /> },
  { to: '/events', label: 'Events', icon: <Activity size={21} aria-hidden="true" /> },
  { to: '/settings', label: 'Settings', icon: <SlidersHorizontal size={21} aria-hidden="true" /> },
]

/**
 * The six tabs at the bottom. The current one is said in text colour and a
 * violet bar on top — the brand's colour, and the only place a screen spends
 * it. Attention carries a red count of what needs a look.
 */
export function TabBar({ attention = 0 }: { attention?: number }) {
  const { pathname } = useLocation()
  return (
    <nav aria-label="Main" className="pb-safe fixed inset-x-0 bottom-0 z-40 border-t border-rule bg-card">
      <div className="mx-auto flex max-w-[640px]">
        {tabs(attention).map((t) => {
          const on = pathname === t.to || (t.owns?.(pathname) ?? false)
          const n = t.count ?? 0
          return (
            <Link
              key={t.to}
              to={t.to}
              aria-current={on ? 'page' : undefined}
              aria-label={n > 0 ? `${t.label}, ${n}` : undefined}
              className={`relative flex flex-1 flex-col items-center gap-1 pt-3 pb-1.5 ${on ? 'text-text' : 'text-dim'}`}
            >
              {on && <span className="absolute top-0 h-[3px] w-[26px] rounded-b-sm bg-brand" aria-hidden="true" />}
              <span className="relative">
                {t.icon}
                {n > 0 && (
                  <b className="t-mono absolute -top-1.5 left-3.5 grid h-[17px] min-w-[17px] place-items-center rounded-full border-2 border-card bg-bad px-1 text-[9.5px] leading-none font-semibold text-on-status">
                    {n > 99 ? '99+' : n}
                  </b>
                )}
              </span>
              <span className="t-mono text-[10px] leading-[14px] tracking-[-0.02em]">{t.label}</span>
            </Link>
          )
        })}
      </div>
    </nav>
  )
}

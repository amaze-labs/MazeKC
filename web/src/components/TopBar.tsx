// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { ChevronLeft } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { getVersion } from '../lib/api'
import { Logo } from './Logo'
import type { Back } from '../lib/nav'

/** The app's name and version, as every tool of the family wears it. */
export function Brand() {
  const version = useQuery({ queryKey: ['version'], queryFn: getVersion, staleTime: Infinity, refetchInterval: false })
  return (
    <div className="flex items-center gap-2.5">
      <Logo size={30} />
      <span className="text-[17px] font-bold tracking-[-0.01em]">KubeMaze</span>
      {version.data && <span className="t-mono text-[11.5px] text-dim">{version.data}</span>}
    </div>
  )
}

/**
 * The bar at the top of a screen: the brand (root screens) or a way back,
 * and the screen's own controls on the right.
 */
export function TopBar({ back, right }: { back?: Back; right?: ReactNode }) {
  return (
    <header className="pt-safe flex min-h-[52px] items-center justify-between gap-3 pb-1">
      {back ? (
        <Link to={back.to} onClick={back.onClick} className="-ml-1 flex items-center gap-1 py-2 pr-2 text-[14px] text-text">
          <ChevronLeft size={18} aria-hidden="true" />
          <span className="t-mono text-[13px]">{back.label}</span>
        </Link>
      ) : (
        // On the desktop the rail wears the brand.
        <div className="lg:invisible">
          <Brand />
        </div>
      )}
      {right && <div className="flex items-center gap-2">{right}</div>}
    </header>
  )
}

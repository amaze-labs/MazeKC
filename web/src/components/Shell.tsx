// SPDX-License-Identifier: AGPL-3.0-or-later
import { useEffect } from 'react'
import { Outlet, useLocation, useNavigationType } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { useAttention } from '../lib/queries'
import { startStream } from '../lib/stream'
import { Offline } from './Offline'
import { TabBar } from './TabBar'

/**
 * Every signed-in screen: the offline line, the screen, the tabs. The live
 * stream follows the session, not the route, so it is opened here once.
 */
export function Shell() {
  const qc = useQueryClient()
  const { pathname } = useLocation()
  const navigation = useNavigationType()
  const attention = useAttention()
  const n = (attention.data?.items.length ?? 0) + (attention.data?.unreachable.length ?? 0)

  useEffect(() => startStream(qc), [qc])

  // A new screen starts at the top; one you came back to keeps its place.
  useEffect(() => {
    if (navigation === 'PUSH') window.scrollTo(0, 0)
  }, [pathname, navigation])

  return (
    <div className="flex min-h-dvh flex-col">
      <Offline />
      <main className="mx-auto w-full max-w-[640px] flex-1 pb-28">
        <Outlet />
      </main>
      <TabBar attention={n} />
    </div>
  )
}

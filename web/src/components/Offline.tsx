// SPDX-License-Identifier: AGPL-3.0-or-later
import { CloudOff } from 'lucide-react'
import { useLive } from '../lib/stream'

/**
 * Above every screen while the network is gone: what is on screen is the
 * last thing loaded, and says so, so it is never read as live.
 */
export function Offline() {
  const live = useLive()
  if (live !== 'offline') return null
  return (
    <p role="status" className="t-mono flex items-center justify-center gap-2 border-b border-warn/50 px-4 py-2 text-[11.5px] text-warn">
      <CloudOff size={14} aria-hidden="true" />
      Offline · showing the last data loaded, not live
    </p>
  )
}

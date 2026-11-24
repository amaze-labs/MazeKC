// SPDX-License-Identifier: AGPL-3.0-or-later
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { LogOut } from 'lucide-react'
import { getVersion } from '../lib/api'
import { useAuth } from '../lib/auth'
import { shortVersion } from '../lib/format'
import { useClusters } from '../lib/queries'
import { setTheme, useThemeChoice, type ThemeChoice } from '../lib/theme'
import { Badge } from '../components/Badge'
import { Card, SectionHead } from '../components/Card'
import { Empty } from '../components/Empty'
import { Segmented } from '../components/Segmented'
import { TopBar } from '../components/TopBar'

/** Theme, the configured clusters (read-only: they come from the server's config), version, sign out. */
export function Settings() {
  const theme = useThemeChoice()
  const clusters = useClusters()
  const version = useQuery({ queryKey: ['version'], queryFn: getVersion, staleTime: Infinity, refetchInterval: false })
  const { logout } = useAuth()
  const [signOutError, setSignOutError] = useState('')
  const signOut = () => {
    setSignOutError('')
    logout().catch(() => setSignOutError('Not signed out: the server did not answer. Try again once it can be reached.'))
  }

  return (
    <div className="px-4 pb-6">
      <TopBar />
      <h1 className="t-title mt-2">Settings</h1>

      <SectionHead title="Theme" />
      <Segmented<ThemeChoice>
        label="Theme"
        value={theme}
        onChange={setTheme}
        options={[
          { value: 'auto', label: 'Auto' },
          { value: 'light', label: 'Light' },
          { value: 'dark', label: 'Dark' },
        ]}
      />

      <SectionHead title="Clusters" aside="from the server's config" />
      <Card>
        {clusters.isPending ? (
          <div className="h-[120px]" aria-hidden="true" />
        ) : !clusters.data?.length ? (
          <Empty title="No clusters">{clusters.error?.message}</Empty>
        ) : (
          <ul className="divide-y divide-rule">
            {clusters.data.map((c) => (
              <li key={c.name} className="flex items-center gap-3 px-3.5 py-3">
                <span className="size-2.5 shrink-0 rounded-full" style={{ backgroundColor: c.color }} aria-hidden="true" />
                <div className="min-w-0 flex-1">
                  <div className="t-name truncate text-[15px]">{c.name}</div>
                  <div className="t-mono truncate text-[10.5px] text-muted">
                    {[c.context && `context ${c.context}`, c.version && [c.distribution, shortVersion(c.version)].filter(Boolean).join(' ')].filter(Boolean).join(' · ') || 'never reached'}
                  </div>
                </div>
                <Badge status={c.reachable ? { state: 'ok', label: 'Reachable' } : { state: 'unknown', label: 'Unreachable' }} soft />
              </li>
            ))}
          </ul>
        )}
      </Card>

      <SectionHead title="About" />
      <Card className="divide-y divide-rule">
        <div className="flex items-center justify-between px-3.5 py-3">
          <span className="text-[14.5px]">MazeKC</span>
          <span className="t-mono text-[12px] text-muted">{version.data ?? '…'}</span>
        </div>
        <div className="flex items-center justify-between px-3.5 py-3">
          <span className="text-[14.5px]">Access</span>
          <span className="t-mono text-[12px] text-muted">read-only</span>
        </div>
      </Card>

      <button
        type="button"
        onClick={signOut}
        className="mt-7 flex h-11 w-full items-center justify-center gap-2 rounded-control border border-edge bg-card text-[14px] font-semibold text-text"
      >
        <LogOut size={16} aria-hidden="true" /> Sign out
      </button>
      {signOutError && (
        <p role="alert" className="t-mono mt-3 text-[12px] text-bad">
          {signOutError}
        </p>
      )}
    </div>
  )
}

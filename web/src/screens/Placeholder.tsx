// SPDX-License-Identifier: AGPL-3.0-or-later
import { Construction } from 'lucide-react'
import { TopBar } from '../components/TopBar'
import { Card } from '../components/Card'
import { Empty } from '../components/Empty'

/** A route whose screen is not built yet. */
export function Placeholder({ title, back }: { title: string; back?: { to: string; label: string } }) {
  return (
    <div className="px-4">
      <TopBar back={back} />
      <h1 className="t-title mt-4">{title}</h1>
      <Card className="mt-5">
        <Empty icon={<Construction size={22} />} title="Not built yet">
          This screen arrives with the next build.
        </Empty>
      </Card>
    </div>
  )
}

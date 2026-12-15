// SPDX-License-Identifier: AGPL-3.0-or-later
import { Archive, Lock } from 'lucide-react'
import type { ImageRow } from '../lib/api'
import { releaseDate } from '../lib/images'

/** The notes under a card: unmaintained (amber), the registry's error (grey). */
export function ImageNotes({ r }: { r: ImageRow }) {
  return (
    <>
      {r.unmaintained && (
        <div className="why why-warn">
          <Archive size={13} className="shrink-0" aria-hidden="true" />
          <span>No release since {releaseDate(r.lastRelease)} — looks unmaintained</span>
        </div>
      )}
      {r.error && (
        <div className="t-mono flex items-center gap-2 border-t border-rule bg-band px-3.5 py-2 text-[11px] text-unknown">
          <Lock size={13} className="shrink-0" aria-hidden="true" />
          <span>{r.error}</span>
        </div>
      )}
    </>
  )
}

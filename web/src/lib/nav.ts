// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * The way back from an object. A screen that links to an object from
 * elsewhere (Attention, Search, another object) passes its own name in the
 * link's state; the object's back link then says that name and goes back in
 * history. Opened any other way (a shared link, a reload), it goes to the
 * object's list instead.
 */
import type { MouseEvent } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'

export interface NavState {
  back?: string
}

export const backState = (label: string): NavState => ({ back: label })

export interface Back {
  to: string
  label: string
  onClick?: (e: MouseEvent) => void
}

export function useBack(fallback: Back): Back {
  const location = useLocation()
  const navigate = useNavigate()
  const label = (location.state as NavState | null)?.back
  const idx = (window.history.state as { idx?: number } | null)?.idx ?? 0
  if (!label || idx === 0) return fallback
  return {
    to: fallback.to,
    label,
    onClick: (e) => {
      e.preventDefault()
      navigate(-1)
    },
  }
}

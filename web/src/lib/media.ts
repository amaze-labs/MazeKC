// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * Layout by size: whether the window is wide enough for the three panes,
 * and how wide one element is (a list draws a table only where it fits).
 */
import { useEffect, useState, useSyncExternalStore, type RefObject } from 'react'

/** The width from which the desktop layout (rail, list, detail) is used. */
export const DESKTOP = '(min-width: 1024px)'

export function useMediaQuery(query: string): boolean {
  return useSyncExternalStore(
    (l) => {
      const m = window.matchMedia(query)
      m.addEventListener('change', l)
      return () => m.removeEventListener('change', l)
    },
    () => window.matchMedia(query).matches,
  )
}

export const useIsDesktop = () => useMediaQuery(DESKTOP)

/** The content width of an element, 0 until it is measured. */
export function useWidth(ref: RefObject<HTMLElement | null>): number {
  const [w, setW] = useState(0)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const ro = new ResizeObserver(([e]) => setW(Math.round(e.contentRect.width)))
    ro.observe(el)
    return () => ro.disconnect()
  }, [ref])
  return w
}

// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * Theme: auto (follow the system), light or dark, remembered in
 * localStorage, applied as `data-theme` on <html> before the first paint.
 * Ported from MazeCD.
 */
import { useSyncExternalStore } from 'react'

export type ThemeChoice = 'auto' | 'light' | 'dark'
export type Theme = 'light' | 'dark'

const KEY = 'kubemaze.theme'
const CHOICES: ThemeChoice[] = ['auto', 'light', 'dark']

export const resolveTheme = (choice: ThemeChoice, systemPrefersDark: boolean): Theme =>
  choice === 'auto' ? (systemPrefersDark ? 'dark' : 'light') : choice

function read(): ThemeChoice {
  try {
    const v = localStorage.getItem(KEY)
    return CHOICES.includes(v as ThemeChoice) ? (v as ThemeChoice) : 'auto'
  } catch {
    return 'auto'
  }
}

let media: MediaQueryList | undefined
let choice: ThemeChoice | undefined
const listeners = new Set<() => void>()

function apply() {
  media ??= window.matchMedia('(prefers-color-scheme: dark)')
  choice ??= read()
  const theme = resolveTheme(choice, media.matches)
  document.documentElement.dataset.theme = theme
  // The browser chrome follows the app, not only the system.
  const ground = getComputedStyle(document.documentElement).getPropertyValue('--color-ground').trim()
  if (ground) for (const m of document.querySelectorAll('meta[name="theme-color"]')) m.setAttribute('content', ground)
  for (const l of listeners) l()
}

/** Called once from main.tsx, before the first render. */
export function initTheme() {
  apply()
  media?.addEventListener('change', apply)
}

export function setTheme(next: ThemeChoice) {
  choice = next
  try {
    localStorage.setItem(KEY, next)
  } catch {
    /* the choice still applies to this session */
  }
  apply()
}

export const useThemeChoice = (): ThemeChoice =>
  useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => choice ?? 'auto',
  )

// SPDX-License-Identifier: AGPL-3.0-or-later
/** Tailwind classes for each state, so every component says a state the same way. */
import type { State } from './api'

/** Soft ground + text colour per state; only `bad` is ever filled. */
export const SOFT: Record<State, string> = {
  ok: 'bg-ok-soft text-ok',
  progress: 'bg-progress-soft text-progress',
  warn: 'bg-warn-soft text-warn',
  bad: 'bg-bad-soft text-bad',
  done: 'bg-unknown-soft text-unknown',
  unknown: 'bg-unknown-soft text-unknown',
}
export const FILLED_BAD = 'bg-bad text-on-status'

/** The text colour of a state, for a dot or an inline word. */
export const TEXT: Record<State, string> = {
  ok: 'text-ok',
  progress: 'text-progress',
  warn: 'text-warn',
  bad: 'text-bad',
  done: 'text-unknown',
  unknown: 'text-unknown',
}
export const DOT: Record<State, string> = {
  ok: 'bg-ok',
  progress: 'bg-progress',
  warn: 'bg-warn',
  bad: 'bg-bad',
  done: 'bg-unknown',
  unknown: 'bg-unknown',
}

/** The left stripe of a row that needs a look. */
export const STRIPE: Partial<Record<State, string>> = { bad: 'bg-bad', warn: 'bg-warn' }

/** The line that says why, under a card: red for the grave state, amber otherwise. */
export const whyClass = (s: State) => (s === 'bad' ? 'why' : 'why why-warn')

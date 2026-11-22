// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * Reading container logs: which level a line says it is (for colour only,
 * never for a state), the kubelet's own notices, filtering, and the text of
 * a download.
 */
import type { LogLine } from './api'

export type Level = 'info' | 'warn' | 'error'

const WORD: Record<string, Level | null> = {
  info: 'info',
  notice: 'info',
  warn: 'warn',
  warning: 'warn',
  err: 'error',
  error: 'error',
  fatal: 'error',
  panic: 'error',
  crit: 'error',
  critical: 'error',
  alert: 'error',
  emerg: 'error',
  debug: null,
  trace: null,
}
const KLOG: Record<string, Level> = { I: 'info', W: 'warn', E: 'error', F: 'error' }

/**
 * The ways a line states its level. Each yields a word (or klog letter) at
 * some index; the leftmost wins, so a later mention ("INFO retrying after
 * ERROR") does not repaint the line. Bare words count only in capitals:
 * "0 errors so far" is prose, not a level.
 */
const PATTERNS: { re: RegExp; word: (m: RegExpExecArray) => string }[] = [
  { re: /^([IWEF])\d{4} \d\d:\d\d:\d\d/g, word: (m) => m[1] },
  { re: /\b(?:level|lvl|severity)"?\s*[=:]\s*"?([A-Za-z]+)/gi, word: (m) => m[1] },
  { re: /\[([A-Za-z]+)\]/g, word: (m) => m[1] },
  { re: /\b(INFO|NOTICE|WARN(?:ING)?|ERR(?:OR)?|FATAL|PANIC|CRIT(?:ICAL)?|DEBUG|TRACE)\b/g, word: (m) => m[1] },
  { re: /^(panic):/g, word: (m) => m[1] },
]

function levelOf(word: string): Level | null | undefined {
  if (word.length === 1) return KLOG[word]
  const w = word.toLowerCase()
  return w in WORD ? WORD[w] : undefined
}

/** The level a log line states, or null when it states none (or debug). */
export function logLevel(text: string): Level | null {
  let best: { at: number; level: Level | null } | null = null
  for (const { re, word } of PATTERNS) {
    re.lastIndex = 0
    for (let m = re.exec(text); m; m = re.exec(text)) {
      if (best && m.index >= best.at) break
      const level = levelOf(word(m))
      if (level !== undefined) {
        best = { at: m.index, level }
        break
      }
      if (m[0] === '') re.lastIndex++
    }
  }
  return best?.level ?? null
}

/**
 * A line with no timestamp did not come from the container: it is the
 * kubelet saying why it cannot serve the logs (an old run already gone, for
 * one). It is shown as a notice, not as a log line.
 */
export const isNotice = (l: LogLine) => l.ts === ''

/** A line as the screen keeps it: a number that keys it for good, and its level, read once. */
export interface SeqLine extends LogLine {
  seq: number
  /** null for a notice or a line that states no level. */
  level: Level | null
}

let lastSeq = 0

/**
 * Numbers lines as they arrive, from the tail or the follow stream: every
 * line gets a higher number than any numbered before it, so a line keeps
 * its key when older ones are dropped from the front.
 */
export function numbered(lines: readonly LogLine[]): SeqLine[] {
  return lines.map((l) => ({ ...l, seq: ++lastSeq, level: isNotice(l) ? null : logLevel(l.text) }))
}

export interface Counts {
  errors: number
  warnings: number
}

/** The error and warning lines; a line's level is read from it unless it was numbered. */
export function levelCounts(lines: readonly (LogLine & { level?: Level | null })[]): Counts {
  let errors = 0
  let warnings = 0
  for (const l of lines) {
    if (isNotice(l)) continue
    const lv = l.level !== undefined ? l.level : logLevel(l.text)
    if (lv === 'error') errors++
    else if (lv === 'warn') warnings++
  }
  return { errors, warnings }
}

/** A followed log: its last lines and their counts. */
export interface Followed {
  lines: SeqLine[]
  counts: Counts
}

export const NOTHING_FOLLOWED: Followed = { lines: [], counts: { errors: 0, warnings: 0 } }

/**
 * `prev` with `add` at the end, keeping the last `keep` lines. The counts
 * follow the lines added and the lines dropped only, never a rescan.
 */
export function appendLines(prev: Followed, add: readonly SeqLine[], keep: number): Followed {
  if (add.length === 0) return prev
  const all = prev.lines.concat(add)
  const drop = Math.max(0, all.length - keep)
  const plus = levelCounts(add)
  const minus = drop ? levelCounts(all.slice(0, drop)) : { errors: 0, warnings: 0 }
  return {
    lines: drop ? all.slice(drop) : all,
    counts: {
      errors: prev.counts.errors + plus.errors - minus.errors,
      warnings: prev.counts.warnings + plus.warnings - minus.warnings,
    },
  }
}

/** The lines containing `q`, ignoring case; all of them for a blank filter. */
export function filterLines<T extends LogLine>(lines: T[], q: string): T[] {
  const needle = q.trim().toLowerCase()
  if (!needle) return lines
  return lines.filter((l) => l.text.toLowerCase().includes(needle))
}

const pad = (n: number, w = 2) => String(n).padStart(w, '0')

/** A kubelet timestamp (nanoseconds, UTC) as local `HH:MM:SS.mmm`; "" when unreadable. */
export function clock(ts: string): string {
  if (!ts) return ''
  // Date reads milliseconds; the kubelet writes nanoseconds.
  const t = Date.parse(ts.replace(/(\.\d{3})\d+/, '$1'))
  if (Number.isNaN(t)) return ''
  const d = new Date(t)
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`
}

/** How long a run lasted: `18s`, `4m 12s`, `2h 5m`; "" when a bound is unknown. */
export function runLength(startedAt: string, finishedAt: string): string {
  const a = Date.parse(startedAt)
  const b = Date.parse(finishedAt)
  if (Number.isNaN(a) || Number.isNaN(b)) return ''
  const s = Math.max(0, Math.round((b - a) / 1000))
  if (s < 60) return `${s}s`
  if (s < 3600) return `${Math.floor(s / 60)}m ${s % 60}s`
  return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`
}

/** The lines as a text file: the kubelet's timestamp, a space, the text. */
export function logsText(lines: readonly LogLine[]): string {
  return lines.map((l) => (l.ts ? `${l.ts} ${l.text}` : l.text)).join('\n') + '\n'
}

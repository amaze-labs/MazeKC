// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * Attention lists one row per cause: the server folds the failing pods (and,
 * under a CronJob, the Jobs) of a listed owner into the owner's row and
 * counts them. This writes those counts.
 */
import type { AttentionItem } from './api'

const plural = (n: number, one: string) => `+${n} ${n === 1 ? one : `${one}s`}`

/**
 * "+3 pods", or "+2 jobs" under a CronJob (their pods go with them: one
 * short token, so it survives the phone's truncated line), or "" when
 * nothing was folded into the row.
 */
export function foldedNote(it: Pick<AttentionItem, 'pods' | 'jobs'>): string {
  if (it.jobs) return plural(it.jobs, 'job')
  if (it.pods) return plural(it.pods, 'pod')
  return ''
}

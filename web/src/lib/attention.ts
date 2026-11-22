// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * Attention lists one row per cause: the server folds the failing pods (and,
 * under a CronJob, the Jobs) of a listed owner into the owner's row and
 * counts them. This writes those counts.
 */
import type { AttentionItem } from './api'

const plural = (n: number, one: string) => `+${n} ${n === 1 ? one : `${one}s`}`

/** "+1 job · +3 pods", or "" when nothing was folded into the row. */
export function foldedNote(it: Pick<AttentionItem, 'pods' | 'jobs'>): string {
  const parts: string[] = []
  if (it.jobs) parts.push(plural(it.jobs, 'job'))
  if (it.pods) parts.push(plural(it.pods, 'pod'))
  return parts.join(' · ')
}

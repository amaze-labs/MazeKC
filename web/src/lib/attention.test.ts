// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { foldedNote } from './attention'

describe('foldedNote', () => {
  it('counts what the server folded into a row, in one short token', () => {
    expect(foldedNote({})).toBe('')
    expect(foldedNote({ pods: 1 })).toBe('+1 pod')
    expect(foldedNote({ pods: 3 })).toBe('+3 pods')
    // Under a CronJob the Jobs carry their pods.
    expect(foldedNote({ jobs: 1, pods: 1 })).toBe('+1 job')
    expect(foldedNote({ jobs: 3, pods: 3 })).toBe('+3 jobs')
  })
})

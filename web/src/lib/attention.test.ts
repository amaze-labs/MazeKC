// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { foldedNote } from './attention'

describe('foldedNote', () => {
  it('counts what the server folded into a row', () => {
    expect(foldedNote({})).toBe('')
    expect(foldedNote({ pods: 1 })).toBe('+1 pod')
    expect(foldedNote({ pods: 3 })).toBe('+3 pods')
    expect(foldedNote({ jobs: 2, pods: 2 })).toBe('+2 jobs · +2 pods')
  })
})

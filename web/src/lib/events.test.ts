// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { reasonTone } from './events'

describe('reasonTone', () => {
  it('reads crashes, kills and evictions as bad', () => {
    for (const r of ['BackOff', 'CrashLoopBackOff', 'BackoffLimitExceeded', 'OOMKilling', 'Evicted', 'Failed']) {
      expect(reasonTone(r), r).toBe('bad')
    }
  })
  it('reads the rest of the warnings as warn', () => {
    for (const r of ['Unhealthy', 'FailedMount', 'FailedScheduling', 'ProbeWarning']) {
      expect(reasonTone(r), r).toBe('warn')
    }
  })
})

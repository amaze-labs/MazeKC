// SPDX-License-Identifier: AGPL-3.0-or-later
import { expect, it } from 'vitest'
import { whyClass } from './tone'

it('paints the why line red only for the grave state', () => {
  expect(whyClass('bad')).toBe('why')
  expect(whyClass('warn')).toBe('why why-warn')
})

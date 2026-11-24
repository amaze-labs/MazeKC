// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { keys } from './queries'

// lib/stream.ts reads these keys by position: their shape is a contract.
describe('keys', () => {
  it('writes the core group as "" in list and detail keys, however it was given', () => {
    expect(keys.list('homelab', 'core', 'v1', 'pods', '')).toEqual(keys.list('homelab', '', 'v1', 'pods', ''))
    expect(keys.detail('homelab', 'core', 'v1', 'pods', 'media', 'p')).toEqual(keys.detail('homelab', '', 'v1', 'pods', 'media', 'p'))
    expect(keys.list('homelab', 'core', 'v1', 'pods', '')[2]).toBe('')
  })
  it('keeps list fields where the stream looks for them', () => {
    expect(keys.list('homelab', 'apps', 'v1', 'deployments', 'media', 'web', 'node-1')).toEqual([
      'list',
      'homelab',
      'apps',
      'v1',
      'deployments',
      'media',
      'web',
      'node-1',
    ])
  })
  it('spells cluster scope "_" in a detail key, at index 5', () => {
    const k = keys.detail('homelab', '', 'v1', 'nodes', '', 'homelab-01')
    expect(k).toEqual(['detail', 'homelab', '', 'v1', 'nodes', '_', 'homelab-01'])
  })
  it('defaults the namespace of overview and kinds to all, and events to warnings everywhere', () => {
    expect(keys.overview('homelab')).toEqual(['overview', 'homelab', ''])
    expect(keys.kinds('homelab')).toEqual(['kinds', 'homelab', ''])
    expect(keys.events()).toEqual(['events', '', 'Warning'])
    expect(keys.search('photo')).toEqual(['search', 'photo'])
  })
})

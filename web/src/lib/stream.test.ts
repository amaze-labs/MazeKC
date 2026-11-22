// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { keys } from './queries'
import { affectedBy, liveLabel } from './stream'

const pods = { cluster: 'homelab', group: '', version: 'v1', resource: 'pods', namespace: 'media' }
const deploys = { cluster: 'homelab', group: 'apps', version: 'v1', resource: 'deployments', namespace: 'media' }
const nodes = { cluster: 'homelab', group: '', version: 'v1', resource: 'nodes', namespace: '' }

describe('affectedBy', () => {
  it('invalidates the cluster overview and kinds on any change in that cluster only', () => {
    expect(affectedBy(keys.overview('homelab'), pods)).toBe(true)
    expect(affectedBy(keys.kinds('homelab'), pods)).toBe(true)
    expect(affectedBy(keys.overview('edge-pi'), pods)).toBe(false)
    expect(affectedBy(keys.clusters(), pods)).toBe(false)
  })
  it('matches a list by group and resource, the core group whichever way it is written', () => {
    expect(affectedBy(keys.list('homelab', '', 'v1', 'pods', ''), pods)).toBe(true)
    expect(affectedBy(keys.list('homelab', 'core', 'v1', 'pods', ''), pods)).toBe(true)
    expect(affectedBy(keys.list('homelab', 'apps', 'v1', 'deployments', ''), pods)).toBe(false)
    expect(affectedBy(keys.list('homelab', 'apps', 'v1', 'deployments', ''), deploys)).toBe(true)
    expect(affectedBy(keys.list('edge-pi', '', 'v1', 'pods', ''), pods)).toBe(false)
  })
  it('matches a namespaced list only for its namespace, an all-namespaces list for any', () => {
    expect(affectedBy(keys.list('homelab', '', 'v1', 'pods', 'media'), pods)).toBe(true)
    expect(affectedBy(keys.list('homelab', '', 'v1', 'pods', 'search'), pods)).toBe(false)
    expect(affectedBy(keys.list('homelab', '', 'v1', 'nodes', ''), nodes)).toBe(true)
  })
  it('refreshes a detail on any change in its namespace (its related objects and events live there)', () => {
    expect(affectedBy(keys.detail('homelab', 'apps', 'v1', 'deployments', 'media', 'photo-ml'), pods)).toBe(true)
    expect(affectedBy(keys.detail('homelab', 'apps', 'v1', 'deployments', 'search', 'x'), pods)).toBe(false)
    expect(affectedBy(keys.detail('homelab', '', 'v1', 'nodes', '_', 'homelab-01'), nodes)).toBe(true)
    expect(affectedBy(keys.detail('homelab', '', 'v1', 'nodes', '_', 'homelab-01'), pods)).toBe(false)
  })
  it('leaves the aggregated screens to the clusters event', () => {
    expect(affectedBy(keys.attention(), pods)).toBe(false)
    expect(affectedBy(keys.search('photo'), pods)).toBe(false)
  })
})

describe('liveLabel', () => {
  const now = new Date('2026-11-22T12:00:00Z')
  it('says live only for an open stream', () => {
    expect(liveLabel('live', now.getTime() - 600_000, now)).toBe('live')
  })
  it('otherwise says what the data is and how old', () => {
    expect(liveLabel('offline', now.getTime() - 180_000, now)).toBe('offline · 3m ago')
    expect(liveLabel('connecting', now.getTime() - 5_000, now)).toBe('connecting · 5s ago')
    expect(liveLabel('offline', 0, now)).toBe('offline')
  })
})

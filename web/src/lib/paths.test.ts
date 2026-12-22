// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { categoryPath, clusterPath, DETAIL_ROUTE, listPath, podsOnNodePath, refPath, routeParams } from './paths'

describe('paths', () => {
  it('writes core for the JSON "" group and _ for cluster scope', () => {
    expect(refPath('homelab', { group: '', version: 'v1', resource: 'pods', namespace: 'media', name: 'photo-ml-0' })).toBe(
      '/c/homelab/r/core/v1/pods/media/photo-ml-0',
    )
    expect(refPath('homelab', { group: '', version: 'v1', resource: 'nodes', name: 'homelab-01' })).toBe(
      '/c/homelab/r/core/v1/nodes/_/homelab-01',
    )
  })
  it('keeps named groups and escapes what needs it', () => {
    expect(listPath('edge pi', 'apps', 'v1', 'deployments')).toBe('/c/edge%20pi/r/apps/v1/deployments')
    expect(listPath('homelab', '', 'v1', 'pods')).toBe('/c/homelab/r/core/v1/pods')
    expect(listPath('homelab', 'core', 'v1', 'pods')).toBe('/c/homelab/r/core/v1/pods')
  })
  it('builds cluster and category paths', () => {
    expect(clusterPath('homelab')).toBe('/c/homelab')
    expect(categoryPath('homelab', 'workloads')).toBe('/c/homelab/k/workloads')
  })
  it('opens the pods of one node, or of none', () => {
    expect(podsOnNodePath('homelab', 'worker-03')).toBe('/c/homelab/r/core/v1/pods?node=worker-03')
    expect(podsOnNodePath('edge pi', '_')).toBe('/c/edge%20pi/r/core/v1/pods?node=_')
  })
  it('reads back what it wrote, colons included', () => {
    const role = { group: 'rbac.authorization.k8s.io', version: 'v1', resource: 'clusterroles', name: 'system:node' }
    expect(routeParams(DETAIL_ROUTE, refPath('homelab', role))).toEqual({ cluster: 'homelab', ...role, ns: '_' })
    expect(routeParams(DETAIL_ROUTE, '/attention')).toBeNull()
  })
})

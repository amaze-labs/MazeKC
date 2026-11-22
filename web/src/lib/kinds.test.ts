// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import type { Kind } from './api'
import { findKind, kindParam, kindPlural, kindShort, refShort, sortKinds } from './kinds'

const k = (group: string, resource: string, kind: string, count: number | null, category: Kind['category'] = 'workloads'): Kind => ({
  group,
  version: 'v1',
  resource,
  kind,
  namespaced: true,
  category,
  count,
  issues: null,
})

describe('kindPlural', () => {
  it('pluralises kind names the English way', () => {
    expect(kindPlural('Pod')).toBe('Pods')
    expect(kindPlural('Ingress')).toBe('Ingresses')
    expect(kindPlural('NetworkPolicy')).toBe('NetworkPolicies')
    expect(kindPlural('Gateway')).toBe('Gateways')
    expect(kindPlural('Endpoints')).toBe('Endpoints')
    expect(kindPlural('ETCDSnapshotFile')).toBe('ETCDSnapshotFiles')
  })
})

describe('kindShort', () => {
  it('uses the short names everyone says for the long kinds', () => {
    expect(kindShort('PersistentVolumeClaim')).toBe('PVCs')
    expect(kindShort('PersistentVolume')).toBe('PVs')
    expect(kindShort('CustomResourceDefinition')).toBe('CRDs')
    expect(kindShort('HorizontalPodAutoscaler')).toBe('HPAs')
    expect(kindShort('Deployment')).toBe('Deployments')
  })
})

describe('sortKinds', () => {
  it('puts triage kinds first in their usual order, then by count, then by name; unknown counts last', () => {
    const kinds = [
      k('', 'configmaps', 'ConfigMap', 17),
      k('batch', 'jobs', 'Job', 4),
      k('apps', 'replicasets', 'ReplicaSet', null),
      k('', 'pods', 'Pod', 17),
      k('policy', 'poddisruptionbudgets', 'PodDisruptionBudget', 2),
      k('autoscaling', 'horizontalpodautoscalers', 'HorizontalPodAutoscaler', 2),
      k('apps', 'deployments', 'Deployment', 9),
      k('example.com', 'widgets', 'Widget', null),
    ]
    expect(sortKinds(kinds).map((x) => x.resource)).toEqual([
      'pods',
      'deployments',
      'jobs',
      'configmaps',
      'horizontalpodautoscalers',
      'poddisruptionbudgets',
      'replicasets',
      'widgets',
    ])
  })
})

describe('kindParam / findKind', () => {
  const kinds = [k('', 'pods', 'Pod', 1), k('apps', 'deployments', 'Deployment', 1), k('example.com', 'widgets', 'Widget', 1)]
  it('names a kind the kubectl way: resource, then .group unless core', () => {
    expect(kindParam(kinds[0])).toBe('pods')
    expect(kindParam(kinds[1])).toBe('deployments.apps')
    expect(kindParam(kinds[2])).toBe('widgets.example.com')
  })
  it('finds a kind back from that name', () => {
    expect(findKind(kinds, 'deployments.apps')).toBe(kinds[1])
    expect(findKind(kinds, 'widgets.example.com')).toBe(kinds[2])
    expect(findKind(kinds, 'pods')).toBe(kinds[0])
    expect(findKind(kinds, 'nope')).toBeUndefined()
    expect(findKind(kinds, null)).toBeUndefined()
  })
})

describe('refShort', () => {
  it('writes owners the kubectl way: rs/…, deploy/…', () => {
    expect(refShort({ kind: 'ReplicaSet', name: 'photo-ml-6c9f' })).toBe('rs/photo-ml-6c9f')
    expect(refShort({ kind: 'Deployment', name: 'photo-ml' })).toBe('deploy/photo-ml')
    expect(refShort({ kind: 'StatefulSet', name: 'pg' })).toBe('sts/pg')
    expect(refShort({ kind: 'CronJob', name: 'feed' })).toBe('cronjob/feed')
    expect(refShort({ kind: 'Widget', name: 'cog' })).toBe('widget/cog')
  })
})

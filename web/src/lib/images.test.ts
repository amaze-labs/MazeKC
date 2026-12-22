// SPDX-License-Identifier: AGPL-3.0-or-later
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { getExcluded, imagePath, noneShown, pickedClusters, pickOf, releaseAge, releaseDate, repoHome, setExcluded, workloadsLabel } from './images'

let store: Map<string, string>
beforeEach(() => {
  store = new Map<string, string>()
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
    removeItem: (k: string) => void store.delete(k),
    clear: () => store.clear(),
  })
})
afterEach(() => {
  setExcluded([])
  vi.unstubAllGlobals()
})

describe('the cluster filter', () => {
  it('remembers the clusters left out, sorted and once each', () => {
    expect(getExcluded()).toEqual([])
    setExcluded(['edge-pi', 'cloud-arm', 'edge-pi'])
    expect(getExcluded()).toEqual(['cloud-arm', 'edge-pi'])
    expect(localStorage.getItem('mazekc.images.off')).toBe('["cloud-arm","edge-pi"]')
    setExcluded([])
    expect(localStorage.getItem('mazekc.images.off')).toBeNull()
  })
  it('ignores what it cannot read', () => {
    localStorage.setItem('mazekc.images.off', '{not json')
    expect(getExcluded()).toEqual([])
    localStorage.setItem('mazekc.images.off', '["homelab", 3]')
    expect(getExcluded()).toEqual(['homelab'])
  })
  it('asks for every cluster when none is left out, else the ones still in, in order', () => {
    const all = ['homelab', 'cloud-arm', 'edge-pi']
    expect(pickedClusters(all, [])).toBeNull()
    expect(pickedClusters(all, ['cloud-arm'])).toEqual(['homelab', 'edge-pi'])
    // A name no longer configured does not narrow anything.
    expect(pickedClusters(all, ['staging'])).toBeNull()
    expect(pickedClusters(all, all)).toEqual([])
  })
})

describe('the pick the server is asked for', () => {
  const clusters = [{ name: 'homelab' }, { name: 'edge-pi' }]
  it('needs no cluster list when none is left out', () => {
    expect(pickOf([], { data: undefined, error: new Error('down') })).toEqual({ picked: null, ready: true, error: null })
  })
  it('waits for the list a pick needs, and says when it cannot come', () => {
    expect(pickOf(['edge-pi'], { data: undefined, error: null })).toMatchObject({ ready: false, error: null })
    const down = new Error('down')
    expect(pickOf(['edge-pi'], { data: undefined, error: down })).toMatchObject({ ready: false, error: down })
  })
  it('goes on with the list it has when a refetch fails', () => {
    expect(pickOf(['edge-pi'], { data: clusters, error: new Error('down') })).toEqual({ picked: ['homelab'], ready: true, error: null })
  })
})

describe('labels', () => {
  it('says why a filter shows nothing', () => {
    expect(noneShown('newer')).toBe('No image has a newer release')
    expect(noneShown('unmaintained')).toBe('No image looks unmaintained')
  })
  it('says the workloads by kind, or as workloads when mixed', () => {
    expect(workloadsLabel({ Deployment: 1 }, 1)).toBe('1 deployment')
    expect(workloadsLabel({ StatefulSet: 2 }, 2)).toBe('2 statefulsets')
    expect(workloadsLabel({ CronJob: 1 }, 1)).toBe('1 cronjob')
    expect(workloadsLabel({ Pod: 3 }, 3)).toBe('3 pods')
    expect(workloadsLabel({ Deployment: 2, StatefulSet: 1 }, 3)).toBe('3 workloads')
  })
  it('says dates and ages the way the server grades them', () => {
    const now = new Date('2026-12-15T12:00:00Z')
    expect(releaseDate('2025-10-02T00:00:00Z')).toBe('2 Oct 2025')
    expect(releaseDate(undefined)).toBe('')
    expect(releaseAge('2026-12-12T00:00:00Z', now)).toBe('3 d')
    expect(releaseAge('2026-10-02T00:00:00Z', now)).toBe('74 d')
    expect(releaseAge('2025-10-02T00:00:00Z', now)).toBe('14 mo')
    expect(releaseAge('2018-03-01T00:00:00Z', now)).toBe('8 yr')
    expect(releaseAge('nonsense', now)).toBe('')
  })
  it('builds the detail route and the repository home', () => {
    expect(imagePath('docker.io/library/postgres')).toBe('/images/detail?repo=docker.io%2Flibrary%2Fpostgres')
    expect(repoHome('docker.io/library/postgres')).toBe('docker.io/library')
    expect(repoHome('quay.io/prometheus/node-exporter')).toBe('quay.io/prometheus')
  })
})

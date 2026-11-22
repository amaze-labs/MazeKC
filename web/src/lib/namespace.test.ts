// SPDX-License-Identifier: AGPL-3.0-or-later
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { getNamespace, setNamespace } from './namespace'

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
afterEach(() => vi.unstubAllGlobals())

describe('namespace', () => {
  it('starts on all namespaces', () => {
    expect(getNamespace('homelab')).toBe('')
  })
  it('remembers the choice per cluster', () => {
    setNamespace('homelab', 'media')
    expect(getNamespace('homelab')).toBe('media')
    expect(getNamespace('edge-pi')).toBe('')
    expect(store.get('mazekc.ns.homelab')).toBe('media')
    setNamespace('homelab', '')
    expect(getNamespace('homelab')).toBe('')
    expect(store.has('mazekc.ns.homelab')).toBe(false)
  })
  it('keeps the choice for the session when storage throws', () => {
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new Error('denied')
      },
      setItem: () => {
        throw new Error('denied')
      },
      removeItem: () => {
        throw new Error('denied')
      },
      clear: () => {},
    })
    setNamespace('cloud-arm', 'search')
    expect(getNamespace('cloud-arm')).toBe('search')
  })
  it('follows the choice when storage reads but will not write (quota full)', () => {
    vi.stubGlobal('localStorage', {
      getItem: () => 'media',
      setItem: () => {
        throw new Error('QuotaExceededError')
      },
      removeItem: () => {},
      clear: () => {},
    })
    setNamespace('photo-ml', 'search')
    expect(getNamespace('photo-ml')).toBe('search')
  })
  it('goes back to storage once a write succeeds again', () => {
    let full = true
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => {
        if (full) throw new Error('QuotaExceededError')
        store.set(k, v)
      },
      removeItem: (k: string) => void store.delete(k),
      clear: () => store.clear(),
    })
    setNamespace('edge-pi', 'media')
    expect(getNamespace('edge-pi')).toBe('media')
    full = false
    setNamespace('edge-pi', 'search')
    store.set('mazekc.ns.edge-pi', 'other-tab')
    expect(getNamespace('edge-pi')).toBe('other-tab')
  })
})

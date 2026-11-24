// SPDX-License-Identifier: AGPL-3.0-or-later
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  ApiError,
  AUTH_HEADER,
  getObject,
  groupOf,
  groupSeg,
  listResources,
  logStreamURL,
  logout,
  network,
  nsSeg,
  revealSecret,
  session,
  setUnauthenticatedHandler,
} from './api'

const fetchMock = vi.fn<typeof fetch>()
const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json', ...headers } })
/** The URL of the n-th fetch. */
const url = (n = 0) => String(fetchMock.mock.calls[n][0])

beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})
afterEach(() => {
  vi.unstubAllGlobals()
  setUnauthenticatedHandler(() => {})
})

describe('URL segments', () => {
  it('spells the core group "core" in a URL and "" in JSON', () => {
    expect(groupSeg('')).toBe('core')
    expect(groupSeg('apps')).toBe('apps')
    expect(groupOf('core')).toBe('')
    expect(groupOf('apps')).toBe('apps')
  })
  it('spells cluster scope "_"', () => {
    expect(nsSeg('')).toBe('_')
    expect(nsSeg(undefined)).toBe('_')
    expect(nsSeg('media')).toBe('media')
  })
})

describe('endpoints', () => {
  it('builds a detail URL with every segment encoded', async () => {
    fetchMock.mockImplementation(async () => json({}))
    await getObject('homelab', { group: 'rbac.authorization.k8s.io', version: 'v1', resource: 'clusterroles', namespace: '', name: 'system:node' })
    expect(url()).toBe('/api/clusters/homelab/r/rbac.authorization.k8s.io/v1/clusterroles/_/system%3Anode')
    await getObject('homelab', { group: '', version: 'v1', resource: 'pods', namespace: 'media', name: 'photo-ml-0' })
    expect(url(1)).toBe('/api/clusters/homelab/r/core/v1/pods/media/photo-ml-0')
  })
  it('puts the list filters in the query, and nothing when there are none', async () => {
    fetchMock.mockImplementation(async () => json({ items: [] }))
    await listResources('homelab', 'core', 'v1', 'pods')
    expect(url()).toBe('/api/clusters/homelab/r/core/v1/pods')
    await listResources('homelab', '', 'v1', 'pods', 'media', undefined, 'crash loop', '_')
    expect(url(1)).toBe('/api/clusters/homelab/r/core/v1/pods?namespace=media&q=crash+loop&node=_')
  })
  it('builds the log stream URL with its tail and an encoded container', () => {
    expect(logStreamURL('edge-pi', 'media', 'photo-ml-0')).toBe('/api/clusters/edge-pi/logs/media/photo-ml-0/stream?tail=0')
    expect(logStreamURL('edge-pi', 'media', 'photo-ml-0', 'side car', 50)).toBe(
      '/api/clusters/edge-pi/logs/media/photo-ml-0/stream?container=side+car&tail=50',
    )
  })
  it('encodes the key of a revealed Secret value', async () => {
    fetchMock.mockImplementation(async () => json({ value: 'x' }))
    await revealSecret('homelab', 'media', 'db', 'a&b=c')
    expect(url()).toBe('/api/clusters/homelab/r/core/v1/secrets/media/db/reveal?key=a%26b%3Dc')
  })
})

describe('request', () => {
  it("ends the session only on the server's own 401", async () => {
    const ended = vi.fn()
    setUnauthenticatedHandler(ended)
    fetchMock.mockResolvedValueOnce(json({ error: 'unauthenticated' }, 401, { [AUTH_HEADER]: 'required' }))
    await expect(getObject('homelab', { group: '', version: 'v1', resource: 'pods', namespace: 'm', name: 'p' })).rejects.toMatchObject({ status: 401 })
    expect(ended).toHaveBeenCalledTimes(1)

    // A 401 without the header (a proxy, say) is just an error.
    fetchMock.mockResolvedValueOnce(json({ error: 'nope' }, 401))
    await expect(getObject('homelab', { group: '', version: 'v1', resource: 'pods', namespace: 'm', name: 'p' })).rejects.toMatchObject({ status: 401, message: 'nope' })
    expect(ended).toHaveBeenCalledTimes(1)
  })
  it("reports the server's error message, or the text it sent", async () => {
    fetchMock.mockResolvedValueOnce(json({ error: 'cluster unreachable' }, 503))
    const err = await getObject('homelab', { group: '', version: 'v1', resource: 'pods', namespace: 'm', name: 'p' }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 503, message: 'cluster unreachable' })
    fetchMock.mockResolvedValueOnce(new Response('bad gateway\n', { status: 502 }))
    await expect(listResources('homelab', '', 'v1', 'pods')).rejects.toMatchObject({ status: 502, message: 'bad gateway' })
  })
  it('resolves a 204 to nothing', async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }))
    await expect(logout()).resolves.toBeUndefined()
    expect(fetchMock.mock.calls[0][1]?.method).toBe('POST')
  })
  it('marks the network down on a failed fetch, not on an abort, and up on the next answer', async () => {
    fetchMock.mockRejectedValueOnce(new DOMException('aborted', 'AbortError'))
    await expect(session()).rejects.toThrow()
    expect(network.down()).toBe(false)
    fetchMock.mockRejectedValueOnce(new TypeError('Failed to fetch'))
    await expect(session()).rejects.toThrow('Failed to fetch')
    expect(network.down()).toBe(true)
    fetchMock.mockResolvedValueOnce(json({ authenticated: true }))
    await expect(session()).resolves.toBe(true)
    expect(network.down()).toBe(false)
  })
  it('reads a 401 on the session check as signed out', async () => {
    fetchMock.mockResolvedValueOnce(json({ error: 'unauthenticated' }, 401, { [AUTH_HEADER]: 'required' }))
    await expect(session()).resolves.toBe(false)
  })
})

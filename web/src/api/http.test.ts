import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from './errors'
import { applySession, buildUrl, clearAccessToken, clientEvents, getAccessToken, refreshSession, request } from './http'
import type { SessionResponse } from './types'

function json(status: number, body: unknown, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json', ...headers },
  })
}

function session(token: string, minutes = 10): SessionResponse {
  return {
    status: 'ok',
    access_token: token,
    expires_at: new Date(Date.now() + minutes * 60_000).toISOString(),
    mfa_enrollment_required: false,
    user: { id: 'u1', username: 'alice' } as SessionResponse['user'],
  }
}

describe('REST client', () => {
  const fetchMock = vi.fn<typeof fetch>()

  beforeEach(() => {
    vi.stubGlobal('fetch', fetchMock)
    fetchMock.mockReset()
    clearAccessToken()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    clearAccessToken()
  })

  it('builds query strings without empty values', () => {
    expect(buildUrl('/api/x', { a: 1, b: undefined, c: '', d: 'z y' })).toBe('/api/x?a=1&d=z+y')
    expect(buildUrl('/api/x')).toBe('/api/x')
  })

  it('sends the bearer token and JSON bodies', async () => {
    applySession(session('tok-1'))
    fetchMock.mockResolvedValueOnce(json(200, { ok: true }))
    await expect(request('/api/thing', { method: 'POST', body: { a: 1 } })).resolves.toEqual({ ok: true })
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/thing')
    const headers = init?.headers as Record<string, string>
    expect(headers.Authorization).toBe('Bearer tok-1')
    expect(headers['Content-Type']).toBe('application/json')
    expect(init?.body).toBe('{"a":1}')
  })

  it('refreshes an expired token once and retries', async () => {
    applySession(session('old'))
    fetchMock
      .mockResolvedValueOnce(json(401, { status: 401, code: 'unauthenticated' }))
      .mockResolvedValueOnce(json(200, session('new')))
      .mockResolvedValueOnce(json(200, { value: 42 }))
    await expect(request('/api/data')).resolves.toEqual({ value: 42 })
    expect(fetchMock.mock.calls[1][0]).toBe('/api/auth/refresh')
    expect((fetchMock.mock.calls[1][1]?.headers as Record<string, string>)['X-Helium-Request']).toBe('1')
    expect((fetchMock.mock.calls[2][1]?.headers as Record<string, string>).Authorization).toBe('Bearer new')
    expect(getAccessToken()).toBe('new')
  })

  it('reports the end of the session when the refresh is refused', async () => {
    applySession(session('old'))
    const ended = vi.fn()
    const off = clientEvents.on('ended', ended)
    fetchMock
      .mockResolvedValueOnce(json(401, { status: 401, code: 'unauthenticated' }))
      .mockResolvedValueOnce(json(401, { status: 401, code: 'session_invalid' }))
    await expect(request('/api/data')).rejects.toMatchObject({ code: 'session_invalid' })
    expect(ended).toHaveBeenCalledWith({ code: 'session_invalid' })
    expect(getAccessToken()).toBeNull()
    off()
  })

  it('parses problem details and Retry-After', async () => {
    fetchMock.mockResolvedValueOnce(json(429, { status: 429, code: 'rate_limited', detail: 'slow down' }, { 'Retry-After': '30' }))
    const err = (await request('/api/auth/login', { method: 'POST', auth: false, body: {} }).catch((e: unknown) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.code).toBe('rate_limited')
    expect(err.retryAfter).toBe(30)
    expect(err.message).toBe('slow down')
  })

  it('maps network failures to network_error', async () => {
    fetchMock.mockRejectedValueOnce(new TypeError('Failed to fetch'))
    await expect(request('/api/x', { auth: false })).rejects.toMatchObject({ code: 'network_error', status: 0 })
  })

  it('returns undefined for 204 responses', async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }))
    await expect(request('/api/x', { method: 'DELETE', auth: false })).resolves.toBeUndefined()
  })

  it('shares one refresh between concurrent callers', async () => {
    fetchMock.mockImplementation(async () => json(200, session('shared')))
    const [a, b] = await Promise.all([refreshSession(), refreshSession()])
    expect(a.access_token).toBe('shared')
    expect(b).toBe(a)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})

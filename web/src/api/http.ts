// REST client: JSON requests with the in-memory access token, transparent
// refresh through the HttpOnly refresh cookie, and session-end detection.
//
// The access token never touches persistent storage. Refreshes are
// serialised across tabs with the Web Locks API because the refresh token is
// rotated on every use and presenting a rotated token revokes the session.

import { Emitter } from '../lib/emitter'
import { ApiError, SESSION_ENDED_CODES, networkError, problemFromResponse } from './errors'
import type { SessionResponse } from './types'

export interface ClientEvents extends Record<string, unknown> {
  /** A new session response (login, refresh, MFA enrollment). */
  session: SessionResponse
  /** A new access token for the same session (forwarded to the WebSocket). */
  token: { token: string; expiresAt: number }
  /** The session ended (revoked, expired, banned); `code` explains why. */
  ended: { code: string }
}

export const clientEvents = new Emitter<ClientEvents>()

const REFRESH_LOCK = 'helium-refresh'
const REFRESH_MARGIN_MS = 60_000
const MIN_REFRESH_DELAY_MS = 5_000

let accessToken: string | null = null
let accessExpiresAt = 0
let refreshTimer: ReturnType<typeof setTimeout> | undefined
let inflightRefresh: Promise<SessionResponse> | null = null

/** Installs a fresh access token and schedules its proactive renewal. */
export function setAccessToken(token: string, expiresAt: string | number): void {
  accessToken = token
  accessExpiresAt = typeof expiresAt === 'number' ? expiresAt : Date.parse(expiresAt)
  clearTimeout(refreshTimer)
  const delay = Math.max(MIN_REFRESH_DELAY_MS, accessExpiresAt - Date.now() - REFRESH_MARGIN_MS)
  refreshTimer = setTimeout(() => {
    refreshSession().catch(() => {
      // refreshSession already reported a definite failure through "ended";
      // transient failures are retried by the next request.
    })
  }, delay)
  clientEvents.emit('token', { token, expiresAt: accessExpiresAt })
}

/** Applies a session response (login, MFA, registration, refresh). */
export function applySession(session: SessionResponse): SessionResponse {
  setAccessToken(session.access_token, session.expires_at)
  clientEvents.emit('session', session)
  return session
}

/** Forgets the access token (logout or session end). */
export function clearAccessToken(): void {
  accessToken = null
  accessExpiresAt = 0
  clearTimeout(refreshTimer)
  refreshTimer = undefined
}

export function getAccessToken(): string | null {
  return accessToken
}

export function getAccessTokenExpiry(): number {
  return accessExpiresAt
}

async function withRefreshLock<T>(fn: () => Promise<T>): Promise<T> {
  const locks = typeof navigator !== 'undefined' ? navigator.locks : undefined
  if (locks?.request) {
    return locks.request(REFRESH_LOCK, { mode: 'exclusive' }, fn) as Promise<T>
  }
  return fn()
}

/**
 * Exchanges the refresh cookie for a new access token. Concurrent callers in
 * the same tab share one request; other tabs wait for the lock.
 */
export function refreshSession(): Promise<SessionResponse> {
  if (inflightRefresh) return inflightRefresh
  inflightRefresh = withRefreshLock(async () => {
    let res: Response
    try {
      res = await fetch('/api/auth/refresh', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'X-Helium-Request': '1', Accept: 'application/json' },
        cache: 'no-store',
      })
    } catch (err) {
      throw networkError(err)
    }
    if (!res.ok) {
      const problem = await problemFromResponse(res)
      if (res.status === 401 || res.status === 403) {
        clearAccessToken()
        clientEvents.emit('ended', { code: problem.code })
      }
      throw problem
    }
    return applySession((await res.json()) as SessionResponse)
  }).finally(() => {
    inflightRefresh = null
  })
  return inflightRefresh
}

/** Signs out this browser session (server revokes it and clears the cookie). */
export async function logout(): Promise<void> {
  try {
    await fetch('/api/auth/logout', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'X-Helium-Request': '1' },
      cache: 'no-store',
    })
  } finally {
    clearAccessToken()
  }
}

export type Body = Record<string, unknown> | unknown[] | FormData | undefined

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'
  body?: Body
  query?: Record<string, string | number | boolean | undefined | null>
  signal?: AbortSignal
  /** Send the bearer token (default true). */
  auth?: boolean
}

export function buildUrl(path: string, query?: RequestOptions['query']): string {
  if (!query) return path
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null || value === '') continue
    params.set(key, String(value))
  }
  const qs = params.toString()
  return qs ? `${path}?${qs}` : path
}

async function send(path: string, opts: RequestOptions): Promise<Response> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  let body: BodyInit | undefined
  if (opts.body instanceof FormData) {
    body = opts.body
  } else if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json'
    body = JSON.stringify(opts.body)
  }
  if (opts.auth !== false && accessToken) headers.Authorization = `Bearer ${accessToken}`
  try {
    return await fetch(buildUrl(path, opts.query), {
      method: opts.method ?? (body ? 'POST' : 'GET'),
      headers,
      body,
      signal: opts.signal,
      credentials: 'same-origin',
      cache: 'no-store',
    })
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err
    throw networkError(err)
  }
}

/**
 * Performs an API request and decodes the JSON response (undefined for 204).
 * An expired access token is refreshed once and the request retried.
 */
export async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const authed = opts.auth !== false
  if (authed && accessToken && accessExpiresAt - Date.now() < 10_000) {
    await refreshSession().catch(() => undefined)
  }
  let res = await send(path, opts)
  if (res.status === 401 && authed) {
    const problem = await problemFromResponse(res.clone())
    if (problem.code === 'unauthenticated') {
      await refreshSession()
      res = await send(path, opts)
    }
  }
  if (!res.ok) {
    const problem = await problemFromResponse(res)
    if (authed && (SESSION_ENDED_CODES.has(problem.code) || (problem.status === 401 && problem.code === 'unauthenticated'))) {
      clearAccessToken()
      clientEvents.emit('ended', { code: problem.code })
    }
    throw problem
  }
  if (res.status === 204 || res.headers.get('Content-Length') === '0') return undefined as T
  const type = res.headers.get('Content-Type') ?? ''
  if (!type.includes('json')) return undefined as T
  return (await res.json()) as T
}

export interface UploadOptions {
  field?: string
  method?: 'POST' | 'PUT'
  onProgress?: (loaded: number, total: number) => void
  signal?: AbortSignal
}

/**
 * Uploads a file as multipart/form-data with progress events (fetch has no
 * upload progress, so this uses XMLHttpRequest).
 */
export async function upload<T>(path: string, file: Blob, name: string, opts: UploadOptions = {}): Promise<T> {
  if (accessToken && accessExpiresAt - Date.now() < 30_000) {
    await refreshSession().catch(() => undefined)
  }
  const attempt = () =>
    new Promise<{ status: number; body: string; contentType: string; retryAfter: string | null }>((resolve, reject) => {
      const xhr = new XMLHttpRequest()
      xhr.open(opts.method ?? 'POST', path)
      xhr.responseType = 'text'
      xhr.withCredentials = false
      xhr.setRequestHeader('Accept', 'application/json')
      if (accessToken) xhr.setRequestHeader('Authorization', `Bearer ${accessToken}`)
      xhr.upload.onprogress = (ev) => {
        if (ev.lengthComputable) opts.onProgress?.(ev.loaded, ev.total)
      }
      xhr.onload = () =>
        resolve({
          status: xhr.status,
          body: xhr.responseText,
          contentType: xhr.getResponseHeader('Content-Type') ?? '',
          retryAfter: xhr.getResponseHeader('Retry-After'),
        })
      xhr.onerror = () => reject(networkError(new Error('upload failed')))
      xhr.onabort = () => reject(new DOMException('upload aborted', 'AbortError'))
      opts.signal?.addEventListener('abort', () => xhr.abort(), { once: true })
      const form = new FormData()
      form.append(opts.field ?? 'file', file, name)
      xhr.send(form)
    })

  let result = await attempt()
  if (result.status === 401) {
    await refreshSession()
    result = await attempt()
  }
  const response = new Response(result.status === 204 ? null : result.body, {
    status: result.status,
    headers: {
      'Content-Type': result.contentType,
      ...(result.retryAfter ? { 'Retry-After': result.retryAfter } : {}),
    },
  })
  if (!response.ok) throw await problemFromResponse(response)
  if (result.status === 204 || !result.body) return undefined as T
  return JSON.parse(result.body) as T
}

export { ApiError }

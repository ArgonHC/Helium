// WebSocket client for /ws (subprotocol helium.v1): authentication with the
// in-memory access token, request/acknowledgement correlation, liveness
// checks and reconnection with exponential backoff.

import { backoffDelay } from '../lib/backoff'
import { Emitter } from '../lib/emitter'
import { ApiError } from './errors'
import type { ClientRequests, ClientRequestType, ServerEvents } from './types'

export const SUBPROTOCOL = 'helium.v1'

export const CloseCode = {
  AuthFailed: 4001,
  AuthTimeout: 4002,
  SessionRevoked: 4003,
  TokenExpired: 4004,
  TooSlow: 4005,
  RateLimited: 4008,
  ProtocolError: 4009,
  Shutdown: 4010,
} as const

export type SocketStatus = 'idle' | 'connecting' | 'ready' | 'reconnecting' | 'stopped'

export interface SocketEvents extends ServerEvents {
  status: SocketStatus
  /** Emitted for every close with the code and the delay until the next attempt (-1: none). */
  disconnected: { code: number; reason: string; retryInMs: number }
  [key: string]: unknown
}

interface Pending {
  resolve: (value: unknown) => void
  reject: (err: unknown) => void
  timer: ReturnType<typeof setTimeout>
}

export interface SocketOptions {
  /** Returns the current access token, or null when signed out. */
  getToken: () => string | null
  /** Refreshes the session; resolves with the new access token. */
  refreshToken: () => Promise<string>
  /** Called when the server ends the session (revoked, refresh impossible). */
  onSessionEnded: (code: string) => void
  url?: string
  WebSocketImpl?: typeof WebSocket
  requestTimeoutMs?: number
  readyTimeoutMs?: number
  pingIntervalMs?: number
}

type Frame = { t: string; id?: string; d?: unknown; seq?: number }

export class RealtimeSocket {
  readonly events = new Emitter<SocketEvents>()
  private ws: WebSocket | null = null
  private status: SocketStatus = 'idle'
  private attempt = 0
  private nextId = 1
  private pending = new Map<string, Pending>()
  private reconnectTimer: ReturnType<typeof setTimeout> | undefined
  private readyTimer: ReturnType<typeof setTimeout> | undefined
  private pingTimer: ReturnType<typeof setInterval> | undefined
  private lastSeq = 0
  private readonly opts: Required<Omit<SocketOptions, 'url' | 'WebSocketImpl'>> & {
    url: string
    WebSocketImpl: typeof WebSocket
  }
  private detachWindow: (() => void) | null = null

  constructor(opts: SocketOptions) {
    this.opts = {
      requestTimeoutMs: 15_000,
      readyTimeoutMs: 15_000,
      pingIntervalMs: 30_000,
      ...opts,
      url: opts.url ?? defaultUrl(),
      WebSocketImpl: opts.WebSocketImpl ?? WebSocket,
    }
  }

  get state(): SocketStatus {
    return this.status
  }

  get sequence(): number {
    return this.lastSeq
  }

  /** Opens the connection (no-op if already running). */
  start(): void {
    if (this.status !== 'idle' && this.status !== 'stopped') return
    this.attachWindowListeners()
    this.attempt = 0
    this.open()
  }

  /** Closes the connection and stops reconnecting. */
  stop(): void {
    clearTimeout(this.reconnectTimer)
    this.detachWindow?.()
    this.detachWindow = null
    const ws = this.ws
    this.ws = null
    this.teardown(new ApiError({ status: 0, code: 'disconnected', detail: 'connection closed' }))
    if (ws && ws.readyState <= 1) ws.close(1000, 'client stop')
    this.setStatus('stopped')
  }

  /** Sends a request and resolves with the server's acknowledgement payload. */
  request<K extends ClientRequestType>(
    type: K,
    ...args: ClientRequests[K]['req'] extends undefined ? [data?: undefined, timeoutMs?: number] : [data: ClientRequests[K]['req'], timeoutMs?: number]
  ): Promise<ClientRequests[K]['res']> {
    const [data, timeoutMs] = args
    const ws = this.ws
    if (!ws || this.status !== 'ready') {
      return Promise.reject(new ApiError({ status: 0, code: 'not_connected', detail: 'not connected' }))
    }
    const id = String(this.nextId++)
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id)
        reject(new ApiError({ status: 0, code: 'timeout', detail: `${type} timed out` }))
      }, timeoutMs ?? this.opts.requestTimeoutMs)
      this.pending.set(id, { resolve: resolve as (v: unknown) => void, reject, timer })
      ws.send(JSON.stringify(data === undefined ? { t: type, id } : { t: type, id, d: data }))
    })
  }

  /** Sends a frame without waiting for an answer. Returns false if offline. */
  send<K extends ClientRequestType>(type: K, data?: ClientRequests[K]['req']): boolean {
    if (!this.ws || this.status !== 'ready') return false
    this.ws.send(JSON.stringify(data === undefined ? { t: type } : { t: type, d: data }))
    return true
  }

  /** Renews the token of the live connection (after an HTTP refresh). */
  updateToken(token: string): void {
    if (this.status !== 'ready') return
    this.request('auth.refresh', { token }).catch((err: unknown) => {
      console.warn('auth.refresh failed', err)
    })
  }

  /** Reconnects now if the client is waiting for a retry. */
  reconnectNow(): void {
    if (this.status !== 'reconnecting') return
    clearTimeout(this.reconnectTimer)
    this.open()
  }

  private setStatus(status: SocketStatus): void {
    if (this.status === status) return
    this.status = status
    this.events.emit('status', status)
  }

  private open(): void {
    const token = this.opts.getToken()
    if (!token) {
      this.opts.refreshToken().then(
        () => this.open(),
        (err: unknown) => this.handleRefreshFailure(err),
      )
      return
    }
    this.setStatus(this.attempt === 0 ? 'connecting' : 'reconnecting')
    let ws: WebSocket
    try {
      ws = new this.opts.WebSocketImpl(this.opts.url, SUBPROTOCOL)
    } catch (err) {
      console.error('websocket construction failed', err)
      this.scheduleReconnect(1006, 'construct failed')
      return
    }
    this.ws = ws
    ws.onopen = () => {
      if (this.ws !== ws) return
      const current = this.opts.getToken() ?? token
      ws.send(JSON.stringify({ t: 'auth', d: { token: current } }))
      this.readyTimer = setTimeout(() => {
        if (this.ws === ws && this.status !== 'ready') ws.close(4000, 'ready timeout')
      }, this.opts.readyTimeoutMs)
    }
    ws.onmessage = (ev: MessageEvent) => {
      if (this.ws !== ws || typeof ev.data !== 'string') return
      let frame: Frame
      try {
        frame = JSON.parse(ev.data) as Frame
      } catch {
        return
      }
      this.handleFrame(frame)
    }
    ws.onclose = (ev: CloseEvent) => {
      if (this.ws !== ws) return
      this.ws = null
      this.handleClose(ev.code, ev.reason)
    }
    ws.onerror = () => {
      // A close event always follows; reconnection is handled there.
    }
  }

  private handleFrame(frame: Frame): void {
    if (typeof frame.seq === 'number') this.lastSeq = frame.seq
    if (frame.t === 'ack' || frame.t === 'error') {
      if (!frame.id) {
        if (frame.t === 'error') console.warn('server error', frame.d)
        return
      }
      const p = this.pending.get(frame.id)
      if (!p) return
      this.pending.delete(frame.id)
      clearTimeout(p.timer)
      if (frame.t === 'ack') {
        p.resolve(frame.d)
      } else {
        const d = (frame.d ?? {}) as { code?: string; message?: string; retry_after?: number }
        p.reject(new ApiError({ status: 0, code: d.code ?? 'error', detail: d.message, retry_after: d.retry_after }))
      }
      return
    }
    if (frame.t === 'ready') {
      clearTimeout(this.readyTimer)
      this.attempt = 0
      this.startPing()
      this.setStatus('ready')
    }
    this.events.emit(frame.t, frame.d as never)
  }

  private startPing(): void {
    clearInterval(this.pingTimer)
    this.pingTimer = setInterval(() => {
      const ws = this.ws
      if (!ws || this.status !== 'ready') return
      this.request('ping', undefined, 10_000).catch(() => {
        if (this.ws === ws) ws.close(4000, 'ping timeout')
      })
    }, this.opts.pingIntervalMs)
  }

  private teardown(err: unknown): void {
    clearTimeout(this.readyTimer)
    clearInterval(this.pingTimer)
    for (const p of this.pending.values()) {
      clearTimeout(p.timer)
      p.reject(err)
    }
    this.pending.clear()
  }

  private handleClose(code: number, reason: string): void {
    this.teardown(new ApiError({ status: 0, code: 'disconnected', detail: reason || 'connection closed' }))
    if (this.status === 'stopped') return
    switch (code) {
      case CloseCode.SessionRevoked:
        this.events.emit('disconnected', { code, reason, retryInMs: -1 })
        this.setStatus('stopped')
        this.opts.onSessionEnded('session_invalid')
        return
      case CloseCode.AuthFailed:
      case CloseCode.TokenExpired:
        this.setStatus('reconnecting')
        this.events.emit('disconnected', { code, reason, retryInMs: 0 })
        this.opts.refreshToken().then(
          () => {
            if (this.status === 'stopped') return
            this.attempt++
            this.open()
          },
          (err: unknown) => this.handleRefreshFailure(err),
        )
        return
      default:
        this.scheduleReconnect(code, reason)
    }
  }

  private handleRefreshFailure(err: unknown): void {
    if (this.status === 'stopped') return
    if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
      this.events.emit('disconnected', { code: CloseCode.AuthFailed, reason: err.code, retryInMs: -1 })
      this.setStatus('stopped')
      this.opts.onSessionEnded(err.code)
      return
    }
    this.scheduleReconnect(1006, 'refresh failed')
  }

  private scheduleReconnect(code: number, reason: string): void {
    const min = code === CloseCode.RateLimited ? 10_000 : code === CloseCode.Shutdown ? 1_000 : 250
    const delay = backoffDelay(this.attempt, { base: 1_000, max: 30_000, min })
    this.attempt++
    this.setStatus('reconnecting')
    this.events.emit('disconnected', { code, reason, retryInMs: delay })
    clearTimeout(this.reconnectTimer)
    this.reconnectTimer = setTimeout(() => this.open(), delay)
  }

  private attachWindowListeners(): void {
    if (typeof window === 'undefined' || this.detachWindow) return
    const online = () => this.reconnectNow()
    const visible = () => {
      if (document.visibilityState === 'visible') this.reconnectNow()
    }
    window.addEventListener('online', online)
    document.addEventListener('visibilitychange', visible)
    this.detachWindow = () => {
      window.removeEventListener('online', online)
      document.removeEventListener('visibilitychange', visible)
    }
  }
}

function defaultUrl(): string {
  if (typeof location === 'undefined') return 'ws://localhost/ws'
  const scheme = location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${scheme}//${location.host}/ws`
}

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from './errors'
import { CloseCode, RealtimeSocket, SUBPROTOCOL } from './ws'

class MockSocket {
  static instances: MockSocket[] = []
  readyState = 0
  sent: unknown[] = []
  onopen: (() => void) | null = null
  onmessage: ((ev: { data: string }) => void) | null = null
  onclose: ((ev: { code: number; reason: string }) => void) | null = null
  onerror: (() => void) | null = null
  readonly url: string
  readonly protocol: string

  constructor(url: string, protocol: string) {
    this.url = url
    this.protocol = protocol
    MockSocket.instances.push(this)
  }

  send(data: string) {
    this.sent.push(JSON.parse(data))
  }

  close(code = 1000, reason = '') {
    this.readyState = 3
    this.onclose?.({ code, reason })
  }

  open() {
    this.readyState = 1
    this.onopen?.()
  }

  receive(frame: unknown) {
    this.onmessage?.({ data: JSON.stringify(frame) })
  }

  serverClose(code: number, reason = '') {
    this.readyState = 3
    this.onclose?.({ code, reason })
  }
}

const last = () => MockSocket.instances[MockSocket.instances.length - 1]

function make(overrides: Partial<ConstructorParameters<typeof RealtimeSocket>[0]> = {}) {
  let token = 'tok-1'
  const refreshToken = vi.fn(async () => {
    token = `tok-${Number(token.split('-')[1]) + 1}`
    return token
  })
  const onSessionEnded = vi.fn()
  const socket = new RealtimeSocket({
    getToken: () => token,
    refreshToken,
    onSessionEnded,
    url: 'wss://example/ws',
    WebSocketImpl: MockSocket as unknown as typeof WebSocket,
    ...overrides,
  })
  return { socket, refreshToken, onSessionEnded }
}

async function connect(socket: RealtimeSocket) {
  socket.start()
  last().open()
  last().receive({ t: 'ready', d: { user_id: 'u1' }, seq: 1 })
  await Promise.resolve()
}

describe('RealtimeSocket', () => {
  beforeEach(() => {
    MockSocket.instances = []
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('authenticates with the first frame and becomes ready', async () => {
    const { socket } = make()
    const statuses: string[] = []
    socket.events.on('status', (s) => statuses.push(s))
    const ready = vi.fn()
    socket.events.on('ready', ready)
    await connect(socket)
    expect(last().protocol).toBe(SUBPROTOCOL)
    expect(last().sent[0]).toEqual({ t: 'auth', d: { token: 'tok-1' } })
    expect(ready).toHaveBeenCalledWith({ user_id: 'u1' })
    expect(statuses).toEqual(['connecting', 'ready'])
    expect(socket.sequence).toBe(1)
    socket.stop()
  })

  it('correlates requests with acks and errors', async () => {
    const { socket } = make()
    await connect(socket)
    const p = socket.request('voice.join', { channel_id: 'c1' })
    const frame = last().sent[1] as { t: string; id: string; d: unknown }
    expect(frame).toMatchObject({ t: 'voice.join', d: { channel_id: 'c1' } })
    last().receive({ t: 'ack', id: frame.id, d: { channel_id: 'c1' } })
    await expect(p).resolves.toEqual({ channel_id: 'c1' })

    const q = socket.request('voice.join', { channel_id: 'c2', password: 'x' })
    const f2 = last().sent[2] as { id: string }
    last().receive({ t: 'error', id: f2.id, d: { code: 'wrong_password', message: 'nope' } })
    await expect(q).rejects.toMatchObject({ code: 'wrong_password' })
    socket.stop()
  })

  it('times out unanswered requests', async () => {
    const { socket } = make()
    await connect(socket)
    const p = socket.request('ping', undefined, 1000)
    vi.advanceTimersByTime(1001)
    await expect(p).rejects.toBeInstanceOf(ApiError)
    socket.stop()
  })

  it('rejects requests while disconnected', async () => {
    const { socket } = make()
    await expect(socket.request('ping')).rejects.toMatchObject({ code: 'not_connected' })
  })

  it('refreshes the token and reconnects after 4004', async () => {
    const { socket, refreshToken } = make()
    await connect(socket)
    last().serverClose(CloseCode.TokenExpired, 'token expired')
    await vi.waitFor(() => expect(MockSocket.instances.length).toBe(2))
    expect(refreshToken).toHaveBeenCalledTimes(1)
    last().open()
    expect(last().sent[0]).toEqual({ t: 'auth', d: { token: 'tok-2' } })
    socket.stop()
  })

  it('ends the session on 4003 without reconnecting', async () => {
    const { socket, onSessionEnded } = make()
    await connect(socket)
    last().serverClose(CloseCode.SessionRevoked, 'revoked')
    expect(onSessionEnded).toHaveBeenCalledWith('session_invalid')
    vi.advanceTimersByTime(60_000)
    expect(MockSocket.instances.length).toBe(1)
    expect(socket.state).toBe('stopped')
  })

  it('reconnects with backoff after a network drop and fails pending requests', async () => {
    const { socket } = make()
    await connect(socket)
    const p = socket.request('ping')
    const delays: number[] = []
    socket.events.on('disconnected', (d) => delays.push(d.retryInMs))
    last().serverClose(1006)
    await expect(p).rejects.toMatchObject({ code: 'disconnected' })
    expect(socket.state).toBe('reconnecting')
    vi.advanceTimersByTime(delays[0])
    expect(MockSocket.instances.length).toBe(2)
    socket.stop()
  })

  it('waits longer after a rate-limit close', async () => {
    const { socket } = make()
    await connect(socket)
    const delays: number[] = []
    socket.events.on('disconnected', (d) => delays.push(d.retryInMs))
    last().serverClose(CloseCode.RateLimited)
    expect(delays[0]).toBeGreaterThanOrEqual(10_000)
    socket.stop()
  })

  it('closes when ready does not arrive in time', async () => {
    const { socket } = make({ readyTimeoutMs: 500 })
    socket.start()
    last().open()
    vi.advanceTimersByTime(501)
    expect(socket.state).toBe('reconnecting')
    socket.stop()
  })

  it('forwards renewed tokens with auth.refresh', async () => {
    const { socket } = make()
    await connect(socket)
    socket.updateToken('tok-9')
    expect(last().sent[1]).toMatchObject({ t: 'auth.refresh', d: { token: 'tok-9' } })
    socket.stop()
  })
})

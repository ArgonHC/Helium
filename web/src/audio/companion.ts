// Optional local companion for global push-to-talk hotkeys. Browsers cannot
// capture keys while another application is focused, so a small native
// helper can forward them over a loopback WebSocket (docs/architecture.md, 7).
//
// Protocol (subprotocol "helium-companion.v1", ws://127.0.0.1:47321):
//   client → {"t":"hello","token":"<pairing token>"}
//   server → {"t":"ok"}              (or close 4001 for a wrong token; the
//                                     companion also checks the Origin header)
//   server → {"t":"ptt","active":true|false}
//   server → {"t":"action","action":"toggle_mute"|"toggle_deafen"}

import { Emitter } from '../lib/emitter'

export const COMPANION_URL = 'ws://127.0.0.1:47321'
export const COMPANION_PROTOCOL = 'helium-companion.v1'
const RETRY_MS = 5000

export type CompanionStatus = 'disabled' | 'connecting' | 'connected' | 'unauthorized' | 'unavailable'

export interface CompanionEvents extends Record<string, unknown> {
  status: CompanionStatus
  ptt: boolean
  action: 'toggle_mute' | 'toggle_deafen'
}

export class CompanionClient {
  readonly events = new Emitter<CompanionEvents>()
  private ws: WebSocket | null = null
  private token = ''
  private enabled = false
  private retry: ReturnType<typeof setTimeout> | undefined
  private status: CompanionStatus = 'disabled'

  get state(): CompanionStatus {
    return this.status
  }

  configure(enabled: boolean, token: string): void {
    const changed = enabled !== this.enabled || token !== this.token
    this.enabled = enabled && token.length > 0
    this.token = token
    if (!changed) return
    this.close()
    if (this.enabled) this.connect()
    else this.setStatus('disabled')
  }

  dispose(): void {
    this.enabled = false
    this.close()
    this.setStatus('disabled')
  }

  private setStatus(s: CompanionStatus): void {
    if (s === this.status) return
    this.status = s
    this.events.emit('status', s)
  }

  private close(): void {
    clearTimeout(this.retry)
    const ws = this.ws
    this.ws = null
    if (ws && ws.readyState <= 1) ws.close(1000)
    this.events.emit('ptt', false)
  }

  private connect(): void {
    this.setStatus('connecting')
    let ws: WebSocket
    try {
      ws = new WebSocket(COMPANION_URL, COMPANION_PROTOCOL)
    } catch {
      this.setStatus('unavailable')
      this.scheduleRetry()
      return
    }
    this.ws = ws
    ws.onopen = () => ws.send(JSON.stringify({ t: 'hello', token: this.token }))
    ws.onmessage = (ev: MessageEvent) => {
      if (this.ws !== ws || typeof ev.data !== 'string') return
      let msg: { t?: string; active?: unknown; action?: unknown }
      try {
        msg = JSON.parse(ev.data) as typeof msg
      } catch {
        return
      }
      if (msg.t === 'ok') this.setStatus('connected')
      else if (msg.t === 'ptt' && this.status === 'connected') this.events.emit('ptt', msg.active === true)
      else if (msg.t === 'action' && this.status === 'connected') {
        if (msg.action === 'toggle_mute' || msg.action === 'toggle_deafen') this.events.emit('action', msg.action)
      }
    }
    ws.onclose = (ev: CloseEvent) => {
      if (this.ws !== ws) return
      this.ws = null
      this.events.emit('ptt', false)
      if (ev.code === 4001) {
        this.setStatus('unauthorized')
        return
      }
      this.setStatus('unavailable')
      this.scheduleRetry()
    }
  }

  private scheduleRetry(): void {
    if (!this.enabled) return
    clearTimeout(this.retry)
    this.retry = setTimeout(() => {
      if (this.enabled && !this.ws) this.connect()
    }, RETRY_MS)
  }
}

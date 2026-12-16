// Main-thread side of end-to-end encrypted voice channels (architecture 5.5).
//
// Every member creates an ephemeral ECDH key pair per join and announces its
// public key with a "hello" through the server relay. The key holder (the
// longest-present member) generates a random media key, wraps it for every
// member and sends it through the relay, which only sees ciphertext. The
// holder rotates the key whenever membership changes and every 10 minutes.

import { Emitter } from '../../lib/emitter'
import type { MediaKind } from './frame'
import {
  deriveWrappingKey,
  generateIdentity,
  importPublicKey,
  randomMediaKey,
  safetyCode,
  unwrapMediaKey,
  wrapMediaKey,
  type Identity,
  type WrappedKey,
} from './keys'

export type E2EEMode = 'script' | 'legacy'
export type E2EEStatus = 'starting' | 'waiting' | 'active' | 'failed'

export const ROTATE_INTERVAL_MS = 10 * 60_000
/** Delay before senders switch to a new key, so receivers already have it. */
export const SWITCH_DELAY_MS = 1000
const ROTATE_DEBOUNCE_MS = 250

type LegacySender = RTCRtpSender & { createEncodedStreams?: () => { readable: ReadableStream; writable: WritableStream } }
type LegacyReceiver = RTCRtpReceiver & { createEncodedStreams?: () => { readable: ReadableStream; writable: WritableStream } }

/** Which Encoded Transform API the browser offers (null: E2EE impossible). */
export function e2eeSupport(): E2EEMode | null {
  if (typeof window === 'undefined') return null
  if ('RTCRtpScriptTransform' in window) return 'script'
  if (typeof RTCRtpSender !== 'undefined' && 'createEncodedStreams' in RTCRtpSender.prototype) return 'legacy'
  return null
}

/** PeerConnection configuration needed for the legacy (Chromium) API. */
export function e2eePcConfig(mode: E2EEMode | null): Record<string, unknown> {
  return mode === 'legacy' ? { encodedInsertableStreams: true } : {}
}

export interface Member {
  userId: string
  joinedAt: string
}

type RelayMessage =
  | { v: 1; type: 'hello'; pub: string; reply?: boolean }
  | ({ v: 1; type: 'key' } & WrappedKey)

export interface E2EEEvents extends Record<string, unknown> {
  status: E2EEStatus
  safetyCode: string | null
}

export interface E2EEOptions {
  channelId: string
  selfId: string
  /** Sends an opaque relay message to one member or (without `to`) the room. */
  send: (data: RelayMessage, to?: string) => void
  /** Current members of the voice channel, including this user. */
  members: () => Member[]
}

interface Peer {
  raw: string
  key: CryptoKey
  wrapping?: CryptoKey
}

export class E2EESession {
  readonly events = new Emitter<E2EEEvents>()
  readonly mode: E2EEMode
  private readonly opts: E2EEOptions
  private worker: Worker
  private identity: Identity | null = null
  private peers = new Map<string, Peer>()
  private currentIndex = -1
  private holderKey: { index: number; raw: Uint8Array<ArrayBuffer> } | null = null
  private pendingKeys = new Map<string, WrappedKey>()
  private rotateTimer: ReturnType<typeof setTimeout> | undefined
  private intervalTimer: ReturnType<typeof setInterval> | undefined
  private switchTimer: ReturnType<typeof setTimeout> | undefined
  private lastHolder: string | null = null
  private status: E2EEStatus = 'starting'
  private code: string | null = null
  private disposed = false

  constructor(opts: E2EEOptions) {
    const mode = e2eeSupport()
    if (!mode) throw new Error('end-to-end encryption is not supported by this browser')
    this.mode = mode
    this.opts = opts
    this.worker = new Worker(new URL('./e2ee.worker.ts', import.meta.url), { type: 'module', name: 'helium-e2ee' })
    this.worker.onmessage = (ev: MessageEvent<{ type: string; reason?: string }>) => {
      if (ev.data.type === 'error' && ev.data.reason === 'no_key' && this.status === 'active') {
        console.warn('e2ee: frame with unknown key')
      }
    }
  }

  get state(): E2EEStatus {
    return this.status
  }

  get safety(): string | null {
    return this.code
  }

  /** Creates the identity and announces it to the room. */
  async start(): Promise<void> {
    this.identity = await generateIdentity()
    if (this.disposed) return
    this.setStatus('waiting')
    this.opts.send({ v: 1, type: 'hello', pub: this.identity.publicRaw })
    this.intervalTimer = setInterval(() => {
      if (this.isHolder()) this.scheduleRotate(0)
    }, ROTATE_INTERVAL_MS)
    await this.updateSafetyCode()
    this.membersChanged()
  }

  dispose(): void {
    this.disposed = true
    clearTimeout(this.rotateTimer)
    clearTimeout(this.switchTimer)
    clearInterval(this.intervalTimer)
    this.worker.postMessage({ type: 'reset' })
    this.worker.terminate()
    this.events.clear()
  }

  attachSender(sender: RTCRtpSender, kind: MediaKind): void {
    this.attach(sender as LegacySender, 'encrypt', kind)
  }

  attachReceiver(receiver: RTCRtpReceiver, kind: MediaKind): void {
    this.attach(receiver as LegacyReceiver, 'decrypt', kind)
  }

  private attach(target: LegacySender | LegacyReceiver, operation: 'encrypt' | 'decrypt', kind: MediaKind): void {
    if (this.mode === 'script') {
      target.transform = new RTCRtpScriptTransform(this.worker, { operation, kind })
      return
    }
    const streams = target.createEncodedStreams?.()
    if (!streams) throw new Error('insertable streams unavailable')
    this.worker.postMessage({ type: 'stream', readable: streams.readable, writable: streams.writable, operation, kind }, [
      streams.readable as unknown as Transferable,
      streams.writable as unknown as Transferable,
    ])
  }

  /** Handles an e2ee.relay message from another member. */
  async handleRelay(from: string, data: unknown): Promise<void> {
    if (this.disposed || from === this.opts.selfId || !data || typeof data !== 'object') return
    const msg = data as RelayMessage
    if (msg.v !== 1) return
    if (msg.type === 'hello' && typeof msg.pub === 'string') {
      await this.addPeer(from, msg.pub)
      if (!msg.reply && this.identity) {
        this.opts.send({ v: 1, type: 'hello', pub: this.identity.publicRaw, reply: true }, from)
      }
      if (this.isHolder()) this.scheduleRotate(ROTATE_DEBOUNCE_MS)
      const pending = this.pendingKeys.get(from)
      if (pending) await this.acceptKey(from, pending)
      return
    }
    if (msg.type === 'key' && typeof msg.index === 'number' && typeof msg.iv === 'string' && typeof msg.ct === 'string') {
      const wrapped: WrappedKey = { index: msg.index & 0xff, iv: msg.iv, ct: msg.ct }
      if (from !== this.holder() || !this.peers.has(from)) {
        // Keep it: the membership view or the hello may still be on its way.
        this.pendingKeys.set(from, wrapped)
        return
      }
      await this.acceptKey(from, wrapped)
    }
  }

  /** Call when members join or leave the channel. */
  membersChanged(): void {
    if (this.disposed || !this.identity) return
    const present = new Set(this.opts.members().map((m) => m.userId))
    let removed = false
    for (const id of [...this.peers.keys()]) {
      if (!present.has(id)) {
        this.peers.delete(id)
        this.pendingKeys.delete(id)
        removed = true
      }
    }
    const holder = this.holder()
    const holderChanged = holder !== this.lastHolder
    this.lastHolder = holder
    if (holder === this.opts.selfId) {
      if (removed || holderChanged || !this.holderKey) this.scheduleRotate(holderChanged ? 0 : ROTATE_DEBOUNCE_MS)
    } else if (holder) {
      const pending = this.pendingKeys.get(holder)
      if (pending && this.peers.has(holder)) void this.acceptKey(holder, pending)
    }
    void this.updateSafetyCode()
  }

  private holder(): string | null {
    const members = [...this.opts.members()]
    if (members.length === 0) return null
    members.sort((a, b) => (a.joinedAt === b.joinedAt ? a.userId.localeCompare(b.userId) : a.joinedAt.localeCompare(b.joinedAt)))
    return members[0].userId
  }

  private isHolder(): boolean {
    return this.holder() === this.opts.selfId
  }

  private async addPeer(userId: string, raw: string): Promise<void> {
    const existing = this.peers.get(userId)
    if (existing?.raw === raw) return
    let key: CryptoKey
    try {
      key = await importPublicKey(raw)
    } catch {
      return
    }
    this.peers.set(userId, { raw, key })
    await this.updateSafetyCode()
  }

  private async wrappingKey(userId: string): Promise<CryptoKey | null> {
    const peer = this.peers.get(userId)
    if (!peer || !this.identity) return null
    peer.wrapping ??= await deriveWrappingKey(this.identity.privateKey, peer.key, this.opts.channelId, this.opts.selfId, userId)
    return peer.wrapping
  }

  private scheduleRotate(delay: number): void {
    clearTimeout(this.rotateTimer)
    this.rotateTimer = setTimeout(() => {
      void this.rotate()
    }, delay)
  }

  private async rotate(): Promise<void> {
    if (this.disposed || !this.isHolder()) return
    const index = (this.currentIndex + 1) & 0xff
    const raw = randomMediaKey()
    this.holderKey = { index, raw }
    const present = new Set(this.opts.members().map((m) => m.userId))
    for (const userId of this.peers.keys()) {
      if (!present.has(userId)) continue
      const wk = await this.wrappingKey(userId)
      if (!wk) continue
      const wrapped = await wrapMediaKey(wk, index, raw)
      this.opts.send({ v: 1, type: 'key', ...wrapped }, userId)
    }
    this.install(index, raw)
  }

  private async acceptKey(from: string, wrapped: WrappedKey): Promise<void> {
    this.pendingKeys.delete(from)
    const wk = await this.wrappingKey(from)
    if (!wk) return
    let raw: Uint8Array<ArrayBuffer>
    try {
      raw = await unwrapMediaKey(wk, wrapped)
    } catch {
      console.warn('e2ee: could not unwrap media key')
      return
    }
    this.install(wrapped.index, raw)
  }

  private install(index: number, raw: Uint8Array<ArrayBuffer>): void {
    if (this.disposed) return
    this.currentIndex = index
    const copy = raw.slice().buffer
    this.worker.postMessage({ type: 'setKey', index, raw: copy }, [copy])
    clearTimeout(this.switchTimer)
    const first = this.status !== 'active'
    this.switchTimer = setTimeout(
      () => {
        this.worker.postMessage({ type: 'setSendIndex', index })
        this.setStatus('active')
      },
      first ? 0 : SWITCH_DELAY_MS,
    )
  }

  private async updateSafetyCode(): Promise<void> {
    if (!this.identity) return
    const members = [{ userId: this.opts.selfId, publicRaw: this.identity.publicRaw }]
    for (const [userId, peer] of this.peers) members.push({ userId, publicRaw: peer.raw })
    const code = await safetyCode(members)
    if (code !== this.code) {
      this.code = code
      this.events.emit('safetyCode', code)
    }
  }

  private setStatus(s: E2EEStatus): void {
    if (s === this.status) return
    this.status = s
    this.events.emit('status', s)
  }
}

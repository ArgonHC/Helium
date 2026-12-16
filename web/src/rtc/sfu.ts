// Media session with the SFU for one voice channel (architecture section 5).
//
// publisher  (browser offers): mic, camera (simulcast q/h/f), screen, screen audio
// subscriber (server offers):  N audio slots ("helium-slots") plus the video
//                              tracks this client subscribed to
//
// Received tracks are identified by the a=msid of their media section (the
// remote MediaStreamTrack.id is not reliable across browsers).

import type { RealtimeSocket } from '../api/ws'
import type { PublishKind, VideoKind, VideoQuality, VoiceJoinReply } from '../api/types'
import type { AudioEngine } from '../audio/engine'
import { Emitter } from '../lib/emitter'
import { e2eePcConfig, type E2EESession } from './e2ee/manager'
import { SerialQueue } from './queue'
import { midStreams, setOpusParams, type MidStream } from './sdp'
import { audioDetails, qualityLimitation, rates, totals, transportStats, type ConnectionStats, type Totals } from './stats'

export const SLOT_STREAM = 'helium-slots'

/** Simulcast layers for cameras (rid names understood by the SFU). */
export const CAMERA_ENCODINGS: RTCRtpEncodingParameters[] = [
  { rid: 'q', scaleResolutionDownBy: 4, maxBitrate: 150_000, maxFramerate: 15 },
  { rid: 'h', scaleResolutionDownBy: 2, maxBitrate: 500_000, maxFramerate: 30 },
  { rid: 'f', scaleResolutionDownBy: 1, maxBitrate: 1_500_000, maxFramerate: 30 },
]

export const SCREEN_MAX_BITRATE = 3_500_000
export const SCREEN_AUDIO_BITRATE = 128_000

export type SfuState = 'connecting' | 'connected' | 'disconnected' | 'failed' | 'closed'

export interface RemoteVideo {
  userId: string
  kind: VideoKind
  track: MediaStreamTrack
  stream: MediaStream
}

export interface SfuEvents extends Record<string, unknown> {
  state: SfuState
  video: RemoteVideo
  videoEnded: { userId: string; kind: VideoKind }
  stats: ConnectionStats
}

interface Subscription {
  requested: VideoQuality
  sent: VideoQuality
}

const QUALITY_ORDER: VideoQuality[] = ['low', 'medium', 'high']

/** The lower of a requested quality and the congestion cap. */
export function cappedQuality(requested: VideoQuality, cap: VideoQuality): VideoQuality {
  return QUALITY_ORDER[Math.min(QUALITY_ORDER.indexOf(requested), QUALITY_ORDER.indexOf(cap))]
}

/**
 * Congestion control for received video: lowers the quality cap on packet
 * loss or a small bandwidth estimate and raises it again after 10 good
 * seconds.
 */
export class QualityGovernor {
  cap: VideoQuality = 'high'
  private good = 0

  update(lossPercent: number | null, availableKbps: number | null, videoCount: number): boolean {
    const congested =
      (lossPercent !== null && lossPercent > 8) || (availableKbps !== null && videoCount > 0 && availableKbps < videoCount * 300)
    const idx = QUALITY_ORDER.indexOf(this.cap)
    if (congested) {
      this.good = 0
      if (idx > 0) {
        this.cap = QUALITY_ORDER[idx - 1]
        return true
      }
      return false
    }
    if (idx < QUALITY_ORDER.length - 1 && ++this.good >= 10) {
      this.good = 0
      this.cap = QUALITY_ORDER[idx + 1]
      return true
    }
    return false
  }
}

function preferCodecs(t: RTCRtpTransceiver, kind: 'audio' | 'video', order: string[]): void {
  if (typeof t.setCodecPreferences !== 'function' || typeof RTCRtpReceiver.getCapabilities !== 'function') return
  const caps = RTCRtpReceiver.getCapabilities(kind)
  if (!caps) return
  const rank = (mime: string) => {
    const i = order.indexOf(mime.toLowerCase())
    return i === -1 ? order.length : i
  }
  const codecs = [...caps.codecs].sort((a, b) => rank(a.mimeType) - rank(b.mimeType))
  try {
    t.setCodecPreferences(codecs)
  } catch (err) {
    console.warn('setCodecPreferences failed', err)
  }
}

export interface SfuOptions {
  socket: RealtimeSocket
  join: VoiceJoinReply
  engine: AudioEngine
  e2ee: E2EESession | null
}

export class SfuSession {
  readonly events = new Emitter<SfuEvents>()
  private readonly socket: RealtimeSocket
  private readonly join: VoiceJoinReply
  private readonly engine: AudioEngine
  private readonly e2ee: E2EESession | null
  private readonly pub: RTCPeerConnection
  private readonly sub: RTCPeerConnection
  private readonly pubQueue = new SerialQueue()
  private readonly subQueue = new SerialQueue()
  private pubDirty = false
  private pubRunning: Promise<void> | null = null
  private tx = new Map<PublishKind, RTCRtpTransceiver>()
  private remoteCandidates = { pub: [] as RTCIceCandidateInit[], sub: [] as RTCIceCandidateInit[] }
  private subMids = new Map<string, MidStream>()
  private active = new Map<string, MidStream>()
  private transformed = new WeakSet<RTCRtpReceiver>()
  private subscriptions = new Map<string, Subscription>()
  private governor = new QualityGovernor()
  private statsTimer: ReturnType<typeof setInterval> | undefined
  private lastTotals: Totals | null = null
  private state: SfuState = 'connecting'
  private closed = false

  constructor(opts: SfuOptions) {
    this.socket = opts.socket
    this.join = opts.join
    this.engine = opts.engine
    this.e2ee = opts.e2ee
    const config = {
      iceServers: opts.join.ice_servers.map((s) => ({ urls: s.urls, username: s.username, credential: s.credential })),
      bundlePolicy: 'max-bundle',
      rtcpMuxPolicy: 'require',
      ...e2eePcConfig(opts.e2ee?.mode ?? null),
    } as RTCConfiguration
    this.pub = new RTCPeerConnection(config)
    this.sub = new RTCPeerConnection(config)
    this.pub.onicecandidate = (ev) => {
      if (ev.candidate) this.socket.send('rtc.candidate', { target: 'pub', candidate: ev.candidate.toJSON() })
    }
    this.sub.onicecandidate = (ev) => {
      if (ev.candidate) this.socket.send('rtc.candidate', { target: 'sub', candidate: ev.candidate.toJSON() })
    }
    this.pub.onconnectionstatechange = () => this.updateState()
    this.sub.onconnectionstatechange = () => this.updateState()
  }

  get connectionState(): SfuState {
    return this.state
  }

  /**
   * Publishes the microphone track (null: listen only) and starts the
   * statistics loop.
   */
  async start(micTrack: MediaStreamTrack | null): Promise<void> {
    this.statsTimer = setInterval(() => {
      void this.collectStats()
    }, 1000)
    if (micTrack) await this.publishMic(micTrack)
  }

  private async publishMic(track: MediaStreamTrack): Promise<void> {
    const t = this.pub.addTransceiver(track, {
      direction: 'sendonly',
      streams: [],
      sendEncodings: [{ maxBitrate: this.join.audio.bitrate, priority: 'high', networkPriority: 'high' }],
    })
    preferCodecs(t, 'audio', ['audio/opus'])
    this.tx.set('mic', t)
    this.e2ee?.attachSender(t.sender, 'audio')
    await this.negotiatePub()
  }

  /** Replaces the microphone track (the audio engine rebuilt its send bus). */
  async replaceMic(track: MediaStreamTrack): Promise<void> {
    const t = this.tx.get('mic')
    if (t) await t.sender.replaceTrack(track)
    else await this.publishMic(track)
  }

  /** Starts or stops the camera (simulcast). */
  async setCamera(track: MediaStreamTrack | null): Promise<void> {
    await this.setVideo('camera', track, CAMERA_ENCODINGS)
  }

  /** Starts or stops screen sharing (video plus optional tab/system audio). */
  async setScreen(video: MediaStreamTrack | null, audio: MediaStreamTrack | null): Promise<void> {
    await this.setVideo('screen', video, [{ maxBitrate: SCREEN_MAX_BITRATE }], false)
    await this.setTrack('screen_audio', video ? audio : null, 'audio', [{ maxBitrate: SCREEN_AUDIO_BITRATE }], false)
    await this.negotiatePub()
  }

  private async setVideo(
    kind: 'camera' | 'screen',
    track: MediaStreamTrack | null,
    encodings: RTCRtpEncodingParameters[],
    negotiate = true,
  ): Promise<void> {
    await this.setTrack(kind, track, 'video', encodings, false)
    if (negotiate) await this.negotiatePub()
  }

  private async setTrack(
    kind: PublishKind,
    track: MediaStreamTrack | null,
    media: 'audio' | 'video',
    encodings: RTCRtpEncodingParameters[],
    negotiate: boolean,
  ): Promise<void> {
    if (this.closed) return
    let t = this.tx.get(kind)
    if (track) {
      if (!t) {
        t = this.pub.addTransceiver(track, { direction: 'sendonly', streams: [], sendEncodings: encodings.map((e) => ({ ...e })) })
        if (media === 'video') {
          // E2EE keeps the VP8 payload header readable for the SFU, so only
          // VP8 is offered in encrypted channels.
          preferCodecs(t, 'video', this.e2ee ? ['video/vp8'] : ['video/vp8', 'video/h264'])
        }
        this.tx.set(kind, t)
        this.e2ee?.attachSender(t.sender, media)
      } else {
        await t.sender.replaceTrack(track)
        t.direction = 'sendonly'
      }
    } else if (t) {
      await t.sender.replaceTrack(null)
      t.direction = 'inactive'
    }
    if (negotiate) await this.negotiatePub()
  }

  /** Whether a kind is currently published by this client. */
  publishing(kind: PublishKind): boolean {
    const t = this.tx.get(kind)
    return !!t && t.direction === 'sendonly' && !!t.sender.track
  }

  /** Runs (or coalesces) a publisher renegotiation. */
  private negotiatePub(): Promise<void> {
    this.pubDirty = true
    if (this.pubRunning) return this.pubRunning
    const run = this.pubQueue.run(async () => {
      while (this.pubDirty && !this.closed) {
        this.pubDirty = false
        const offer = await this.pub.createOffer()
        await this.pub.setLocalDescription(offer)
        const mids: Record<string, PublishKind> = {}
        for (const [kind, t] of this.tx) {
          if (t.mid) mids[t.mid] = kind
        }
        const local = this.pub.localDescription
        if (!local) throw new Error('missing local description')
        const answer = await this.socket.request('rtc.publish', { sdp: local.sdp, mids })
        if (this.closed) return
        await this.pub.setRemoteDescription({ type: 'answer', sdp: answer.sdp })
        await this.flushCandidates('pub')
      }
    })
    this.pubRunning = run
    void run.then(
      () => {
        if (this.pubRunning === run) this.pubRunning = null
      },
      () => {
        if (this.pubRunning === run) this.pubRunning = null
      },
    )
    return run
  }

  /** Applies a subscriber offer (rtc.offer) and answers it. */
  handleOffer(sdp: string): Promise<void> {
    return this.subQueue.run(async () => {
      if (this.closed) return
      await this.sub.setRemoteDescription({ type: 'offer', sdp })
      this.subMids = midStreams(sdp)
      const answer = await this.sub.createAnswer()
      // Ask the browser to decode stereo where the channel sends it.
      const munged = setOpusParams(answer.sdp ?? '', { stereo: 1 })
      await this.sub.setLocalDescription({ type: 'answer', sdp: munged })
      this.socket.send('rtc.answer', { sdp: munged })
      await this.flushCandidates('sub')
      this.reconcile()
    })
  }

  /** Adds a remote ICE candidate (rtc.candidate). */
  async handleCandidate(target: 'pub' | 'sub', candidate: RTCIceCandidateInit): Promise<void> {
    const pc = target === 'pub' ? this.pub : this.sub
    if (!pc.remoteDescription) {
      this.remoteCandidates[target].push(candidate)
      return
    }
    try {
      await pc.addIceCandidate(candidate)
    } catch (err) {
      console.warn('addIceCandidate failed', err)
    }
  }

  private async flushCandidates(target: 'pub' | 'sub'): Promise<void> {
    const pc = target === 'pub' ? this.pub : this.sub
    const list = this.remoteCandidates[target]
    this.remoteCandidates[target] = []
    for (const c of list) {
      try {
        await pc.addIceCandidate(c)
      } catch (err) {
        console.warn('addIceCandidate failed', err)
      }
    }
  }

  /** Maps receiving transceivers to slots and video tiles after a negotiation. */
  private reconcile(): void {
    const next = new Map<string, MidStream>()
    for (const t of this.sub.getTransceivers()) {
      const mid = t.mid
      if (mid === null) continue
      const dir = t.currentDirection
      if (dir !== 'recvonly' && dir !== 'sendrecv') continue
      const info = this.subMids.get(mid)
      if (!info) continue
      next.set(mid, info)
      const track = t.receiver.track
      if (this.e2ee && !this.transformed.has(t.receiver)) {
        this.transformed.add(t.receiver)
        this.e2ee.attachReceiver(t.receiver, track.kind === 'video' ? 'video' : 'audio')
      }
      const prev = this.active.get(mid)
      const changed = !prev || prev.streamId !== info.streamId || prev.trackId !== info.trackId
      if (info.streamId === SLOT_STREAM) {
        const slot = Number(info.trackId.replace(/^slot-/, ''))
        if (Number.isInteger(slot)) this.engine.attachSlot(slot, track)
        continue
      }
      if (!changed) continue
      if (prev && prev.streamId !== SLOT_STREAM) this.emitEnded(prev)
      if (info.trackId === 'screen_audio') {
        this.engine.attachExtra(`${info.streamId}/screen_audio`, info.streamId, track)
      } else if (info.trackId === 'camera' || info.trackId === 'screen') {
        this.events.emit('video', { userId: info.streamId, kind: info.trackId, track, stream: new MediaStream([track]) })
      }
    }
    for (const [mid, info] of this.active) {
      if (!next.has(mid) && info.streamId !== SLOT_STREAM) this.emitEnded(info)
    }
    this.active = next
  }

  private emitEnded(info: MidStream): void {
    if (info.trackId === 'screen_audio') {
      this.engine.detachExtra(`${info.streamId}/screen_audio`)
    } else if (info.trackId === 'camera' || info.trackId === 'screen') {
      this.events.emit('videoEnded', { userId: info.streamId, kind: info.trackId })
    }
  }

  /** Requests a user's camera or screen at a quality (tile became visible). */
  async subscribeVideo(userId: string, kind: VideoKind, quality: VideoQuality): Promise<void> {
    const key = `${userId}/${kind}`
    const sent = cappedQuality(quality, this.governor.cap)
    const existing = this.subscriptions.get(key)
    this.subscriptions.set(key, { requested: quality, sent })
    if (existing && existing.sent === sent) return
    try {
      await this.socket.request('video.subscribe', { user_id: userId, kind, quality: sent })
    } catch (err) {
      this.subscriptions.delete(key)
      throw err
    }
  }

  /** Stops receiving a user's camera or screen (tile hidden). */
  async unsubscribeVideo(userId: string, kind: VideoKind): Promise<void> {
    const key = `${userId}/${kind}`
    if (!this.subscriptions.delete(key)) return
    this.socket.send('video.unsubscribe', { user_id: userId, kind })
  }

  /** Forgets subscriptions of a user who left or stopped publishing. */
  dropSubscriptions(userId: string, kinds?: VideoKind[]): void {
    for (const kind of kinds ?? (['camera', 'screen'] as VideoKind[])) this.subscriptions.delete(`${userId}/${kind}`)
  }

  private async applyCap(): Promise<void> {
    for (const [key, sub] of this.subscriptions) {
      const sent = cappedQuality(sub.requested, this.governor.cap)
      if (sent === sub.sent) continue
      sub.sent = sent
      const [userId, kind] = key.split('/') as [string, VideoKind]
      this.socket.send('video.subscribe', { user_id: userId, kind, quality: sent })
    }
  }

  private async collectStats(): Promise<void> {
    if (this.closed) return
    let pubReport: RTCStatsReport
    let subReport: RTCStatsReport
    try {
      ;[pubReport, subReport] = await Promise.all([this.pub.getStats(), this.sub.getStats()])
    } catch {
      return
    }
    const now = performance.now()
    const cur = totals([pubReport, subReport], now)
    const r = rates(this.lastTotals, cur)
    this.lastTotals = cur
    const subTransport = transportStats(subReport)
    const pubTransport = transportStats(pubReport)
    const audio = audioDetails([subReport, pubReport])
    const stats: ConnectionStats = {
      rttMs: subTransport.rttMs ?? pubTransport.rttMs,
      jitterMs: audio.jitterMs,
      lossPercent: r.lossPercent,
      inboundKbps: r.inboundKbps,
      outboundKbps: r.outboundKbps,
      availableOutgoingKbps: pubTransport.availableOutgoingKbps,
      availableIncomingKbps: subTransport.availableIncomingKbps,
      audioCodec: audio.audioCodec,
      localCandidate: subTransport.localCandidate ?? pubTransport.localCandidate,
      remoteCandidate: subTransport.remoteCandidate ?? pubTransport.remoteCandidate,
      protocol: subTransport.protocol ?? pubTransport.protocol,
      qualityLimitation: qualityLimitation(pubReport),
      timestamp: Date.now(),
    }
    this.events.emit('stats', stats)
    const videoCount = [...this.active.values()].filter((m) => m.trackId === 'camera' || m.trackId === 'screen').length
    if (this.governor.update(r.lossPercent, subTransport.availableIncomingKbps, videoCount)) await this.applyCap()
  }

  private updateState(): void {
    if (this.closed) return
    const states = [this.pub.connectionState, this.sub.connectionState]
    let next: SfuState
    if (states.includes('failed')) next = 'failed'
    else if (states.every((s) => s === 'connected')) next = 'connected'
    else if (states.includes('disconnected')) next = 'disconnected'
    else next = 'connecting'
    if (next === this.state) return
    this.state = next
    this.events.emit('state', next)
  }

  /** Closes both connections. Received audio is detached from the engine. */
  close(): void {
    if (this.closed) return
    this.closed = true
    clearInterval(this.statsTimer)
    for (const info of this.active.values()) {
      if (info.streamId !== SLOT_STREAM) this.emitEnded(info)
    }
    this.active.clear()
    this.engine.detachAllRemote()
    for (const t of this.tx.values()) {
      if (t.sender.track && t.sender.track !== this.engine.sendTrack) t.sender.track.stop()
    }
    this.pub.close()
    this.sub.close()
    this.state = 'closed'
    this.events.emit('state', 'closed')
    this.events.clear()
  }
}

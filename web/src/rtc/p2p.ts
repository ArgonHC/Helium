// Direct (peer-to-peer) 1:1 calls (architecture 4.4). Signalling travels
// through the server (call.signal); media flows directly between the
// browsers, or through TURN when no direct path exists. DTLS-SRTP keeps the
// media end-to-end encrypted in both cases.
//
// Negotiation follows the "perfect negotiation" pattern: the callee is the
// polite peer and yields on offer collisions.

import type { IceServer } from '../api/types'
import type { RealtimeSocket } from '../api/ws'
import type { AudioEngine } from '../audio/engine'
import { Emitter } from '../lib/emitter'
import { transportStats } from './stats'

export type CallMediaState = 'connecting' | 'connected' | 'reconnecting' | 'failed' | 'closed'

export interface CallEvents extends Record<string, unknown> {
  state: CallMediaState
  remoteVideo: MediaStream | null
}

type Signal = { description?: RTCSessionDescriptionInit; candidate?: RTCIceCandidateInit | null }

export interface CallSessionOptions {
  socket: RealtimeSocket
  engine: AudioEngine
  callId: string
  peerId: string
  /** The callee is polite (yields on glare). */
  polite: boolean
  iceServers: IceServer[]
}

function isSignal(data: unknown): data is Signal {
  if (!data || typeof data !== 'object') return false
  const d = data as Signal
  if (d.description) {
    const t = d.description.type
    if ((t !== 'offer' && t !== 'answer') || typeof d.description.sdp !== 'string') return false
  }
  return 'description' in d || 'candidate' in d
}

export class CallSession {
  readonly events = new Emitter<CallEvents>()
  readonly callId: string
  readonly peerId: string
  private readonly socket: RealtimeSocket
  private readonly engine: AudioEngine
  private readonly polite: boolean
  private readonly pc: RTCPeerConnection
  private makingOffer = false
  private ignoreOffer = false
  private audioSender: RTCRtpSender | null = null
  private videoTx: RTCRtpTransceiver | null = null
  private remoteVideo: MediaStream | null = null
  private state: CallMediaState = 'connecting'
  private closed = false

  constructor(opts: CallSessionOptions) {
    this.socket = opts.socket
    this.engine = opts.engine
    this.callId = opts.callId
    this.peerId = opts.peerId
    this.polite = opts.polite
    this.pc = new RTCPeerConnection({
      iceServers: opts.iceServers.map((s) => ({ urls: s.urls, username: s.username, credential: s.credential })),
      bundlePolicy: 'max-bundle',
      rtcpMuxPolicy: 'require',
    })
    this.pc.onnegotiationneeded = () => {
      void this.makeOffer()
    }
    this.pc.onicecandidate = (ev) => {
      this.signal({ candidate: ev.candidate ? ev.candidate.toJSON() : null })
    }
    this.pc.ontrack = (ev) => {
      if (ev.track.kind === 'audio') {
        this.engine.attachExtra(this.audioKey, this.peerId, ev.track)
      } else {
        this.remoteVideo = ev.streams[0] ?? new MediaStream([ev.track])
        ev.track.addEventListener('mute', () => this.events.emit('remoteVideo', null))
        ev.track.addEventListener('unmute', () => this.events.emit('remoteVideo', this.remoteVideo))
        this.events.emit('remoteVideo', this.remoteVideo)
      }
    }
    this.pc.onconnectionstatechange = () => {
      const s = this.pc.connectionState
      if (s === 'connected') this.setState('connected')
      else if (s === 'disconnected') this.setState('reconnecting')
      else if (s === 'failed') {
        // One ICE restart before giving up.
        if (this.state !== 'failed' && !this.polite) {
          this.setState('reconnecting')
          this.pc.restartIce()
        } else {
          this.setState('failed')
        }
      }
    }
  }

  private get audioKey(): string {
    return `call/${this.callId}`
  }

  get mediaState(): CallMediaState {
    return this.state
  }

  /** Adds the local microphone (and camera) to the connection. */
  start(mic: MediaStreamTrack, camera: MediaStreamTrack | null): void {
    const stream = new MediaStream([mic])
    this.audioSender = this.pc.addTrack(mic, stream)
    if (camera) {
      this.videoTx = this.pc.addTransceiver(camera, { direction: 'sendrecv', streams: [stream] })
    }
  }

  /** Turns the camera on or off during the call. */
  async setCamera(track: MediaStreamTrack | null): Promise<void> {
    if (track) {
      if (!this.videoTx) {
        this.videoTx = this.pc.addTransceiver(track, { direction: 'sendrecv' })
      } else {
        await this.videoTx.sender.replaceTrack(track)
        this.videoTx.direction = 'sendrecv'
      }
    } else if (this.videoTx) {
      await this.videoTx.sender.replaceTrack(null)
      this.videoTx.direction = 'recvonly'
    }
  }

  async replaceMic(track: MediaStreamTrack): Promise<void> {
    await this.audioSender?.replaceTrack(track)
  }

  private signal(data: Signal): void {
    this.socket.send('call.signal', { call_id: this.callId, data })
  }

  private async makeOffer(): Promise<void> {
    try {
      this.makingOffer = true
      await this.pc.setLocalDescription()
      if (this.pc.localDescription) this.signal({ description: this.pc.localDescription.toJSON() })
    } catch (err) {
      console.error('call offer failed', err)
    } finally {
      this.makingOffer = false
    }
  }

  /** Handles a call.signal from the peer. */
  async handleSignal(data: unknown): Promise<void> {
    if (this.closed || !isSignal(data)) return
    const { description, candidate } = data
    try {
      if (description) {
        const collision = description.type === 'offer' && (this.makingOffer || this.pc.signalingState !== 'stable')
        this.ignoreOffer = !this.polite && collision
        if (this.ignoreOffer) return
        await this.pc.setRemoteDescription(description)
        if (description.type === 'offer') {
          await this.pc.setLocalDescription()
          if (this.pc.localDescription) this.signal({ description: this.pc.localDescription.toJSON() })
        }
      } else if (candidate !== undefined) {
        try {
          await this.pc.addIceCandidate(candidate ?? undefined)
        } catch (err) {
          if (!this.ignoreOffer) throw err
        }
      }
    } catch (err) {
      console.error('call signalling failed', err)
    }
  }

  /** "relay" when the selected path goes through TURN, otherwise "p2p". */
  async transport(): Promise<'p2p' | 'relay'> {
    try {
      const t = transportStats(await this.pc.getStats())
      return t.localCandidate === 'relay' || t.remoteCandidate === 'relay' ? 'relay' : 'p2p'
    } catch {
      return 'p2p'
    }
  }

  private setState(s: CallMediaState): void {
    if (s === this.state) return
    this.state = s
    this.events.emit('state', s)
  }

  close(): void {
    if (this.closed) return
    this.closed = true
    this.engine.detachExtra(this.audioKey)
    const camera = this.videoTx?.sender.track
    if (camera) camera.stop()
    this.pc.close()
    this.setState('closed')
    this.events.clear()
  }
}

// The per-tab audio engine (docs/architecture.md, section 7).
//
//   getUserMedia ─▶ [RNNoise] ─▶ mic gain ─▶ gate worklet (VAD / PTT) ─▶ send bus ─▶ RTCRtpSender
//                                                      └▶ loopback (self test)
//   slot k / extra streams ─▶ per-user gain (volume, ducking) ─▶ master (deafen) ─▶ output device
//   soundboard clips ─────────────────────────────────────────▶ master
//   interface sounds ─────────────────────────────────────────────────────────────▶ output device
//
// One AudioContext at 48 kHz is shared by everything. The outgoing track is
// the send bus's MediaStreamTrack: it stays the same when the microphone,
// its constraints or the noise suppression change, so RTCRtpSenders never
// need replaceTrack.

import { Emitter } from '../lib/emitter'
import { deviceConstraint } from './devices'
import type { GateConfig } from './gate'
import gateWorkletUrl from './gate.worklet.ts?worker&url'
import { DEFAULT_VOLUME, DUCK_DOWN_TAU, DUCK_GAIN, DUCK_UP_TAU, masterGain, streamGain, type UserVolume } from './mixer'
import { createRnnoiseNode, rnnoiseSupported } from './noise'
import { SoundPlayer } from './sounds'

export type NoiseSuppression = 'rnnoise' | 'browser' | 'off'

export interface InputSettings {
  deviceId: string
  echoCancellation: boolean
  autoGainControl: boolean
  noiseSuppression: NoiseSuppression
  /** 0-200 % */
  gain: number
  /** Music mode: raw stereo capture without voice processing. */
  musicMode: boolean
  stereo: boolean
}

export const DEFAULT_INPUT: InputSettings = {
  deviceId: 'default',
  echoCancellation: true,
  autoGainControl: true,
  noiseSuppression: 'rnnoise',
  gain: 100,
  musicMode: false,
  stereo: false,
}

export interface LevelEvent {
  /** Block peak level in dBFS (before the gate). */
  db: number
  /** Voice above the threshold. */
  voice: boolean
  /** Gate open (audio is being sent). */
  open: boolean
}

export interface EngineEvents extends Record<string, unknown> {
  level: LevelEvent
  /** Local speaking state changed (gate open and voice detected). */
  speaking: boolean
  /** The capture device disappeared or failed. */
  inputLost: { reason: string }
  /** RNNoise could not be enabled; the signal is sent without it. */
  noiseFallback: { reason: string }
  /** The outgoing track was replaced (channel count changed). */
  sendTrack: MediaStreamTrack
}

interface RemoteStream {
  userId: string | null
  source: MediaStreamAudioSourceNode
  gain: GainNode
  element: HTMLAudioElement
  track: MediaStreamTrack
}

type OutputMode = 'context' | 'element'

export class AudioEngine {
  readonly events = new Emitter<EngineEvents>()
  readonly sounds: SoundPlayer

  private ctx: AudioContext | null = null
  private outputMode: OutputMode = 'context'
  private outputElement: HTMLAudioElement | null = null
  private outputDeviceId = 'default'

  // Capture chain
  private input: InputSettings = { ...DEFAULT_INPUT }
  private stream: MediaStream | null = null
  private source: MediaStreamAudioSourceNode | null = null
  private noiseNode: (AudioWorkletNode & { destroy?: () => void }) | null = null
  private micGain: GainNode | null = null
  private gate: AudioWorkletNode | null = null
  private sendBus: MediaStreamAudioDestinationNode | null = null
  private loopback: GainNode | null = null
  private gateConfig: Partial<GateConfig> = {}
  private speaking = false
  private inputStarting: Promise<MediaStreamTrack> | null = null

  // Playback
  private master: GainNode | null = null
  private cueBus: GainNode | null = null
  private outputVolume = 100
  private deafened = false
  private slots = new Map<number, RemoteStream>()
  private slotUsers = new Map<number, string | null>()
  private extras = new Map<string, RemoteStream>()
  private volumes = new Map<string, UserVolume>()
  /** Active priority speakers → gain applied to everyone else. */
  private priority = new Map<string, number>()

  constructor() {
    this.sounds = new SoundPlayer(
      () => this.ctx,
      () => this.cueBus,
    )
  }

  get context(): AudioContext | null {
    return this.ctx
  }

  get isSpeaking(): boolean {
    return this.speaking
  }

  /** Creates (or resumes) the shared AudioContext. Call from a user gesture. */
  async ensureContext(): Promise<AudioContext> {
    if (!this.ctx || this.ctx.state === 'closed') {
      const ctx = new AudioContext({ sampleRate: 48000, latencyHint: 'interactive' })
      this.ctx = ctx
      this.master = ctx.createGain()
      this.cueBus = ctx.createGain()
      this.master.gain.value = masterGain(this.deafened, this.outputVolume)
      const ctxSink = 'setSinkId' in ctx
      const elementSink = typeof HTMLMediaElement !== 'undefined' && 'setSinkId' in HTMLMediaElement.prototype
      if (!ctxSink && elementSink) {
        // Route through an <audio> element so the output device can be chosen.
        const dest = ctx.createMediaStreamDestination()
        this.master.connect(dest)
        this.cueBus.connect(dest)
        const el = new Audio()
        el.autoplay = true
        el.srcObject = dest.stream
        this.outputElement = el
        this.outputMode = 'element'
        void el.play().catch(() => undefined)
      } else {
        this.master.connect(ctx.destination)
        this.cueBus.connect(ctx.destination)
        this.outputMode = 'context'
      }
      await ctx.audioWorklet.addModule(gateWorkletUrl)
      if (this.outputDeviceId !== 'default') await this.applyOutputDevice()
    }
    if (this.ctx.state === 'suspended') {
      try {
        await this.ctx.resume()
      } catch {
        // Resumed by the next user gesture (autoplay policy).
      }
    }
    return this.ctx
  }

  /**
   * Plays a decoded clip (soundboard sounds). The voice bus follows the
   * output volume and is silent while deafened; the cue bus is the bus of
   * the interface sounds. Returns a function that stops the clip, or null
   * without an audio context.
   */
  playClip(buffer: AudioBuffer, gain: number, bus: 'voice' | 'cue', onEnded?: () => void): (() => void) | null {
    const ctx = this.ctx
    const target = bus === 'voice' ? this.master : this.cueBus
    if (!ctx || !target) return null
    const source = ctx.createBufferSource()
    source.buffer = buffer
    const level = ctx.createGain()
    level.gain.value = gain
    source.connect(level).connect(target)
    let done = false
    const stop = () => {
      if (done) return
      done = true
      source.onended = null
      try {
        source.stop()
      } catch {
        // Already stopped.
      }
      source.disconnect()
      level.disconnect()
      onEnded?.()
    }
    source.onended = stop
    source.start()
    return stop
  }

  /** Resumes a context that the autoplay policy suspended. */
  resume(): void {
    if (this.ctx?.state === 'suspended') void this.ctx.resume()
    if (this.outputElement?.paused) void this.outputElement.play().catch(() => undefined)
  }

  // ---------------------------------------------------------------------
  // Capture
  // ---------------------------------------------------------------------

  /** The track to publish (exists once startInput resolved). */
  get sendTrack(): MediaStreamTrack | null {
    return this.sendBus?.stream.getAudioTracks()[0] ?? null
  }

  /**
   * Opens the microphone with `settings` and returns the processed track.
   * Calling it again with other settings rebuilds the capture chain while the
   * returned track stays the same.
   */
  startInput(settings: Partial<InputSettings> = {}): Promise<MediaStreamTrack> {
    this.input = { ...this.input, ...settings }
    const run = async () => {
      const ctx = await this.ensureContext()
      await this.buildCapture(ctx)
      return this.sendTrack as MediaStreamTrack
    }
    const previous = this.inputStarting ?? Promise.resolve(null)
    const next = previous.catch(() => null).then(run)
    this.inputStarting = next
    void next.finally(() => {
      if (this.inputStarting === next) this.inputStarting = null
    }).catch(() => undefined)
    return next
  }

  /** Applies new capture settings if the microphone is open. */
  async updateInput(settings: Partial<InputSettings>): Promise<void> {
    const prev = this.input
    this.input = { ...prev, ...settings }
    if (!this.stream) return
    const needsRestart =
      prev.deviceId !== this.input.deviceId ||
      prev.echoCancellation !== this.input.echoCancellation ||
      prev.autoGainControl !== this.input.autoGainControl ||
      prev.noiseSuppression !== this.input.noiseSuppression ||
      prev.musicMode !== this.input.musicMode ||
      prev.stereo !== this.input.stereo
    if (needsRestart) {
      await this.startInput()
    } else if (this.micGain && this.ctx) {
      this.micGain.gain.setTargetAtTime(this.input.gain / 100, this.ctx.currentTime, 0.02)
    }
  }

  /** Closes the microphone. The send track ends as well. */
  stopInput(): void {
    this.teardownCapture()
    if (this.sendBus) {
      for (const t of this.sendBus.stream.getTracks()) t.stop()
      this.sendBus.disconnect()
      this.sendBus = null
    }
    this.setSpeaking(false)
  }

  get inputActive(): boolean {
    return this.stream !== null
  }

  /** Updates the VAD / push-to-talk gate. */
  setGate(cfg: Partial<GateConfig>): void {
    this.gateConfig = { ...this.gateConfig, ...cfg }
    this.gate?.port.postMessage({ type: 'config', config: cfg })
  }

  /** Plays the processed microphone locally (microphone test). */
  setLoopback(enabled: boolean): void {
    if (!this.ctx || !this.master || !this.gate) return
    if (enabled && !this.loopback) {
      this.loopback = this.ctx.createGain()
      this.loopback.gain.value = 1
      this.gate.connect(this.loopback).connect(this.master)
    } else if (!enabled && this.loopback) {
      this.loopback.disconnect()
      this.loopback = null
    }
  }

  private captureConstraints(): MediaStreamConstraints {
    const s = this.input
    const music = s.musicMode
    const channels = music || s.stereo ? 2 : 1
    return {
      audio: {
        deviceId: deviceConstraint(s.deviceId),
        echoCancellation: music ? false : s.echoCancellation,
        autoGainControl: music ? false : s.autoGainControl,
        // Browser noise suppression is off while RNNoise runs, so that the
        // two do not fight each other.
        noiseSuppression: music ? false : s.noiseSuppression === 'browser',
        channelCount: { ideal: channels },
        sampleRate: { ideal: 48000 },
        sampleSize: { ideal: 16 },
      },
      video: false,
    }
  }

  private async buildCapture(ctx: AudioContext): Promise<void> {
    const stream = await navigator.mediaDevices.getUserMedia(this.captureConstraints())
    this.teardownCapture()
    this.stream = stream
    const track = stream.getAudioTracks()[0]
    track.addEventListener('ended', () => {
      if (this.stream === stream) this.events.emit('inputLost', { reason: 'ended' })
    })
    const channels = this.input.musicMode || this.input.stereo ? 2 : 1
    if (!this.sendBus || this.sendBus.channelCount !== channels) {
      const old = this.sendBus
      this.sendBus = ctx.createMediaStreamDestination()
      this.sendBus.channelCount = channels
      this.sendBus.channelCountMode = 'explicit'
      if (old) {
        // The published track changes only when the channel count changes.
        for (const t of old.stream.getTracks()) t.stop()
        old.disconnect()
      }
      const sendTrack = this.sendBus.stream.getAudioTracks()[0]
      if (old && sendTrack) this.events.emit('sendTrack', sendTrack)
    }
    this.source = ctx.createMediaStreamSource(stream)
    let node: AudioNode = this.source
    if (this.input.noiseSuppression === 'rnnoise' && !this.input.musicMode) {
      if (rnnoiseSupported(ctx)) {
        try {
          this.noiseNode = await createRnnoiseNode(ctx, channels)
          node.connect(this.noiseNode)
          node = this.noiseNode
        } catch (err) {
          this.events.emit('noiseFallback', { reason: err instanceof Error ? err.message : String(err) })
        }
      } else {
        this.events.emit('noiseFallback', { reason: 'unsupported' })
      }
    }
    this.micGain = ctx.createGain()
    this.micGain.gain.value = this.input.gain / 100
    node.connect(this.micGain)
    this.gate = new AudioWorkletNode(ctx, 'helium-gate', {
      numberOfInputs: 1,
      numberOfOutputs: 1,
      outputChannelCount: [channels],
      channelCount: channels,
      channelCountMode: 'explicit',
      processorOptions: this.gateConfig,
    })
    this.gate.port.onmessage = (ev: MessageEvent<{ type: string } & LevelEvent>) => {
      if (ev.data.type !== 'level') return
      const { db, voice, open } = ev.data
      this.events.emit('level', { db, voice, open })
      this.setSpeaking(open && voice)
    }
    this.micGain.connect(this.gate)
    this.gate.connect(this.sendBus)
    if (this.loopback && this.master) {
      this.loopback.disconnect()
      this.loopback = null
      this.setLoopback(true)
    }
  }

  private teardownCapture(): void {
    this.source?.disconnect()
    this.source = null
    if (this.noiseNode) {
      this.noiseNode.disconnect()
      this.noiseNode.destroy?.()
      this.noiseNode = null
    }
    this.micGain?.disconnect()
    this.micGain = null
    if (this.gate) {
      this.gate.port.onmessage = null
      this.gate.disconnect()
      this.gate = null
    }
    this.loopback?.disconnect()
    if (this.stream) {
      for (const t of this.stream.getTracks()) t.stop()
      this.stream = null
    }
  }

  private setSpeaking(v: boolean): void {
    if (this.speaking === v) return
    this.speaking = v
    this.events.emit('speaking', v)
  }

  // ---------------------------------------------------------------------
  // Playback
  // ---------------------------------------------------------------------

  private connectRemote(track: MediaStreamTrack, userId: string | null): RemoteStream | null {
    const ctx = this.ctx
    if (!ctx || !this.master) return null
    const stream = new MediaStream([track])
    // Chromium only feeds remote WebRTC audio into Web Audio while the stream
    // is also attached to a media element; the element itself stays muted.
    const element = new Audio()
    element.muted = true
    element.srcObject = stream
    void element.play().catch(() => undefined)
    const source = ctx.createMediaStreamSource(stream)
    const gain = ctx.createGain()
    gain.gain.value = streamGain(userId, this.volumeOf(userId), this.priority)
    source.connect(gain).connect(this.master)
    return { userId, source, gain, element, track }
  }

  private disconnectRemote(r: RemoteStream): void {
    r.source.disconnect()
    r.gain.disconnect()
    r.element.srcObject = null
  }

  /** Attaches the received track of audio slot `slot` (subscriber connection). */
  attachSlot(slot: number, track: MediaStreamTrack): void {
    const prev = this.slots.get(slot)
    if (prev?.track === track) return
    if (prev) this.disconnectRemote(prev)
    const r = this.connectRemote(track, this.slotUsers.get(slot) ?? null)
    if (r) this.slots.set(slot, r)
  }

  /** Updates which user each audio slot carries (voice.slots). */
  setSlotMap(map: { slot: number; user_id: string | null }[]): void {
    for (const m of map) {
      this.slotUsers.set(m.slot, m.user_id)
      const r = this.slots.get(m.slot)
      if (r) {
        r.userId = m.user_id
        this.applyGain(r, true)
      }
    }
  }

  /** Attaches an additional stream (screen-share audio, P2P call audio). */
  attachExtra(key: string, userId: string, track: MediaStreamTrack): void {
    const prev = this.extras.get(key)
    if (prev?.track === track) return
    if (prev) this.disconnectRemote(prev)
    const r = this.connectRemote(track, userId)
    if (r) this.extras.set(key, r)
  }

  detachExtra(key: string): void {
    const r = this.extras.get(key)
    if (!r) return
    this.disconnectRemote(r)
    this.extras.delete(key)
  }

  /** Removes all received streams (leaving voice). */
  detachAllRemote(): void {
    for (const r of this.slots.values()) this.disconnectRemote(r)
    for (const r of this.extras.values()) this.disconnectRemote(r)
    this.slots.clear()
    this.slotUsers.clear()
    this.extras.clear()
    this.priority.clear()
  }

  private volumeOf(userId: string | null): UserVolume {
    return (userId && this.volumes.get(userId)) || DEFAULT_VOLUME
  }

  private applyGain(r: RemoteStream, immediate = false): void {
    if (!this.ctx) return
    const target = streamGain(r.userId, this.volumeOf(r.userId), this.priority)
    const current = r.gain.gain.value
    const now = this.ctx.currentTime
    r.gain.gain.cancelScheduledValues(now)
    if (immediate) {
      r.gain.gain.setValueAtTime(target, now)
    } else {
      r.gain.gain.setValueAtTime(current, now)
      r.gain.gain.setTargetAtTime(target, now, target < current ? DUCK_DOWN_TAU : DUCK_UP_TAU)
    }
  }

  private applyAllGains(immediate = false): void {
    for (const r of this.slots.values()) this.applyGain(r, immediate)
    for (const r of this.extras.values()) this.applyGain(r, immediate)
  }

  /** Replaces all per-user volume overrides. */
  setVolumes(volumes: Iterable<[string, UserVolume]>): void {
    this.volumes = new Map(volumes)
    this.applyAllGains(true)
  }

  setUserVolume(userId: string, vol: UserVolume): void {
    this.volumes.set(userId, vol)
    this.applyAllGains(true)
  }

  /**
   * Priority speaker started or stopped talking (voice.priority). While
   * active, everyone else is lowered to `duck` (linear gain).
   */
  setPriority(userId: string, active: boolean, duck = DUCK_GAIN): void {
    if (active ? this.priority.get(userId) === duck : !this.priority.has(userId)) return
    if (active) this.priority.set(userId, duck)
    else this.priority.delete(userId)
    this.applyAllGains(false)
  }

  setDeafened(deafened: boolean): void {
    this.deafened = deafened
    this.applyMaster()
  }

  setOutputVolume(volume: number): void {
    this.outputVolume = volume
    this.applyMaster()
  }

  private applyMaster(): void {
    if (!this.ctx || !this.master) return
    this.master.gain.setTargetAtTime(masterGain(this.deafened, this.outputVolume), this.ctx.currentTime, 0.015)
  }

  /** Routes all output to `deviceId` ("default" for the system default). */
  async setOutputDevice(deviceId: string): Promise<void> {
    this.outputDeviceId = deviceId
    await this.applyOutputDevice()
  }

  private async applyOutputDevice(): Promise<void> {
    const id = this.outputDeviceId === 'default' ? '' : this.outputDeviceId
    try {
      if (this.outputMode === 'context' && this.ctx && 'setSinkId' in this.ctx) {
        await (this.ctx as AudioContext & { setSinkId(id: string): Promise<void> }).setSinkId(id)
      } else if (this.outputElement && 'setSinkId' in this.outputElement) {
        await (this.outputElement as HTMLAudioElement & { setSinkId(id: string): Promise<void> }).setSinkId(id)
      }
    } catch (err) {
      console.warn('output device selection failed', err)
    }
  }

  /** Closes everything (sign-out). */
  async close(): Promise<void> {
    this.sounds.stopRing()
    this.stopInput()
    this.detachAllRemote()
    if (this.outputElement) {
      this.outputElement.srcObject = null
      this.outputElement = null
    }
    const ctx = this.ctx
    this.ctx = null
    this.master = null
    this.cueBus = null
    if (ctx && ctx.state !== 'closed') await ctx.close()
  }
}

/** The tab's audio engine. */
export const audioEngine = new AudioEngine()

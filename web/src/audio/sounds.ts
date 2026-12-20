// Interface sounds, synthesised with the Web Audio API (no audio files to
// download or cache). Two packs are available; "off" disables all cues.

export type SoundPack = 'classic' | 'soft' | 'off'

export type Cue =
  | 'join'
  | 'leave'
  | 'userJoin'
  | 'userLeave'
  | 'mute'
  | 'unmute'
  | 'deafen'
  | 'undeafen'
  | 'pttOn'
  | 'pttOff'
  | 'message'
  | 'mention'
  | 'disconnected'
  | 'reconnected'
  | 'callEnd'
  | 'recordStart'
  | 'recordStop'

export type Ring = 'incoming' | 'outgoing'

interface Note {
  /** Frequency in Hz. */
  f: number
  /** Start offset in seconds. */
  t: number
  /** Duration in seconds. */
  d: number
  /** Relative loudness 0-1. */
  v?: number
}

const C5 = 523.25
const D5 = 587.33
const E5 = 659.25
const G5 = 783.99
const A5 = 880
const C6 = 1046.5
const G4 = 392
const E4 = 329.63
const C4 = 261.63

export const CUES: Record<Cue, Note[]> = {
  join: [
    { f: C5, t: 0, d: 0.09 },
    { f: E5, t: 0.08, d: 0.09 },
    { f: G5, t: 0.16, d: 0.16 },
  ],
  leave: [
    { f: G5, t: 0, d: 0.09 },
    { f: E5, t: 0.08, d: 0.09 },
    { f: C5, t: 0.16, d: 0.16 },
  ],
  userJoin: [
    { f: E5, t: 0, d: 0.08, v: 0.7 },
    { f: A5, t: 0.07, d: 0.12, v: 0.7 },
  ],
  userLeave: [
    { f: A5, t: 0, d: 0.08, v: 0.7 },
    { f: E5, t: 0.07, d: 0.12, v: 0.7 },
  ],
  mute: [
    { f: E5, t: 0, d: 0.06 },
    { f: C5, t: 0.06, d: 0.1 },
  ],
  unmute: [
    { f: C5, t: 0, d: 0.06 },
    { f: E5, t: 0.06, d: 0.1 },
  ],
  deafen: [
    { f: D5, t: 0, d: 0.07 },
    { f: G4, t: 0.07, d: 0.14 },
  ],
  undeafen: [
    { f: G4, t: 0, d: 0.07 },
    { f: D5, t: 0.07, d: 0.14 },
  ],
  pttOn: [{ f: A5, t: 0, d: 0.04, v: 0.4 }],
  pttOff: [{ f: E5, t: 0, d: 0.04, v: 0.35 }],
  message: [
    { f: G5, t: 0, d: 0.06, v: 0.6 },
    { f: C6, t: 0.06, d: 0.1, v: 0.6 },
  ],
  mention: [
    { f: C6, t: 0, d: 0.07 },
    { f: G5, t: 0.07, d: 0.07 },
    { f: C6, t: 0.14, d: 0.14 },
  ],
  disconnected: [
    { f: E4, t: 0, d: 0.12 },
    { f: C4, t: 0.12, d: 0.24 },
  ],
  reconnected: [
    { f: C5, t: 0, d: 0.08 },
    { f: G5, t: 0.08, d: 0.14 },
  ],
  callEnd: [
    { f: G4, t: 0, d: 0.12 },
    { f: E4, t: 0.12, d: 0.12 },
    { f: C4, t: 0.24, d: 0.2 },
  ],
  // Recording notices (Podcaster app): two beeps and a long high tone.
  recordStart: [
    { f: A5, t: 0, d: 0.12 },
    { f: A5, t: 0.2, d: 0.12 },
    { f: C6, t: 0.4, d: 0.45 },
  ],
  recordStop: [
    { f: C6, t: 0, d: 0.12 },
    { f: A5, t: 0.16, d: 0.3 },
  ],
}

/** Cues that are played even with the sound pack "off" (see notice). */
export const NOTICE_MIN_VOLUME = 0.6

const RINGS: Record<Ring, { notes: Note[]; period: number }> = {
  incoming: {
    period: 2.2,
    notes: [
      { f: E5, t: 0, d: 0.12 },
      { f: G5, t: 0.14, d: 0.12 },
      { f: E5, t: 0.28, d: 0.12 },
      { f: G5, t: 0.42, d: 0.2 },
    ],
  },
  outgoing: {
    period: 3,
    notes: [
      { f: 440, t: 0, d: 0.9, v: 0.5 },
      { f: 480, t: 0, d: 0.9, v: 0.5 },
    ],
  },
}

const PACKS: Record<Exclude<SoundPack, 'off'>, { wave: OscillatorType; gain: number; release: number }> = {
  classic: { wave: 'sine', gain: 0.22, release: 0.05 },
  soft: { wave: 'triangle', gain: 0.12, release: 0.12 },
}

export class SoundPlayer {
  private pack: SoundPack = 'classic'
  private volume = 0.8
  private ring: { kind: Ring; timer: ReturnType<typeof setInterval> } | null = null
  private readonly ctx: () => AudioContext | null
  private readonly destination: () => AudioNode | null

  constructor(ctx: () => AudioContext | null, destination: () => AudioNode | null) {
    this.ctx = ctx
    this.destination = destination
  }

  configure(pack: SoundPack, volumePercent: number): void {
    this.pack = pack
    this.volume = Math.min(1, Math.max(0, volumePercent / 100))
    if (pack === 'off') this.stopRing()
  }

  play(cue: Cue): void {
    this.schedule(CUES[cue], 0)
  }

  /**
   * Plays a cue everyone must hear, such as the notice that a channel is
   * recorded: also with the sound pack "off" (then with the classic pack)
   * and at least at NOTICE_MIN_VOLUME.
   */
  notice(cue: Cue): void {
    const { pack, volume } = this
    this.pack = pack === 'off' ? 'classic' : pack
    this.volume = Math.max(volume, NOTICE_MIN_VOLUME)
    try {
      this.schedule(CUES[cue], 0)
    } finally {
      this.pack = pack
      this.volume = volume
    }
  }

  startRing(kind: Ring): void {
    if (this.ring?.kind === kind) return
    this.stopRing()
    const { notes, period } = RINGS[kind]
    this.schedule(notes, 0)
    this.ring = { kind, timer: setInterval(() => this.schedule(notes, 0), period * 1000) }
  }

  stopRing(): void {
    if (!this.ring) return
    clearInterval(this.ring.timer)
    this.ring = null
  }

  private schedule(notes: Note[], offset: number): void {
    if (this.pack === 'off' || this.volume === 0) return
    const ctx = this.ctx()
    const dest = this.destination()
    if (!ctx || !dest || ctx.state === 'closed') return
    if (ctx.state === 'suspended') void ctx.resume()
    const pack = PACKS[this.pack]
    const start = ctx.currentTime + 0.01 + offset
    for (const n of notes) {
      const osc = ctx.createOscillator()
      const env = ctx.createGain()
      osc.type = pack.wave
      osc.frequency.value = n.f
      const peak = pack.gain * this.volume * (n.v ?? 1)
      const t0 = start + n.t
      const t1 = t0 + n.d
      env.gain.setValueAtTime(0, t0)
      env.gain.linearRampToValueAtTime(peak, t0 + 0.008)
      env.gain.setValueAtTime(peak, Math.max(t0 + 0.008, t1 - pack.release))
      env.gain.linearRampToValueAtTime(0, t1)
      osc.connect(env).connect(dest)
      osc.start(t0)
      osc.stop(t1 + 0.02)
      osc.onended = () => {
        osc.disconnect()
        env.disconnect()
      }
    }
  }
}

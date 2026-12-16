// Voice activity / push-to-talk gate. This module is pure so that it can run
// inside the AudioWorklet (audio thread, never throttled in background tabs)
// and be unit tested in Node.

export type GateMode = 'vad' | 'ptt' | 'open'

export interface GateConfig {
  mode: GateMode
  /** Level (dBFS) above which the VAD opens the gate. */
  thresholdDb: number
  /** How long the gate stays open after the level fell below the threshold. */
  holdMs: number
  /** Gain ramp when opening. */
  attackMs: number
  /** Gain ramp when closing. */
  releaseMs: number
  /** Push-to-talk key is held (mode "ptt"). */
  pttActive: boolean
  /** Hard mute (self-mute or no permission to speak). */
  muted: boolean
}

export const DEFAULT_GATE: GateConfig = {
  mode: 'vad',
  thresholdDb: -50,
  holdMs: 300,
  attackMs: 5,
  releaseMs: 60,
  pttActive: false,
  muted: false,
}

/** Hysteresis: the VAD closes only this many dB below the open threshold. */
export const HYSTERESIS_DB = 6
export const SILENCE_DB = -100

export interface GateResult {
  /** RMS level of the block in dBFS (before the gate). */
  levelDb: number
  /** The gate is (being) opened. */
  open: boolean
  /** Voice detected above the threshold (independent of mode and mute). */
  voice: boolean
}

export function rmsDb(block: Float32Array): number {
  if (block.length === 0) return SILENCE_DB
  let sum = 0
  for (let i = 0; i < block.length; i++) sum += block[i] * block[i]
  const rms = Math.sqrt(sum / block.length)
  return rms > 1e-10 ? Math.max(SILENCE_DB, 20 * Math.log10(rms)) : SILENCE_DB
}

/** Coefficient of a one-pole smoother reaching ~63 % of a step in `ms`. */
export function smoothingCoefficient(ms: number, rate: number): number {
  if (ms <= 0) return 1
  return 1 - Math.exp(-1 / ((ms / 1000) * rate))
}

export class Gate {
  private cfg: GateConfig = { ...DEFAULT_GATE }
  private gain = 0
  private holdSamples = 0
  private voiceOpen = false
  private attack: number
  private release: number
  private readonly rate: number

  constructor(sampleRate: number, cfg: Partial<GateConfig> = {}) {
    this.rate = sampleRate
    this.attack = smoothingCoefficient(this.cfg.attackMs, sampleRate)
    this.release = smoothingCoefficient(this.cfg.releaseMs, sampleRate)
    this.configure(cfg)
  }

  configure(cfg: Partial<GateConfig>): void {
    this.cfg = { ...this.cfg, ...cfg }
    this.attack = smoothingCoefficient(this.cfg.attackMs, this.rate)
    this.release = smoothingCoefficient(this.cfg.releaseMs, this.rate)
  }

  get config(): Readonly<GateConfig> {
    return this.cfg
  }

  get currentGain(): number {
    return this.gain
  }

  /** Whether the gate should be open for the given voice decision. */
  target(voice: boolean): number {
    const c = this.cfg
    if (c.muted) return 0
    switch (c.mode) {
      case 'open':
        return 1
      case 'ptt':
        return c.pttActive ? 1 : 0
      default:
        return voice ? 1 : 0
    }
  }

  /**
   * Processes one block of mono samples. `output` may alias `input`. Returns
   * the block level and the gate decision.
   */
  process(input: Float32Array, output: Float32Array): GateResult {
    const levelDb = rmsDb(input)
    const n = input.length
    if (levelDb >= this.cfg.thresholdDb) {
      this.voiceOpen = true
      this.holdSamples = Math.round((this.cfg.holdMs / 1000) * this.rate)
    } else if (this.voiceOpen) {
      // Inside the hysteresis band the gate stays open without counting down.
      if (levelDb < this.cfg.thresholdDb - HYSTERESIS_DB) {
        this.holdSamples -= n
        if (this.holdSamples <= 0) this.voiceOpen = false
      }
    }
    const target = this.target(this.voiceOpen)
    const coeff = target > this.gain ? this.attack : this.release
    let g = this.gain
    for (let i = 0; i < n; i++) {
      g += (target - g) * coeff
      output[i] = input[i] * g
    }
    if (Math.abs(g - target) < 1e-4) g = target
    this.gain = g
    return { levelDb, open: target > 0, voice: this.voiceOpen }
  }
}

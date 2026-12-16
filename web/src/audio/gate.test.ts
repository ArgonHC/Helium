import { describe, expect, it } from 'vitest'
import { Gate, HYSTERESIS_DB, rmsDb, smoothingCoefficient } from './gate'

const RATE = 48000
const BLOCK = 128

function tone(db: number): Float32Array {
  // A square wave has RMS equal to its amplitude.
  const amp = 10 ** (db / 20)
  const out = new Float32Array(BLOCK)
  for (let i = 0; i < BLOCK; i++) out[i] = i % 2 === 0 ? amp : -amp
  return out
}

function run(gate: Gate, db: number, blocks: number) {
  const out = new Float32Array(BLOCK)
  let last = gate.process(tone(db), out)
  for (let i = 1; i < blocks; i++) last = gate.process(tone(db), out)
  return { result: last, out }
}

const blocksFor = (ms: number) => Math.ceil(((ms / 1000) * RATE) / BLOCK)

describe('rmsDb', () => {
  it('measures the level of a block', () => {
    expect(rmsDb(tone(-20))).toBeCloseTo(-20, 3)
    expect(rmsDb(new Float32Array(BLOCK))).toBe(-100)
  })
})

describe('smoothingCoefficient', () => {
  it('is 1 for zero time and small for long times', () => {
    expect(smoothingCoefficient(0, RATE)).toBe(1)
    expect(smoothingCoefficient(100, RATE)).toBeLessThan(0.001)
  })
})

describe('Gate (VAD)', () => {
  it('opens above the threshold and passes the signal', () => {
    const gate = new Gate(RATE, { thresholdDb: -50 })
    const { result, out } = run(gate, -30, blocksFor(20))
    expect(result.voice).toBe(true)
    expect(result.open).toBe(true)
    expect(rmsDb(out)).toBeCloseTo(-30, 0)
  })

  it('stays closed below the threshold', () => {
    const gate = new Gate(RATE, { thresholdDb: -50 })
    const { result, out } = run(gate, -70, blocksFor(50))
    expect(result.voice).toBe(false)
    expect(rmsDb(out)).toBeLessThan(-90)
  })

  it('holds the gate open after speech, then closes', () => {
    const gate = new Gate(RATE, { thresholdDb: -50, holdMs: 300 })
    run(gate, -30, blocksFor(50))
    expect(run(gate, -80, blocksFor(200)).result.voice).toBe(true)
    expect(run(gate, -80, blocksFor(200)).result.voice).toBe(false)
  })

  it('keeps the gate open inside the hysteresis band', () => {
    const gate = new Gate(RATE, { thresholdDb: -50, holdMs: 100 })
    run(gate, -30, blocksFor(20))
    const inBand = -50 - HYSTERESIS_DB / 2
    expect(run(gate, inBand, blocksFor(1000)).result.voice).toBe(true)
  })

  it('mutes regardless of level', () => {
    const gate = new Gate(RATE, { thresholdDb: -50, muted: true })
    const { result, out } = run(gate, -10, blocksFor(50))
    expect(result.voice).toBe(true)
    expect(result.open).toBe(false)
    expect(rmsDb(out)).toBeLessThan(-90)
  })
})

describe('Gate (push-to-talk and open)', () => {
  it('transmits only while the key is held', () => {
    const gate = new Gate(RATE, { mode: 'ptt', thresholdDb: -50 })
    expect(run(gate, -30, blocksFor(50)).result.open).toBe(false)
    gate.configure({ pttActive: true })
    const held = run(gate, -70, blocksFor(50))
    expect(held.result.open).toBe(true)
    expect(rmsDb(held.out)).toBeCloseTo(-70, 0)
    gate.configure({ pttActive: false })
    // The gain fades out with the release time constant, then stays closed.
    expect(run(gate, -30, blocksFor(500)).result.open).toBe(false)
    expect(rmsDb(run(gate, -30, blocksFor(300)).out)).toBeLessThan(-90)
  })

  it('always transmits in open mode', () => {
    const gate = new Gate(RATE, { mode: 'open' })
    const { result, out } = run(gate, -80, blocksFor(50))
    expect(result.open).toBe(true)
    expect(rmsDb(out)).toBeCloseTo(-80, 0)
  })

  it('ramps the gain instead of switching hard', () => {
    const gate = new Gate(RATE, { mode: 'open', attackMs: 5 })
    const out = new Float32Array(BLOCK)
    gate.process(tone(-20), out)
    expect(Math.abs(out[0])).toBeLessThan(Math.abs(out[BLOCK - 1]))
  })
})

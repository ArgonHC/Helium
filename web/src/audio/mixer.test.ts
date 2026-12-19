import { describe, expect, it } from 'vitest'
import { DUCK_GAIN, clampVolume, masterGain, streamGain } from './mixer'

describe('streamGain', () => {
  const none = new Map<string, number>()
  it('applies per-user volume and mute', () => {
    expect(streamGain('a', { volume: 100, muted: false }, none)).toBe(1)
    expect(streamGain('a', { volume: 150, muted: false }, none)).toBe(1.5)
    expect(streamGain('a', { volume: 100, muted: true }, none)).toBe(0)
    expect(streamGain(null, { volume: 100, muted: false }, none)).toBe(0)
  })

  it('ducks everyone except active priority speakers by 12 dB', () => {
    const priority = new Map([['boss', DUCK_GAIN]])
    expect(streamGain('boss', { volume: 100, muted: false }, priority)).toBe(1)
    expect(streamGain('a', { volume: 200, muted: false }, priority)).toBeCloseTo(2 * DUCK_GAIN)
    expect(20 * Math.log10(DUCK_GAIN)).toBeCloseTo(-12)
  })

  it('applies the strongest ducking of all active priority speakers', () => {
    const raid = 10 ** (-30 / 20)
    const priority = new Map([
      ['boss', DUCK_GAIN],
      ['leader', raid],
    ])
    expect(streamGain('boss', { volume: 100, muted: false }, priority)).toBe(1)
    expect(streamGain('leader', { volume: 100, muted: false }, priority)).toBe(1)
    expect(streamGain('a', { volume: 100, muted: false }, priority)).toBeCloseTo(raid)
  })
})

describe('masterGain and clampVolume', () => {
  it('silences when deafened', () => {
    expect(masterGain(true, 150)).toBe(0)
    expect(masterGain(false, 50)).toBe(0.5)
  })

  it('clamps to 0-200', () => {
    expect(clampVolume(-5)).toBe(0)
    expect(clampVolume(500)).toBe(200)
    expect(clampVolume(Number.NaN)).toBe(100)
  })
})

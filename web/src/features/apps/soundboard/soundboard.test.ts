import { describe, expect, it } from 'vitest'
import { cooldownLeft, filterSounds, formatSoundDuration, parseSoundboardSettings, soundGain, soundNameFromFile } from './settings'

describe('soundboard settings', () => {
  it('parses settings and falls back to defaults', () => {
    expect(parseSoundboardSettings({ cooldown_seconds: 5, max_duration_seconds: 20 })).toEqual({ cooldown_seconds: 5, max_duration_seconds: 20 })
    expect(parseSoundboardSettings(null)).toEqual({ cooldown_seconds: 3, max_duration_seconds: 10 })
    expect(parseSoundboardSettings({ cooldown_seconds: 0, max_duration_seconds: 99 })).toEqual({ cooldown_seconds: 3, max_duration_seconds: 10 })
    expect(parseSoundboardSettings({ cooldown_seconds: 2.5 })).toEqual({ cooldown_seconds: 3, max_duration_seconds: 10 })
  })
})

describe('soundboard helpers', () => {
  it('proposes names from file names', () => {
    expect(soundNameFromFile('air_horn-2.mp3')).toBe('air horn 2')
    expect(soundNameFromFile('Applaus.WAV')).toBe('Applaus')
    expect(soundNameFromFile('no extension')).toBe('no extension')
    expect(soundNameFromFile('a'.repeat(50) + '.ogg')).toHaveLength(32)
  })

  it('formats durations per language', () => {
    expect(formatSoundDuration(2612, 'en')).toBe('2.6 s')
    expect(formatSoundDuration(2612, 'de')).toBe('2,6 s')
    expect(formatSoundDuration(20, 'en')).toBe('0.1 s')
  })

  it('combines the sound volume with the own volume', () => {
    expect(soundGain(100, 100)).toBe(1)
    expect(soundGain(80, 50)).toBeCloseTo(0.4)
    expect(soundGain(100, 0)).toBe(0)
    expect(soundGain(150, -5)).toBe(0)
  })

  it('counts the cooldown in whole seconds', () => {
    expect(cooldownLeft(10_000, 7_100)).toBe(3)
    expect(cooldownLeft(10_000, 10_000)).toBe(0)
    expect(cooldownLeft(0, 5_000)).toBe(0)
  })

  it('filters sounds by every word', () => {
    const sounds = [{ name: 'Air horn' }, { name: 'Applause' }, { name: 'Sad trombone' }]
    expect(filterSounds(sounds, '')).toEqual(sounds)
    expect(filterSounds(sounds, 'HORN air')).toEqual([{ name: 'Air horn' }])
    expect(filterSounds(sounds, 'a')).toHaveLength(3)
    expect(filterSounds(sounds, 'x')).toEqual([])
  })
})

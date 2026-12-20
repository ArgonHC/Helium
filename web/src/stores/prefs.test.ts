import { beforeEach, describe, expect, it, vi } from 'vitest'
import { getClientSettings, getVolumes } from '../api/me'
import { DEFAULT_DEVICE, DEFAULT_SYNCED, sanitizeDevice, sanitizeSynced, usePrefs } from './prefs'

vi.mock('../api/me', () => ({
  getClientSettings: vi.fn(),
  getVolumes: vi.fn(),
  putClientSettings: vi.fn(async () => undefined),
  putVolume: vi.fn(async () => undefined),
}))

describe('sanitizeSynced', () => {
  it('returns defaults for garbage', () => {
    expect(sanitizeSynced(null)).toEqual(DEFAULT_SYNCED)
    expect(sanitizeSynced('x')).toEqual(DEFAULT_SYNCED)
    expect(sanitizeSynced([1, 2])).toEqual(DEFAULT_SYNCED)
  })

  it('keeps valid values and clamps numbers', () => {
    const out = sanitizeSynced({
      inputMode: 'ptt',
      vadThresholdDb: -200,
      vadHoldMs: 99999,
      pttKey: 'Key:KeyV',
      outputVolume: 150.6,
      soundPack: 'soft',
      noiseSuppression: 'browser',
      echoCancellation: false,
    })
    expect(out).toMatchObject({
      inputMode: 'ptt',
      vadThresholdDb: -90,
      vadHoldMs: 2000,
      pttKey: 'Key:KeyV',
      outputVolume: 151,
      soundPack: 'soft',
      noiseSuppression: 'browser',
      echoCancellation: false,
    })
  })

  it('rejects unknown enum values and wrong types', () => {
    const out = sanitizeSynced({ inputMode: 'always', soundPack: 'loud', messageSounds: 'yes', inputGain: Number.NaN, pttKey: 'x'.repeat(65) })
    expect(out.inputMode).toBe('vad')
    expect(out.soundPack).toBe('classic')
    expect(out.messageSounds).toBe(true)
    expect(out.inputGain).toBe(100)
    expect(out.pttKey).toBeNull()
  })
})

describe('sanitizeDevice', () => {
  it('falls back to the default devices', () => {
    expect(sanitizeDevice(undefined)).toEqual(DEFAULT_DEVICE)
    expect(sanitizeDevice({ inputDeviceId: '', outputDeviceId: 'abc', companionEnabled: 1 })).toEqual({
      ...DEFAULT_DEVICE,
      outputDeviceId: 'abc',
    })
  })

  it('keeps only valid hotkeys', () => {
    const d = sanitizeDevice({ hotkeyMute: 'key:F9', hotkeyDeafen: 'key:F9; rm' })
    expect(d.hotkeyMute).toBe('key:F9')
    expect(d.hotkeyDeafen).toBe('')
  })

  it('accepts only known themes', () => {
    expect(sanitizeDevice({ theme: 'light' }).theme).toBe('light')
    expect(sanitizeDevice({ theme: 'neon' }).theme).toBe('system')
  })
})

describe('usePrefs.load', () => {
  beforeEach(() => {
    usePrefs.setState({ synced: { ...DEFAULT_SYNCED, inputMode: 'ptt', pttKey: 'Key:KeyV' }, volumes: {}, loaded: false })
    vi.mocked(getVolumes).mockResolvedValue([{ user_id: 'u2', volume: 250, muted: true }])
  })

  it('keeps the local settings when the account has none', async () => {
    vi.mocked(getClientSettings).mockResolvedValue({})
    await usePrefs.getState().load()
    expect(usePrefs.getState().synced).toMatchObject({ inputMode: 'ptt', pttKey: 'Key:KeyV' })
    expect(usePrefs.getState().volumes).toEqual({ u2: { volume: 200, muted: true } })
    expect(usePrefs.getState().loaded).toBe(true)
  })

  it('applies the settings stored in the account', async () => {
    vi.mocked(getClientSettings).mockResolvedValue({ audio: { inputMode: 'vad', soundPack: 'soft' } })
    await usePrefs.getState().load()
    expect(usePrefs.getState().synced).toEqual({ ...DEFAULT_SYNCED, soundPack: 'soft' })
  })
})

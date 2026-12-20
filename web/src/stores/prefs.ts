// Client preferences. Account-wide settings are stored on the server
// (/api/users/me/settings) and cached locally; device choices, the
// companion pairing token and the desktop app's hotkeys stay on this device.

import { create } from 'zustand'
import { getClientSettings, getVolumes, putClientSettings, putVolume } from '../api/me'
import type { NoiseSuppression } from '../audio/engine'
import { clampVolume, type UserVolume } from '../audio/mixer'
import { parseBinding, serializeBinding } from '../audio/ptt'
import type { SoundPack } from '../audio/sounds'

export type InputMode = 'vad' | 'ptt'
export type Theme = 'system' | 'dark' | 'light'

export interface SyncedPrefs {
  inputMode: InputMode
  vadThresholdDb: number
  vadHoldMs: number
  pttKey: string | null
  pttReleaseMs: number
  noiseSuppression: NoiseSuppression
  echoCancellation: boolean
  autoGainControl: boolean
  inputGain: number
  outputVolume: number
  soundPack: SoundPack
  soundVolume: number
  messageSounds: boolean
  desktopNotifications: boolean
  /** Volume of soundboard sounds others play (0 = off). */
  soundboardVolume: number
}

export interface DevicePrefs {
  inputDeviceId: string
  outputDeviceId: string
  cameraDeviceId: string
  companionEnabled: boolean
  companionToken: string
  /** Desktop app: global hotkeys that toggle mute and deafen (serialized bindings, '' = none). */
  hotkeyMute: string
  hotkeyDeafen: string
  theme: Theme
}

export const DEFAULT_SYNCED: SyncedPrefs = {
  inputMode: 'vad',
  vadThresholdDb: -50,
  vadHoldMs: 300,
  pttKey: null,
  pttReleaseMs: 200,
  noiseSuppression: 'rnnoise',
  echoCancellation: true,
  autoGainControl: true,
  inputGain: 100,
  outputVolume: 100,
  soundPack: 'classic',
  soundVolume: 70,
  messageSounds: true,
  desktopNotifications: true,
  soundboardVolume: 80,
}

export const DEFAULT_DEVICE: DevicePrefs = {
  inputDeviceId: 'default',
  outputDeviceId: 'default',
  cameraDeviceId: 'default',
  companionEnabled: false,
  companionToken: '',
  hotkeyMute: '',
  hotkeyDeafen: '',
  theme: 'system',
}

const SYNCED_KEY = 'helium.prefs'
const DEVICE_KEY = 'helium.device'

function clamp(v: unknown, min: number, max: number, fallback: number): number {
  return typeof v === 'number' && Number.isFinite(v) ? Math.min(max, Math.max(min, Math.round(v))) : fallback
}

function oneOf<T extends string>(v: unknown, values: readonly T[], fallback: T): T {
  return typeof v === 'string' && (values as readonly string[]).includes(v) ? (v as T) : fallback
}

function bool(v: unknown, fallback: boolean): boolean {
  return typeof v === 'boolean' ? v : fallback
}

/** Validates untrusted stored data against the schema, filling defaults. */
export function sanitizeSynced(raw: unknown): SyncedPrefs {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const d = DEFAULT_SYNCED
  return {
    inputMode: oneOf(r.inputMode, ['vad', 'ptt'] as const, d.inputMode),
    vadThresholdDb: clamp(r.vadThresholdDb, -90, -10, d.vadThresholdDb),
    vadHoldMs: clamp(r.vadHoldMs, 50, 2000, d.vadHoldMs),
    pttKey: typeof r.pttKey === 'string' && r.pttKey.length <= 64 ? r.pttKey : null,
    pttReleaseMs: clamp(r.pttReleaseMs, 0, 2000, d.pttReleaseMs),
    noiseSuppression: oneOf(r.noiseSuppression, ['rnnoise', 'browser', 'off'] as const, d.noiseSuppression),
    echoCancellation: bool(r.echoCancellation, d.echoCancellation),
    autoGainControl: bool(r.autoGainControl, d.autoGainControl),
    inputGain: clamp(r.inputGain, 0, 200, d.inputGain),
    outputVolume: clamp(r.outputVolume, 0, 200, d.outputVolume),
    soundPack: oneOf(r.soundPack, ['classic', 'soft', 'off'] as const, d.soundPack),
    soundVolume: clamp(r.soundVolume, 0, 100, d.soundVolume),
    messageSounds: bool(r.messageSounds, d.messageSounds),
    desktopNotifications: bool(r.desktopNotifications, d.desktopNotifications),
    soundboardVolume: clamp(r.soundboardVolume, 0, 100, d.soundboardVolume),
  }
}

function hotkey(v: unknown): string {
  const b = typeof v === 'string' ? parseBinding(v) : null
  return b ? serializeBinding(b) : ''
}

export function sanitizeDevice(raw: unknown): DevicePrefs {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const id = (v: unknown) => (typeof v === 'string' && v.length > 0 && v.length <= 256 ? v : 'default')
  return {
    inputDeviceId: id(r.inputDeviceId),
    outputDeviceId: id(r.outputDeviceId),
    cameraDeviceId: id(r.cameraDeviceId),
    companionEnabled: bool(r.companionEnabled, false),
    companionToken: typeof r.companionToken === 'string' && r.companionToken.length <= 128 ? r.companionToken : '',
    hotkeyMute: hotkey(r.hotkeyMute),
    hotkeyDeafen: hotkey(r.hotkeyDeafen),
    theme: oneOf(r.theme, ['system', 'dark', 'light'] as const, 'system'),
  }
}

function readLocal(key: string): unknown {
  try {
    const v = localStorage.getItem(key)
    return v ? (JSON.parse(v) as unknown) : null
  } catch {
    return null
  }
}

function writeLocal(key: string, value: unknown): void {
  try {
    localStorage.setItem(key, JSON.stringify(value))
  } catch {
    // Storage full or disabled: preferences still apply for this session.
  }
}

interface PrefsState {
  synced: SyncedPrefs
  device: DevicePrefs
  volumes: Record<string, UserVolume>
  loaded: boolean
  /** Loads account preferences and volume overrides after sign-in. */
  load: () => Promise<void>
  update: (patch: Partial<SyncedPrefs>) => void
  updateDevice: (patch: Partial<DevicePrefs>) => void
  setVolume: (userId: string, volume: UserVolume) => void
  reset: () => void
}

let saveTimer: ReturnType<typeof setTimeout> | undefined
const volumeTimers = new Map<string, ReturnType<typeof setTimeout>>()

export const usePrefs = create<PrefsState>((set, get) => ({
  synced: sanitizeSynced(readLocal(SYNCED_KEY)),
  device: sanitizeDevice(readLocal(DEVICE_KEY)),
  volumes: {},
  loaded: false,

  async load() {
    const [settings, volumes] = await Promise.all([getClientSettings(), getVolumes()])
    // An account without stored preferences keeps what this device has; the
    // next change uploads it.
    const remote = 'audio' in settings ? settings.audio : undefined
    const synced = remote === undefined ? get().synced : sanitizeSynced(remote)
    writeLocal(SYNCED_KEY, synced)
    const map: Record<string, UserVolume> = {}
    for (const v of volumes) map[v.user_id] = { volume: clampVolume(v.volume), muted: v.muted }
    set({ synced, volumes: map, loaded: true })
  },

  update(patch) {
    const synced = sanitizeSynced({ ...get().synced, ...patch })
    set({ synced })
    writeLocal(SYNCED_KEY, synced)
    clearTimeout(saveTimer)
    saveTimer = setTimeout(() => {
      putClientSettings({ audio: get().synced }).catch((err: unknown) => console.warn('saving preferences failed', err))
    }, 800)
  },

  updateDevice(patch) {
    const device = sanitizeDevice({ ...get().device, ...patch })
    set({ device })
    writeLocal(DEVICE_KEY, device)
  },

  setVolume(userId, volume) {
    const v = { volume: clampVolume(volume.volume), muted: volume.muted }
    set({ volumes: { ...get().volumes, [userId]: v } })
    clearTimeout(volumeTimers.get(userId))
    volumeTimers.set(
      userId,
      setTimeout(() => {
        volumeTimers.delete(userId)
        putVolume(userId, v.volume, v.muted).catch((err: unknown) => console.warn('saving volume failed', err))
      }, 500),
    )
  },

  reset() {
    clearTimeout(saveTimer)
    for (const t of volumeTimers.values()) clearTimeout(t)
    volumeTimers.clear()
    set({ volumes: {}, loaded: false })
  },
}))

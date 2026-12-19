// Soundboard: settings, limits and pure helpers shared by the voice panel,
// the sound library and the admin form. The server checks every request.

export const SOUNDBOARD_APP = 'soundboard'
export const SOUND_PLAY = 'play'
export const SOUND_MANAGE = 'manage'

export const MAX_SOUNDS = 100
export const MAX_SOUND_BYTES = 4 * 1024 * 1024
export const MAX_SOUND_NAME = 32
export const MIN_COOLDOWN = 1
export const MAX_COOLDOWN = 60
export const MIN_SOUND_SECONDS = 1
export const MAX_SOUND_SECONDS = 30
export const DEFAULT_SOUND_VOLUME = 100

/** File types the server accepts (browsers decode all of them). */
export const SOUND_ACCEPT = '.mp3,.ogg,.oga,.opus,.wav,audio/mpeg,audio/ogg,audio/opus,audio/wav,audio/x-wav'

export interface SoundboardSettings {
  cooldown_seconds: number
  max_duration_seconds: number
}

export const DEFAULT_SOUNDBOARD_SETTINGS: SoundboardSettings = { cooldown_seconds: 3, max_duration_seconds: 10 }

function int(v: unknown, min: number, max: number, fallback: number): number {
  return typeof v === 'number' && Number.isInteger(v) && v >= min && v <= max ? v : fallback
}

export function parseSoundboardSettings(raw: unknown): SoundboardSettings {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const d = DEFAULT_SOUNDBOARD_SETTINGS
  return {
    cooldown_seconds: int(r.cooldown_seconds, MIN_COOLDOWN, MAX_COOLDOWN, d.cooldown_seconds),
    max_duration_seconds: int(r.max_duration_seconds, MIN_SOUND_SECONDS, MAX_SOUND_SECONDS, d.max_duration_seconds),
  }
}

/** A sound name proposed from a file name ("air_horn-2.mp3" → "air horn 2"). */
export function soundNameFromFile(fileName: string): string {
  const base = fileName.replace(/\.[a-z0-9]{1,5}$/i, '')
  return base
    .replace(/[_\-.]+/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
    .slice(0, MAX_SOUND_NAME)
}

/** Duration in seconds with one decimal ("2.6 s" / "2,6 s"). */
export function formatSoundDuration(ms: number, language: string): string {
  const n = new Intl.NumberFormat(language, { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(Math.max(ms, 100) / 1000)
  return `${n} s`
}

/** Gain of a sound: its own volume times the listener's soundboard volume. */
export function soundGain(soundVolume: number, localVolume: number): number {
  const clamp = (v: number) => Math.min(100, Math.max(0, v)) / 100
  return clamp(soundVolume) * clamp(localVolume)
}

/** Seconds left until the next sound may be played (0: ready). */
export function cooldownLeft(until: number, now: number): number {
  return until > now ? Math.ceil((until - now) / 1000) : 0
}

/** Sounds whose name contains every word of the query (case-insensitive). */
export function filterSounds<T extends { name: string }>(sounds: T[], query: string): T[] {
  const words = query.toLocaleLowerCase().split(/\s+/).filter(Boolean)
  if (words.length === 0) return sounds
  return sounds.filter((s) => {
    const name = s.name.toLocaleLowerCase()
    return words.every((w) => name.includes(w))
  })
}

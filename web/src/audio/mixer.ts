// Pure gain calculations for received audio: per-user volume (0-200 %),
// local mute, deafen and priority-speaker ducking.

/** Ducked speakers are attenuated by 12 dB. */
export const DUCK_GAIN = 10 ** (-12 / 20)
/** Time constants for setTargetAtTime (~3τ to settle): 100 ms down, 400 ms up. */
export const DUCK_DOWN_TAU = 0.1 / 3
export const DUCK_UP_TAU = 0.4 / 3

export interface UserVolume {
  /** 0-200 (percent). */
  volume: number
  muted: boolean
}

export const DEFAULT_VOLUME: UserVolume = { volume: 100, muted: false }

export function clampVolume(v: number): number {
  if (!Number.isFinite(v)) return 100
  return Math.min(200, Math.max(0, Math.round(v)))
}

/**
 * Gain of a received stream of `userId` while the users in `priority` are
 * speaking with priority. `priority` maps each active priority speaker to
 * the gain applied to everyone else (the strongest ducking wins). Priority
 * speakers themselves are never ducked.
 */
export function streamGain(userId: string | null, vol: UserVolume, priority: ReadonlyMap<string, number>): number {
  if (!userId || vol.muted) return 0
  const base = clampVolume(vol.volume) / 100
  if (priority.size > 0 && !priority.has(userId)) return base * Math.min(...priority.values())
  return base
}

/** Master output gain: deafened → 0, otherwise the output volume (0-200 %). */
export function masterGain(deafened: boolean, outputVolume: number): number {
  return deafened ? 0 : clampVolume(outputVolume) / 100
}

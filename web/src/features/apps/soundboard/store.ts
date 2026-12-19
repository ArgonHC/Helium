// Soundboard state: the server's sounds (loaded while the member may play or
// manage them, reloaded after soundboard.sounds), who is playing what, and
// the own cooldown. Sounds played in the own voice channel are played here.

import { create } from 'zustand'
import { listSounds, playSound, type Sound } from '../../../api/apps'
import { socket } from '../../../api/socket'
import { usePrefs } from '../../../stores/prefs'
import { useRealtime } from '../../../stores/realtime'
import { useVoice } from '../../../stores/voice'
import { appAllowed } from '../apps'
import { forgetClips, playClip, stopClips } from './player'
import { parseSoundboardSettings, SOUND_MANAGE, SOUND_PLAY, SOUNDBOARD_APP, soundGain, type SoundboardSettings } from './settings'

export interface PlayingSound {
  soundId: string
  name: string
  emoji: string | null
  until: number
}

interface SoundboardState {
  sounds: Sound[]
  /** When the list was loaded (0: not loaded). */
  loadedAt: number
  loadFailed: boolean
  /** User id → the sound they are playing. */
  playing: Record<string, PlayingSound>
  /** The own cooldown ends at this time (ms). */
  cooldownUntil: number
}

export const useSoundboard = create<SoundboardState>(() => ({ sounds: [], loadedAt: 0, loadFailed: false, playing: {}, cooldownUntil: 0 }))

/** Signed URLs expire; lists older than this are loaded again on use. */
const MAX_LIST_AGE = 30 * 60_000

function allowed(perm: string): boolean {
  const s = useRealtime.getState()
  const self = s.selfId ? s.users[s.selfId] : undefined
  const timedOut = !!self?.timeout_until && Date.parse(self.timeout_until) > Date.now()
  return appAllowed(s.apps[SOUNDBOARD_APP], perm, self?.role_ids ?? [], s.permissions, timedOut)
}

let generation = 0

/** Reloads the sounds, or clears them while the member cannot use them. */
export function reloadSounds(): void {
  const gen = ++generation
  if (!allowed(SOUND_PLAY) && !allowed(SOUND_MANAGE)) {
    useSoundboard.setState({ sounds: [], loadedAt: 0, loadFailed: false })
    forgetClips(new Set())
    return
  }
  listSounds().then(
    (sounds) => {
      if (gen !== generation) return
      useSoundboard.setState({ sounds, loadedAt: Date.now(), loadFailed: false })
      forgetClips(new Set(sounds.map((s) => s.id)))
    },
    (err: unknown) => {
      if (gen !== generation) return
      useSoundboard.setState({ loadFailed: true })
      console.warn('loading sounds failed', err)
    },
  )
}

/** Loads the sounds if they are missing or old (opening the soundboard). */
export function ensureSounds(): void {
  const { loadedAt } = useSoundboard.getState()
  if (loadedAt === 0 || Date.now() - loadedAt > MAX_LIST_AGE) reloadSounds()
}

const clearTimers = new Map<string, ReturnType<typeof setTimeout>>()

function markPlaying(userId: string, sound: Sound): void {
  const until = Date.now() + sound.duration_ms
  useSoundboard.setState((s) => ({ playing: { ...s.playing, [userId]: { soundId: sound.id, name: sound.name, emoji: sound.emoji, until } } }))
  clearTimeout(clearTimers.get(userId))
  clearTimers.set(
    userId,
    setTimeout(() => {
      clearTimers.delete(userId)
      useSoundboard.setState((s) => {
        if (s.playing[userId]?.until !== until) return s
        const playing = { ...s.playing }
        delete playing[userId]
        return { playing }
      })
    }, sound.duration_ms + 100),
  )
}

/** Plays a sound in the own voice channel and starts the cooldown. */
export async function playInChannel(sound: Sound, settings: SoundboardSettings): Promise<void> {
  await playSound(sound.id)
  useSoundboard.setState({ cooldownUntil: Date.now() + settings.cooldown_seconds * 1000 })
}

/** Plays a sound only on this device. */
export function previewSound(sound: Sound): Promise<void> {
  return playClip(sound, soundGain(sound.volume, Math.max(usePrefs.getState().synced.soundboardVolume, 50)), 'cue')
}

// The realtime store applies ready/apps.update first (connection.ts).
socket.events.on('ready', () => queueMicrotask(reloadSounds))
socket.events.on('apps.update', () => queueMicrotask(reloadSounds))
socket.events.on('soundboard.sounds', () => {
  if (useSoundboard.getState().loadedAt !== 0 || allowed(SOUND_PLAY) || allowed(SOUND_MANAGE)) reloadSounds()
})
socket.events.on('soundboard.play', ({ channel_id, user_id, sound }) => {
  markPlaying(user_id, sound)
  if (useVoice.getState().channelId !== channel_id) return
  const gain = soundGain(sound.volume, usePrefs.getState().synced.soundboardVolume)
  playClip(sound, gain, 'voice').catch((err: unknown) => console.warn('playing sound failed', err))
})

// Leaving or switching the voice channel stops its sounds.
useVoice.subscribe((s, prev) => {
  if (s.channelId !== prev.channelId) stopClips()
})

/** The Soundboard settings while the app is enabled, else null. */
export function useSoundboardSettings(): SoundboardSettings | null {
  const settings = useRealtime((s) => s.apps[SOUNDBOARD_APP]?.settings)
  const enabled = useRealtime((s) => !!s.apps[SOUNDBOARD_APP])
  return enabled ? parseSoundboardSettings(settings) : null
}

/** The sound a member is playing right now, or null. */
export function usePlayingSound(userId: string): PlayingSound | null {
  return useSoundboard((s) => s.playing[userId] ?? null)
}

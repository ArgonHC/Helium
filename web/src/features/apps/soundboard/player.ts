// Plays soundboard sounds on this device: downloads and decodes each sound
// once, plays at most a few at the same time and stops them on request.

import type { Sound } from '../../../api/apps'
import { audioEngine } from '../../../audio/engine'

const MAX_PLAYING = 4

const buffers = new Map<string, Promise<AudioBuffer>>()
const playing: { stop: () => void }[] = []

function load(sound: Sound, ctx: AudioContext): Promise<AudioBuffer> {
  let p = buffers.get(sound.id)
  if (!p) {
    p = fetch(sound.url, { credentials: 'same-origin' })
      .then((res) => {
        if (!res.ok) throw new Error(`sound download failed (${res.status})`)
        return res.arrayBuffer()
      })
      .then((data) => ctx.decodeAudioData(data))
    buffers.set(sound.id, p)
    p.catch(() => buffers.delete(sound.id))
  }
  return p
}

/**
 * Plays a sound. The voice bus is used for sounds played in the channel
 * (silent while deafened), the cue bus for previews.
 */
export async function playClip(sound: Sound, gain: number, bus: 'voice' | 'cue'): Promise<void> {
  if (gain <= 0) return
  const ctx = bus === 'cue' ? await audioEngine.ensureContext() : audioEngine.context
  if (!ctx) return
  const buffer = await load(sound, ctx)
  while (playing.length >= MAX_PLAYING) playing.shift()?.stop()
  const entry = { stop: () => undefined as void }
  const stop = audioEngine.playClip(buffer, gain, bus, () => {
    const i = playing.indexOf(entry)
    if (i >= 0) playing.splice(i, 1)
  })
  if (!stop) return
  entry.stop = stop
  playing.push(entry)
}

/** Stops every sound that is playing on this device. */
export function stopClips(): void {
  for (const p of playing.splice(0)) p.stop()
}

/** Drops downloaded sounds that no longer exist. */
export function forgetClips(keep: Set<string>): void {
  for (const id of buffers.keys()) if (!keep.has(id)) buffers.delete(id)
}

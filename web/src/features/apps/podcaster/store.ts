// Podcaster state: the running recordings of the channels the member can
// see (loaded on connect, kept current by podcaster.recording). Whoever is
// in a recorded voice channel hears a tone and sees a notice when the
// recording starts, when they join it and when it ends.

import { create } from 'zustand'
import { listActiveRecordings, type ActiveRecording, type RecordingEvent } from '../../../api/apps'
import { socket } from '../../../api/socket'
import { audioEngine } from '../../../audio/engine'
import type { Cue } from '../../../audio/sounds'
import { displayName, useRealtime } from '../../../stores/realtime'
import { toast } from '../../../stores/toasts'
import { useVoice } from '../../../stores/voice'
import { parsePodcasterSettings, PODCASTER_APP, type PodcasterSettings } from './settings'

interface PodcasterState {
  /** Channel id → its running recording. */
  active: Record<string, ActiveRecording>
  /** Bumped when the recordings list changed (podcaster.recordings). */
  listVersion: number
}

export const usePodcaster = create<PodcasterState>(() => ({ active: {}, listVersion: 0 }))

let generation = 0

/** Loads the running recordings, or clears them while the app is off. */
export function reloadActive(): void {
  const gen = ++generation
  if (!useRealtime.getState().apps[PODCASTER_APP]) {
    usePodcaster.setState({ active: {} })
    return
  }
  listActiveRecordings().then(
    (list) => {
      if (gen !== generation) return
      usePodcaster.setState({ active: Object.fromEntries(list.map((r) => [r.channel_id, r])) })
      announceCurrent()
    },
    (err: unknown) => console.warn('loading recordings failed', err),
  )
}

function notice(cue: Cue): void {
  audioEngine
    .ensureContext()
    .then(() => audioEngine.sounds.notice(cue))
    .catch((err: unknown) => console.warn('playing the recording notice failed', err))
}

function userName(id: string | null | undefined): string {
  return displayName(id ? useRealtime.getState().users[id] : null)
}

// Recordings already announced in the current voice channel, so that a
// reconnect does not play the tone again.
const announced = new Set<string>()

/** Plays the tone if the own voice channel is recorded and it was not announced. */
function announceCurrent(): void {
  const channelId = useVoice.getState().channelId
  const rec = channelId ? usePodcaster.getState().active[channelId] : undefined
  if (!rec || announced.has(rec.id)) return
  announced.add(rec.id)
  notice('recordStart')
  toast('apps.podcaster.noticeJoined', 'warning', { name: userName(rec.started_by) })
}

function applyEvent(ev: RecordingEvent): void {
  const mine = useVoice.getState().channelId === ev.channel_id
  usePodcaster.setState((s) => {
    const active = { ...s.active }
    if (ev.recording) active[ev.channel_id] = ev.recording
    else delete active[ev.channel_id]
    return { active }
  })
  if (!mine) return
  if (ev.recording) {
    if (announced.has(ev.recording.id)) return
    announced.add(ev.recording.id)
    notice('recordStart')
    toast('apps.podcaster.noticeStarted', 'warning', { name: userName(ev.recording.started_by) })
  } else {
    notice('recordStop')
    toast(`apps.podcaster.noticeEnded.${ev.reason ?? 'stopped'}`, 'info', { name: userName(ev.stopped_by) })
  }
}

// The realtime store applies ready/apps.update first (connection.ts).
socket.events.on('ready', () => queueMicrotask(reloadActive))
socket.events.on('apps.update', () => queueMicrotask(reloadActive))
socket.events.on('podcaster.recording', applyEvent)
socket.events.on('podcaster.recordings', () => usePodcaster.setState((s) => ({ listVersion: s.listVersion + 1 })))

// Joining a recorded channel announces the recording; leaving forgets what
// was announced, so that coming back announces it again.
useVoice.subscribe((s, prev) => {
  if (s.channelId === prev.channelId) return
  announced.clear()
  announceCurrent()
})

/** The Podcaster settings while the app is enabled, else null. */
export function usePodcasterSettings(): PodcasterSettings | null {
  const settings = useRealtime((s) => s.apps[PODCASTER_APP]?.settings)
  const enabled = useRealtime((s) => !!s.apps[PODCASTER_APP])
  return enabled ? parsePodcasterSettings(settings) : null
}

/** The running recording of a channel, or null. */
export function useChannelRecording(channelId: string | null | undefined): ActiveRecording | null {
  return usePodcaster((s) => (channelId ? (s.active[channelId] ?? null) : null))
}

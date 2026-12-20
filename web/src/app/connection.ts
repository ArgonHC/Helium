// Connects the WebSocket while signed in and feeds its events into the
// stores. Voice and call events are handled by their own stores.

import { listEmojis } from '../api/emojis'
import '../features/apps/raid/store'
import '../features/apps/wow/store'
import '../features/apps/podcaster/store'
import '../features/apps/soundboard/store'
import { socket } from '../api/socket'
import { useBanners } from '../stores/banners'
import { useEvents } from '../stores/events'
import { useMessages } from '../stores/messages'
import { usePrefs } from '../stores/prefs'
import { useRealtime } from '../stores/realtime'
import { onSessionTeardown, useSession } from '../stores/session'
import { toast } from '../stores/toasts'
import { announceEvent, announceMessage } from './notify'

const STATE_EVENTS = [
  'ready',
  'presence.update',
  'user.updated',
  'user.deleted',
  'channels.update',
  'roles.update',
  'emojis.update',
  'server.update',
  'voice.state',
  'voice.left',
  'typing.start',
  'message.created',
  'read_state.updated',
  'dm.created',
  'dm.read',
  'apps.update',
  'admin.update_available',
] as const

let started = false
let tickTimer: ReturnType<typeof setInterval> | undefined
let emojiTimer: ReturnType<typeof setInterval> | undefined
let readyCount = 0

for (const type of STATE_EVENTS) {
  socket.events.on(type, (payload) => useRealtime.getState().apply(type, payload))
}

socket.events.on('ready', () => {
  readyCount++
  // Events may have been missed while disconnected: reload visible history.
  if (readyCount > 1) useMessages.getState().invalidate()
})
socket.events.on('message.created', (m) => {
  useMessages.getState().applyCreated(m)
  announceMessage(m)
})
socket.events.on('message.updated', (m) => useMessages.getState().applyUpdated(m))
socket.events.on('message.deleted', (d) => useMessages.getState().applyDeleted(d))
socket.events.on('reaction.added', (r) => useMessages.getState().applyReaction(r, true))
socket.events.on('reaction.removed', (r) => useMessages.getState().applyReaction(r, false))
socket.events.on('event.updated', (e) => useEvents.getState().upsert(e))
socket.events.on('event.deleted', (d) => useEvents.getState().remove(d.id))
socket.events.on('event.reminder', (e) => {
  useEvents.getState().upsert(e)
  announceEvent(e)
})
socket.events.on('banners.update', (v) => useBanners.getState().apply(v))
socket.events.on('status', (s) => useRealtime.getState().setStatus(s))
socket.events.on('session.revoked', () => toast('session.revoked', 'warning'))

/** Signed file URLs last one to two hours: renew the emoji images in time. */
const EMOJI_RENEW_MS = 45 * 60_000

function renewEmojiUrls(): void {
  if (Object.keys(useRealtime.getState().emojis).length === 0) return
  listEmojis().then(
    (list) => useRealtime.getState().setEmojis(list),
    () => undefined,
  )
}

/** Starts the realtime connection for the signed-in user. */
export function startRealtime(): void {
  if (started) return
  started = true
  readyCount = 0
  socket.start()
  tickTimer = setInterval(() => useRealtime.getState().tick(), 2000)
  emojiTimer = setInterval(renewEmojiUrls, EMOJI_RENEW_MS)
  usePrefs
    .getState()
    .load()
    .catch((err: unknown) => console.warn('loading preferences failed', err))
}

/** Stops the connection and clears all per-user state. */
export function stopRealtime(): void {
  if (!started) return
  started = false
  clearInterval(tickTimer)
  clearInterval(emojiTimer)
  socket.stop()
  useRealtime.getState().reset()
  useMessages.getState().reset()
  useEvents.getState().reset()
  useBanners.getState().reset()
  usePrefs.getState().reset()
}

onSessionTeardown(stopRealtime)

/**
 * Closes the connection while a mobile app is in the background and reopens
 * it on return. The server pushes notifications only to users without a
 * live connection, so the phone's push service takes over meanwhile.
 */
export function pauseRealtime(paused: boolean): void {
  if (!started) return
  if (paused) socket.stop()
  else socket.start()
}

/** Reports idle presence after 10 minutes without input. */
const IDLE_AFTER_MS = 10 * 60_000
let idle = false
let idleTimer: ReturnType<typeof setTimeout> | undefined

function markActive(): void {
  if (idle && started) socket.send('presence.idle', { idle: false })
  idle = false
  clearTimeout(idleTimer)
  idleTimer = setTimeout(() => {
    idle = true
    if (started) socket.send('presence.idle', { idle: true })
  }, IDLE_AFTER_MS)
}

if (typeof window !== 'undefined') {
  for (const ev of ['pointerdown', 'keydown', 'wheel', 'touchstart'] as const) {
    window.addEventListener(ev, markActive, { passive: true })
  }
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') markActive()
  })
  markActive()
}

/** Keeps the connection in step with the session. */
useSession.subscribe((s, prev) => {
  const active = s.status === 'authenticated' && !s.mfaEnrollmentRequired
  const wasActive = prev.status === 'authenticated' && !prev.mfaEnrollmentRequired
  if (active && !wasActive) startRealtime()
  else if (!active && wasActive) stopRealtime()
})

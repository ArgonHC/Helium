// Sounds and desktop notifications for new messages while the app is open.
// Web Push only reaches users without a live connection (docs/api.md), so
// this module covers everyone who is online, following the "message sounds"
// and "desktop notifications" preferences, the conversation's notification
// level and mute, and the quiet hours.

import type { EventView, MessageView } from '../api/types'
import { audioEngine } from '../audio/engine'
import i18n from '../i18n'
import { formatTime } from '../lib/format'
import { markdownToText } from '../lib/markdown'
import { appInForeground, nativeNotifications, showAppNotification } from '../native'
import { useMessages } from '../stores/messages'
import { usePrefs } from '../stores/prefs'
import { authorName, displayName, roleName, useRealtime } from '../stores/realtime'
import { useSession } from '../stores/session'
import { useToasts } from '../stores/toasts'
import { conversationOf, decideNotification, inQuietHours, isMuted } from './notifyRules'

const BODY_MAX = 160

function attentive(): boolean {
  return typeof document !== 'undefined' && document.visibilityState === 'visible' && document.hasFocus() && appInForeground()
}

function trimBody(text: string): string {
  return text.length > BODY_MAX ? `${text.slice(0, BODY_MAX - 1)}…` : text
}

/** The server icon when the server has one, else the Helium app icon. */
function notificationIcon(): string {
  return useRealtime.getState().server?.icon_url ?? '/icons/icon-192.png'
}

async function showDesktopNotification(msg: MessageView): Promise<void> {
  if (!nativeNotifications && (typeof Notification === 'undefined' || Notification.permission !== 'granted')) return
  const rt = useRealtime.getState()
  const author = authorName(msg, rt.users)
  const channel = msg.channel_id ? rt.channels[msg.channel_id] : undefined
  const title = channel ? i18n.t('notifications.inChannel', { name: author, channel: channel.name }) : author
  const text = markdownToText(
    msg.content,
    (id) => displayName(rt.users[id]),
    (id) => roleName(rt.roles[id]),
  )
  const body = text || (msg.attachments.length > 0 ? i18n.t('notifications.attachment', { count: msg.attachments.length }) : '')
  const path = msg.channel_id ? `/channels/${msg.channel_id}?message=${msg.id}` : `/dms/${msg.dm_id ?? ''}?message=${msg.id}`
  // The mobile and desktop apps show notifications through the system.
  if (await showAppNotification({ title, body: trimBody(body), tag: conversationOf(msg) ?? msg.id, url: path })) return
  const options: NotificationOptions = {
    body: trimBody(body),
    tag: conversationOf(msg) ?? msg.id,
    icon: notificationIcon(),
    badge: '/icons/badge-96.png',
    data: { url: path, kind: 'message' },
  }
  // Service worker notifications work on every platform (mobile browsers
  // refuse the constructor) and reuse the worker's click handling.
  const reg = 'serviceWorker' in navigator ? await navigator.serviceWorker.getRegistration() : undefined
  if (reg) {
    await reg.showNotification(title, options)
    return
  }
  const n = new Notification(title, options)
  n.onclick = () => {
    window.focus()
    window.location.assign(path)
    n.close()
  }
}

/** Announces a message received over the WebSocket. */
export function announceMessage(msg: MessageView): void {
  const rt = useRealtime.getState()
  const key = conversationOf(msg)
  const setting = key ? rt.notifications[key] : undefined
  const now = Date.now()
  const decision = decideNotification(msg, {
    selfId: rt.selfId,
    roleIds: rt.selfId ? rt.users[rt.selfId]?.role_ids : undefined,
    presence: useSession.getState().user?.presence,
    focused: useMessages.getState().focused,
    attentive: attentive(),
    level: setting?.level,
    muted: isMuted(setting, now),
    quiet: inQuietHours(rt.quietHours, now),
  })
  const prefs = usePrefs.getState().synced
  if (decision.sound && prefs.messageSounds) {
    audioEngine
      .ensureContext()
      .then(() => audioEngine.sounds.play(decision.sound ?? 'message'))
      .catch(() => undefined)
  }
  if (decision.notify && prefs.desktopNotifications) {
    showDesktopNotification(msg).catch((err: unknown) => console.warn('notification failed', err))
  }
}

/** Opens an app path from outside of React (the router follows popstate). */
export function openPath(path: string): void {
  window.history.pushState(null, '', path)
  window.dispatchEvent(new PopStateEvent('popstate'))
}

/** Reminds of an event the user takes part in (toast, sound, desktop notification). */
export function announceEvent(ev: EventView): void {
  const path = `/events?event=${ev.id}`
  const when = formatTime(ev.starts_at, i18n.language)
  const started = Date.parse(ev.starts_at) <= Date.now()
  useToasts.getState().push({
    message: started ? 'events.reminderNow' : 'events.reminderSoon',
    values: { title: ev.title, time: when },
    tone: 'info',
    duration: 0,
    id: `event:${ev.id}`,
    action: { label: 'events.show', run: () => openPath(path) },
  })
  // The toast stays; sounds and desktop notifications respect do not
  // disturb and the quiet hours.
  if (useSession.getState().user?.presence === 'dnd' || inQuietHours(useRealtime.getState().quietHours, Date.now())) return
  const prefs = usePrefs.getState().synced
  if (prefs.messageSounds) {
    audioEngine
      .ensureContext()
      .then(() => audioEngine.sounds.play('mention'))
      .catch(() => undefined)
  }
  if (attentive() || !prefs.desktopNotifications) return
  const title = ev.title
  const body = i18n.t(started ? 'events.reminderNow' : 'events.reminderSoon', { title: ev.title, time: when })
  if (nativeNotifications) {
    showAppNotification({ title, body, tag: `event:${ev.id}`, url: path }).catch((err: unknown) => console.warn('notification failed', err))
    return
  }
  if (typeof Notification === 'undefined' || Notification.permission !== 'granted') return
  const options: NotificationOptions = {
    body,
    tag: `event:${ev.id}`,
    icon: notificationIcon(),
    badge: '/icons/badge-96.png',
    data: { url: path, kind: 'event' },
  }
  const show = async () => {
    const reg = 'serviceWorker' in navigator ? await navigator.serviceWorker.getRegistration() : undefined
    if (reg) {
      await reg.showNotification(title, options)
      return
    }
    const n = new Notification(title, options)
    n.onclick = () => {
      window.focus()
      openPath(path)
      n.close()
    }
  }
  show().catch((err: unknown) => console.warn('notification failed', err))
}

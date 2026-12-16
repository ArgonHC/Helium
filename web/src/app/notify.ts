// Sounds and desktop notifications for new messages while the app is open.
// Web Push only reaches users without a live connection (docs/api.md), so
// this module covers everyone who is online, following the "message sounds"
// and "desktop notifications" preferences.

import type { MessageView } from '../api/types'
import { audioEngine } from '../audio/engine'
import i18n from '../i18n'
import { markdownToText } from '../lib/markdown'
import { useMessages } from '../stores/messages'
import { usePrefs } from '../stores/prefs'
import { displayName, useRealtime } from '../stores/realtime'
import { useSession } from '../stores/session'
import { conversationOf, decideNotification } from './notifyRules'

const BODY_MAX = 160

function attentive(): boolean {
  return typeof document !== 'undefined' && document.visibilityState === 'visible' && document.hasFocus()
}

function trimBody(text: string): string {
  return text.length > BODY_MAX ? `${text.slice(0, BODY_MAX - 1)}…` : text
}

async function showDesktopNotification(msg: MessageView): Promise<void> {
  if (typeof Notification === 'undefined' || Notification.permission !== 'granted') return
  const rt = useRealtime.getState()
  const author = displayName(msg.author_id ? rt.users[msg.author_id] : undefined)
  const channel = msg.channel_id ? rt.channels[msg.channel_id] : undefined
  const title = channel ? i18n.t('notifications.inChannel', { name: author, channel: channel.name }) : author
  const text = markdownToText(msg.content, (id) => displayName(rt.users[id]))
  const body = text || (msg.attachments.length > 0 ? i18n.t('notifications.attachment', { count: msg.attachments.length }) : '')
  const path = msg.channel_id ? `/channels/${msg.channel_id}?message=${msg.id}` : `/dms/${msg.dm_id ?? ''}?message=${msg.id}`
  const options: NotificationOptions = {
    body: trimBody(body),
    tag: conversationOf(msg) ?? msg.id,
    icon: '/icons/icon-192.png',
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
  const decision = decideNotification(msg, {
    selfId: rt.selfId,
    presence: useSession.getState().user?.presence,
    focused: useMessages.getState().focused,
    attentive: attentive(),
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

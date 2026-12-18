// Changing notification settings (level and mute per conversation).

import type { Conversation } from '../../api/chat'
import { setConversationNotifications, type NotificationChange } from '../../api/notifications'
import type { NotificationLevel } from '../../api/types'
import { apiErrorText } from '../../i18n'
import { formatDateTime, formatTime } from '../../lib/format'
import { useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'

export const MUTE_DURATIONS = [
  { key: 'm15', minutes: 15 },
  { key: 'h1', minutes: 60 },
  { key: 'h8', minutes: 8 * 60 },
  { key: 'h24', minutes: 24 * 60 },
  { key: 'forever', minutes: 0 },
] as const

export const LEVELS: NotificationLevel[] = ['default', 'all', 'mentions', 'none']

/** Stores a conversation setting and applies it right away. */
export async function updateNotifications(c: Conversation, change: NotificationChange): Promise<void> {
  try {
    const o = await setConversationNotifications(c, change)
    useRealtime.getState().apply('notifications.updated', { override: o })
  } catch (err) {
    toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
  }
}

/** End of a mute for display: the time today, otherwise date and time. */
export function muteEndText(iso: string, now: number, locale?: string): string {
  const end = new Date(iso)
  const today = new Date(now)
  return end.toDateString() === today.toDateString() ? formatTime(iso, locale) : formatDateTime(iso, locale)
}

// Notification settings: level and mute per channel or DM, quiet hours.

import { request } from './http'
import { type Conversation } from './chat'
import type { NotificationLevel, NotificationOverride, NotificationSettings, QuietHours } from './types'

export function getNotificationSettings(): Promise<NotificationSettings> {
  return request<NotificationSettings>('/api/users/me/notifications')
}

export interface NotificationChange {
  level?: NotificationLevel
  muted: boolean
  muted_until?: string | null
}

/** Stores the setting for a conversation (DMs ignore the level). */
export function setConversationNotifications(c: Conversation, change: NotificationChange): Promise<NotificationOverride> {
  const path = c.kind === 'channel' ? `/api/channels/${encodeURIComponent(c.id)}/notifications` : `/api/dms/${encodeURIComponent(c.id)}/notifications`
  const body = c.kind === 'channel' ? { ...change } : { muted: change.muted, muted_until: change.muted_until ?? null }
  return request<NotificationOverride>(path, { method: 'PUT', body })
}

export function setQuietHours(q: QuietHours): Promise<QuietHours> {
  return request<QuietHours>('/api/users/me/quiet-hours', { method: 'PUT', body: { ...q } })
}

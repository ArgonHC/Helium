// Who may create and change events (the server checks again).

import { Permission, hasPermission } from '../../api/permissions'
import type { EventView } from '../../api/types'
import { timeoutEnd, type RealtimeData } from '../../stores/realtime'

/** Members (not guests) with SEND_MESSAGES that are not timed out. */
export function canCreateEvents(s: Pick<RealtimeData, 'selfId' | 'users' | 'permissions'>): boolean {
  const self = s.selfId ? s.users[s.selfId] : undefined
  return !!self && !self.is_guest && !timeoutEnd(self) && hasPermission(s.permissions, Permission.SendMessages)
}

/** The creator (unless timed out) or MANAGE_CHANNELS. */
export function canEditEvent(s: Pick<RealtimeData, 'selfId' | 'users' | 'permissions'>, e: Pick<EventView, 'created_by'>): boolean {
  const self = s.selfId ? s.users[s.selfId] : undefined
  return (!!self && e.created_by === self.id && !timeoutEnd(self)) || hasPermission(s.permissions, Permission.ManageChannels)
}

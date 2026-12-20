// Actions on users shared by menus, the member list and profiles.

import { openDM } from '../../api/chat'
import { Permission, hasPermission } from '../../api/permissions'
import { useRealtime } from '../../stores/realtime'
import { useVoice } from '../../stores/voice'

/** Returns the id of the direct message thread with a user, opening one if needed. */
export async function openDirectMessage(userId: string): Promise<string> {
  const existing = Object.values(useRealtime.getState().dms).find((d) => d.user_id === userId)
  if (existing) return existing.id
  const dm = await openDM(userId)
  useRealtime.getState().apply('dm.created', dm)
  return dm.id
}

export interface ModerationRights {
  /** Server-wide (base) permissions. */
  kick: boolean
  ban: boolean
  /** Time out or lift a timeout (MUTE_MEMBERS server-wide). */
  timeout: boolean
  manageUsers: boolean
  /** Rights in the voice channel the target is in. */
  mute: boolean
  deafen: boolean
  move: boolean
  disconnect: boolean
}

/** What the signed-in user may do to `userId` (the server checks again). */
export function moderationRights(userId: string): ModerationRights {
  const rt = useRealtime.getState()
  const base = rt.permissions
  const vs = rt.voice[userId]
  const channelPerms = vs ? (rt.channels[vs.channel_id]?.permissions ?? 0) : 0
  const self = userId === rt.selfId
  // Authors from other servers' shared channels have no account here to
  // kick, ban or manage; a timeout keeps them from writing in this
  // server's shared channels.
  const remote = !!rt.users[userId]?.is_remote
  const can = (perms: number, bit: number) => !self && hasPermission(perms, bit)
  return {
    kick: !remote && can(base, Permission.KickMembers),
    ban: !remote && can(base, Permission.BanMembers),
    timeout: can(base, Permission.MuteMembers),
    manageUsers: !remote && can(base, Permission.ManageUsers),
    mute: !!vs && can(channelPerms, Permission.MuteMembers),
    deafen: !!vs && can(channelPerms, Permission.DeafenMembers),
    move: !!vs && can(channelPerms, Permission.MoveMembers),
    disconnect: !!vs && can(channelPerms, Permission.KickMembers),
  }
}

/** Whether the user shares the signed-in user's voice channel. */
export function inMyVoiceChannel(userId: string): boolean {
  const channelId = useVoice.getState().channelId
  return !!channelId && useRealtime.getState().voice[userId]?.channel_id === channelId
}

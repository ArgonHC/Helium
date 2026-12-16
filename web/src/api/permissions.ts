// Permission bits (server/internal/rbac). ADMINISTRATOR implies every bit.

export const Permission = {
  Administrator: 1 << 0,
  ManageServer: 1 << 1,
  ManageRoles: 1 << 2,
  ManageChannels: 1 << 3,
  ManageUsers: 1 << 4,
  ViewAuditLog: 1 << 5,
  ManageInvites: 1 << 6,
  ManageUpdates: 1 << 7,
  ManageBackups: 1 << 8,
  KickMembers: 1 << 9,
  BanMembers: 1 << 10,
  MuteMembers: 1 << 11,
  DeafenMembers: 1 << 12,
  MoveMembers: 1 << 13,
  ManageMessages: 1 << 14,
  PrioritySpeaker: 1 << 15,
  BypassChannelLimits: 1 << 16,
  ViewChannel: 1 << 17,
  Connect: 1 << 18,
  Speak: 1 << 19,
  UseVoiceActivity: 1 << 20,
  Video: 1 << 21,
  ScreenShare: 1 << 22,
  SendMessages: 1 << 23,
  AttachFiles: 1 << 24,
  EmbedLinks: 1 << 25,
  MentionEveryone: 1 << 26,
  CreateTempChannels: 1 << 27,
  DirectMessages: 1 << 28,
  P2PCalls: 1 << 29,
  ChangeNickname: 1 << 30,
} as const

export type PermissionName = keyof typeof Permission

/** Reports whether `perms` grants `bit` (ADMINISTRATOR grants everything). */
export function hasPermission(perms: number, bit: number): boolean {
  if ((perms & Permission.Administrator) !== 0) return true
  return (perms & bit) === bit
}

/** Server names of the permission bits (index = bit). */
export const PERMISSION_NAMES = [
  'ADMINISTRATOR',
  'MANAGE_SERVER',
  'MANAGE_ROLES',
  'MANAGE_CHANNELS',
  'MANAGE_USERS',
  'VIEW_AUDIT_LOG',
  'MANAGE_INVITES',
  'MANAGE_UPDATES',
  'MANAGE_BACKUPS',
  'KICK_MEMBERS',
  'BAN_MEMBERS',
  'MUTE_MEMBERS',
  'DEAFEN_MEMBERS',
  'MOVE_MEMBERS',
  'MANAGE_MESSAGES',
  'PRIORITY_SPEAKER',
  'BYPASS_CHANNEL_LIMITS',
  'VIEW_CHANNEL',
  'CONNECT',
  'SPEAK',
  'USE_VOICE_ACTIVITY',
  'VIDEO',
  'SCREEN_SHARE',
  'SEND_MESSAGES',
  'ATTACH_FILES',
  'EMBED_LINKS',
  'MENTION_EVERYONE',
  'CREATE_TEMP_CHANNELS',
  'DIRECT_MESSAGES',
  'P2P_CALLS',
  'CHANGE_NICKNAME',
] as const

/** Permission groups for editors (bit numbers). */
export const PERMISSION_GROUPS: { id: 'management' | 'moderation' | 'voice' | 'text' | 'general'; bits: number[] }[] = [
  { id: 'management', bits: [0, 1, 2, 3, 4, 5, 6, 7, 8] },
  { id: 'moderation', bits: [9, 10, 11, 12, 13, 14, 15, 16] },
  { id: 'voice', bits: [18, 19, 20, 21, 22, 27] },
  { id: 'text', bits: [23, 24, 25, 26] },
  { id: 'general', bits: [17, 28, 29, 30] },
]

/** Bits that channel permission overwrites may contain (server rule). */
export const CHANNEL_OVERWRITE_BITS = [17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 3, 9, 11, 12, 13, 14, 15, 16]

export function bitValue(bit: number): number {
  return 2 ** bit
}

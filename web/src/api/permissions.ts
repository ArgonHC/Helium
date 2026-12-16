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

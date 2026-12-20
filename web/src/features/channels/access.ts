// Channel permission logic for the editors: the same calculation as the
// server (server/internal/rbac InChannel), private channels ("everyone"
// denies VIEW_CHANNEL) and small helpers that edit overwrite lists.
// The server decides every request; this only previews.

import type { Overwrite } from '../../api/chat'
import { Permission, bitValue } from '../../api/permissions'
import type { ChannelKind, UserView } from '../../api/types'
import { timeoutEnd } from '../../stores/realtime'

const P = Permission

/** All defined bits (0-30). */
export const ALL_PERMISSIONS = 2 ** 31 - 1
const MANAGEMENT_MASK = 2 ** 17 - 1

/** Bits that channel overwrites can change (server rbac.ChannelScoped). */
export const CHANNEL_SCOPED =
  (ALL_PERMISSIONS & ~MANAGEMENT_MASK) |
  P.ManageChannels |
  P.KickMembers |
  P.MuteMembers |
  P.DeafenMembers |
  P.MoveMembers |
  P.ManageMessages |
  P.PrioritySpeaker |
  P.BypassChannelLimits

const GUEST_FORBIDDEN = MANAGEMENT_MASK | P.AttachFiles | P.CreateTempChannels | P.DirectMessages | P.P2PCalls | P.MentionEveryone

const TIMEOUT_DENIED =
  P.SendMessages |
  P.AttachFiles |
  P.EmbedLinks |
  P.MentionEveryone |
  P.Connect |
  P.Speak |
  P.Video |
  P.ScreenShare |
  P.PrioritySpeaker |
  P.CreateTempChannels |
  P.DirectMessages |
  P.P2PCalls

/** The member whose permissions are previewed. */
export interface AccessSubject {
  userId: string
  roleIds: string[]
  isGuest?: boolean
  timedOut?: boolean
}

/** The preview subject of a member from the directory. */
export function subjectOf(user: UserView): AccessSubject {
  return { userId: user.id, roleIds: user.role_ids, isGuest: user.is_guest, timedOut: timeoutEnd(user) !== null }
}

/** Server-wide permissions from the roles (role id -> permission bits). */
export function basePermissions(subject: AccessSubject, rolePerms: Record<string, number>): number {
  let p = 0
  for (const id of subject.roleIds) p |= rolePerms[id] ?? 0
  if (p & P.Administrator && !subject.isGuest) return ALL_PERMISSIONS
  if (subject.isGuest) p &= ~GUEST_FORBIDDEN
  if (subject.timedOut) p &= ~TIMEOUT_DENIED
  return p
}

/**
 * Effective permissions in a channel. `levels` holds the overwrites of the
 * channel and its parents, root first. Per level: everyone, then all role
 * overwrites together (an allow beats a deny), then the member's own.
 */
export function channelPermissions(subject: AccessSubject, rolePerms: Record<string, number>, levels: Overwrite[][]): number {
  const base = basePermissions(subject, rolePerms)
  if (base & P.Administrator) return ALL_PERMISSIONS
  const roles = new Set(subject.roleIds)
  let p = base
  for (const level of levels) {
    let allow = 0
    let deny = 0
    let everyone: Overwrite | undefined
    let own: Overwrite | undefined
    for (const o of level) {
      if (isEveryone(o)) everyone = o
      else if (o.user_id) {
        if (o.user_id === subject.userId) own = o
      } else if (o.role_id && roles.has(o.role_id)) {
        allow |= o.allow
        deny |= o.deny
      }
    }
    if (everyone) p = (p & ~everyone.deny) | everyone.allow
    p = (p & ~deny) | allow
    if (own) p = (p & ~own.deny) | own.allow
  }
  p = (p & CHANNEL_SCOPED) | (base & ~CHANNEL_SCOPED)
  if (subject.isGuest) p &= ~GUEST_FORBIDDEN
  if (subject.timedOut) p &= ~TIMEOUT_DENIED
  if (!(p & P.ViewChannel)) return 0
  return p
}

/**
 * Whether a channel is visible for a member: it needs VIEW_CHANNEL in the
 * channel and in every parent. `levels` is root first, so the parents'
 * levels are its prefixes.
 */
export function canView(subject: AccessSubject, rolePerms: Record<string, number>, levels: Overwrite[][]): boolean {
  for (let i = 1; i <= levels.length; i++) {
    if (!(channelPermissions(subject, rolePerms, levels.slice(0, i)) & P.ViewChannel)) return false
  }
  return levels.length > 0 || !!(basePermissions(subject, rolePerms) & P.ViewChannel)
}

export function isEveryone(o: Overwrite): boolean {
  return !!o.everyone || (!o.role_id && !o.user_id)
}

/** Stable key of an overwrite target: "everyone", "r:<role>" or "u:<user>". */
export function targetKey(o: Overwrite): string {
  if (isEveryone(o)) return 'everyone'
  return o.role_id ? `r:${o.role_id}` : `u:${o.user_id}`
}

/** The overwrite for a target key (allow and deny 0 when there is none). */
export function overwriteFor(list: Overwrite[], key: string): Overwrite {
  return list.find((o) => targetKey(o) === key) ?? fromKey(key)
}

export function fromKey(key: string): Overwrite {
  if (key === 'everyone') return { everyone: true, allow: 0, deny: 0 }
  const [kind, id] = key.split(':', 2)
  return kind === 'r' ? { role_id: id, allow: 0, deny: 0 } : { user_id: id, allow: 0, deny: 0 }
}

/**
 * Replaces (or adds) the overwrite of a target. With dropEmpty an overwrite
 * that no longer sets anything is removed (the editor keeps empty ones so
 * a freshly added role stays in its list).
 */
export function withOverwrite(list: Overwrite[], next: Overwrite, dropEmpty = false): Overwrite[] {
  const key = targetKey(next)
  const found = list.some((o) => targetKey(o) === key)
  const out = found ? list.map((o) => (targetKey(o) === key ? next : o)) : [...list, next]
  return dropEmpty && next.allow === 0 && next.deny === 0 ? out.filter((o) => targetKey(o) !== key) : out
}

export type Choice = 'allow' | 'inherit' | 'deny'

export function choiceOf(o: Overwrite, bit: number): Choice {
  const v = bitValue(bit)
  if (o.allow & v) return 'allow'
  if (o.deny & v) return 'deny'
  return 'inherit'
}

export function withChoice(o: Overwrite, bit: number, choice: Choice): Overwrite {
  const v = bitValue(bit)
  const allow = choice === 'allow' ? o.allow | v : o.allow & ~v
  const deny = choice === 'deny' ? o.deny | v : o.deny & ~v
  return { ...o, allow, deny }
}

/**
 * What a parent sets for the same target and bit: the nearest parent with a
 * setting wins. Returns null when no parent sets it (the roles decide).
 */
export function inheritedChoice(parents: { name: string; overwrites: Overwrite[] }[], key: string, bit: number): { choice: 'allow' | 'deny'; from: string } | null {
  for (let i = parents.length - 1; i >= 0; i--) {
    const o = parents[i].overwrites.find((x) => targetKey(x) === key)
    if (!o) continue
    const c = choiceOf(o, bit)
    if (c !== 'inherit') return { choice: c, from: parents[i].name }
  }
  return null
}

/** Whether the overwrites of one channel make it private. */
export function isPrivateList(list: Overwrite[]): boolean {
  return choiceOf(overwriteFor(list, 'everyone'), BIT_VIEW) === 'deny'
}

const BIT_VIEW = 17

/** Turns "private" on (everyone may not see) or off. */
export function setPrivate(list: Overwrite[], on: boolean): Overwrite[] {
  const everyone = overwriteFor(list, 'everyone')
  return withOverwrite(list, withChoice(everyone, BIT_VIEW, on ? 'deny' : 'inherit'), true)
}

/** Whether a role or member may see a private channel by its own overwrite. */
export function allowsView(list: Overwrite[], key: string): boolean {
  return choiceOf(overwriteFor(list, key), BIT_VIEW) === 'allow'
}

/** Lets a role or member see the channel, or takes that away again. */
export function setView(list: Overwrite[], key: string, allowed: boolean): Overwrite[] {
  const o = overwriteFor(list, key)
  return withOverwrite(list, withChoice(o, BIT_VIEW, allowed ? 'allow' : 'inherit'), true)
}

/** Drops empty overwrites before saving. */
export function compact(list: Overwrite[]): Overwrite[] {
  return list.filter((o) => o.allow !== 0 || o.deny !== 0)
}

/** Permission groups shown in the channel editor, by channel kind. */
export interface PermissionGroup {
  id: 'general' | 'text' | 'voice' | 'moderation'
  bits: number[]
}

const GROUPS: PermissionGroup[] = [
  { id: 'general', bits: [17, 3] },
  { id: 'text', bits: [23, 24, 25, 26, 14] },
  { id: 'voice', bits: [18, 19, 20, 21, 22, 27] },
  { id: 'moderation', bits: [9, 11, 12, 13, 15, 16] },
]

/** The groups that matter for a channel kind (categories pass everything on). */
export function permissionGroups(kind: ChannelKind): PermissionGroup[] {
  if (kind === 'text') return GROUPS.filter((g) => g.id === 'general' || g.id === 'text')
  if (kind === 'voice') return GROUPS.filter((g) => g.id !== 'text')
  return GROUPS
}

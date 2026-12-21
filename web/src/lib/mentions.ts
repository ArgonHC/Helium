// Mentions are stored as <@user-id> and <@&role-id>. The composer shows
// "@username" and "@Role name" while typing; these helpers convert between
// both forms outside of code.

import { Permission, hasPermission } from '../api/permissions'
import type { ChannelView, MessageView, RoleView } from '../api/types'

const USERNAME = /^[A-Za-z0-9._-]{3,32}$/

/** Splits text into code (``` blocks and `spans`) and other parts. */
export function splitCode(text: string): { code: boolean; text: string }[] {
  const parts: { code: boolean; text: string }[] = []
  const re = /```[\s\S]*?(?:```|$)|`[^`\n]*`/g
  let last = 0
  for (const m of text.matchAll(re)) {
    const idx = m.index ?? 0
    if (idx > last) parts.push({ code: false, text: text.slice(last, idx) })
    parts.push({ code: true, text: m[0] })
    last = idx + m[0].length
  }
  if (last < text.length) parts.push({ code: false, text: text.slice(last) })
  return parts
}

/** A role that can be mentioned by name. */
export interface MentionableRole {
  id: string
  name: string
}

const NAME_CHAR = /[\p{L}\p{N}_]/u

/** The user name typed after an "@" at the start of text, if any. */
function userAt(text: string, idByUsername: (username: string) => string | undefined): { id: string; length: number } | null {
  const m = /^[A-Za-z0-9._-]{3,32}/.exec(text)
  if (!m) return null
  // A trailing dot or dash usually ends the sentence, not the name.
  const name = m[0].replace(/[.-]+$/, '')
  const id = USERNAME.test(name) ? idByUsername(name.toLowerCase()) : undefined
  return id ? { id, length: name.length } : null
}

/** The longest role name (case-insensitive, may contain spaces) at the start of text. */
function roleAt(text: string, roles: readonly MentionableRole[]): { id: string; length: number } | null {
  const lower = text.toLowerCase()
  let best: { id: string; length: number } | null = null
  for (const r of roles) {
    const name = r.name.toLowerCase()
    if (!name || !lower.startsWith(name) || (best && best.length >= name.length)) continue
    // The name must end at a word boundary: "@Raid" is not "@Raiders".
    if (NAME_CHAR.test(text.charAt(name.length)) && NAME_CHAR.test(name.charAt(name.length - 1))) continue
    best = { id: r.id, length: name.length }
  }
  return best
}

/**
 * "@alice" → "<@id>" for known user names (case-insensitive) and
 * "@Raid Leads" → "<@&id>" for the given roles. When both match, the longer
 * name wins and a user wins a tie.
 */
export function encodeMentions(text: string, idByUsername: (username: string) => string | undefined, roles: readonly MentionableRole[] = []): string {
  return splitCode(text)
    .map((p) => {
      if (p.code) return p.text
      let out = ''
      let i = 0
      while (i < p.text.length) {
        const at = p.text.indexOf('@', i)
        if (at < 0) break
        out += p.text.slice(i, at)
        const before = at > 0 ? p.text.charAt(at - 1) : ''
        if (/[\w<@]/.test(before)) {
          out += '@'
          i = at + 1
          continue
        }
        const rest = p.text.slice(at + 1)
        const user = userAt(rest, idByUsername)
        const role = roleAt(rest, roles)
        if (role && (!user || role.length > user.length)) {
          out += `<@&${role.id}>`
          i = at + 1 + role.length
        } else if (user) {
          out += `<@${user.id}>`
          i = at + 1 + user.length
        } else {
          out += '@'
          i = at + 1
        }
      }
      return out + p.text.slice(i)
    })
    .join('')
}

/** "<@id>" → "@username" and "<@&id>" → "@Role" for editing. Unknown ids stay as they are. */
export function decodeMentions(
  text: string,
  usernameById: (id: string) => string | undefined,
  roleNameById: (id: string) => string | undefined = () => undefined,
): string {
  return splitCode(text)
    .map((p) =>
      p.code
        ? p.text
        : p.text.replace(/<@(&?)([0-9a-fA-F-]{36})>/g, (all, role: string, id: string) => {
            const name = role ? roleNameById(id.toLowerCase()) : usernameById(id.toLowerCase())
            return name ? `@${name}` : all
          }),
    )
    .join('')
}

/** Whether a message mentions the user, directly or through one of their roles (not @everyone). */
export function mentionsUser(msg: Pick<MessageView, 'mentions' | 'mention_roles'>, selfId: string | null, roleIds: readonly string[] | undefined): boolean {
  if (selfId === null) return false
  if (msg.mentions.includes(selfId)) return true
  return !!roleIds && (msg.mention_roles ?? []).some((id) => roleIds.includes(id))
}

/** The "@query" being typed right before the caret, if any. */
export function mentionQuery(text: string, caret: number): { start: number; query: string } | null {
  const before = text.slice(0, caret)
  const m = /(^|\s)@([\p{L}\p{N}._-]{0,32})$/u.exec(before)
  if (!m) return null
  return { start: before.length - m[2].length - 1, query: m[2] }
}

/**
 * Roles the user may mention in a channel: roles that allow mentions, and
 * every role with MENTION_EVERYONE. Roles exist per server, so copies of
 * another server's channel have none.
 */
export function mentionableRoles(roles: Record<string, RoleView>, channel: Pick<ChannelView, 'permissions' | 'federation'> | undefined): RoleView[] {
  if (!channel || channel.federation?.host) return []
  const all = hasPermission(channel.permissions, Permission.MentionEveryone)
  return Object.values(roles)
    .filter((r) => r.mentionable || all)
    .sort((a, b) => b.position - a.position || a.name.localeCompare(b.name))
}

// Grouping and ranking of the member list.

import type { RoleView, UserView } from '../../api/types'
import { displayName } from '../../stores/realtime'

export interface Group {
  id: string
  label: string
  members: UserView[]
}

/** The user's highest role (their rank), if any role is known. */
export function topRole(user: UserView, roles: Record<string, RoleView>): RoleView | undefined {
  let top: RoleView | undefined
  for (const id of user.role_ids) {
    const r = roles[id]
    if (r && (!top || r.position > top.position)) top = r
  }
  return top
}

/** The highest role with a color, which colors the user's name. */
export function colorRole(user: UserView, roles: Record<string, RoleView>): RoleView | undefined {
  let top: RoleView | undefined
  for (const id of user.role_ids) {
    const r = roles[id]
    if (r && r.color !== null && (!top || r.position > top.position)) top = r
  }
  return top
}

/**
 * Groups users: each online user under their highest hoisted role, the
 * others under online or offline. Within a group, higher ranks come first,
 * then names in alphabetical order.
 */
export function groupMembers(users: UserView[], roles: Record<string, RoleView>, onlineLabel: string, offlineLabel: string): Group[] {
  const hoisted = Object.values(roles)
    .filter((r) => r.hoist)
    .sort((a, b) => b.position - a.position)
  const groups = new Map<string, Group>(hoisted.map((r) => [r.id, { id: r.id, label: r.name, members: [] }]))
  const online: Group = { id: 'online', label: onlineLabel, members: [] }
  const offline: Group = { id: 'offline', label: offlineLabel, members: [] }
  for (const u of users) {
    if (u.presence === 'offline') {
      offline.members.push(u)
      continue
    }
    const top = hoisted.find((r) => u.role_ids.includes(r.id))
    ;(top ? (groups.get(top.id) as Group) : online).members.push(u)
  }
  const rank = (u: UserView) => topRole(u, roles)?.position ?? -1
  const order = (a: UserView, b: UserView) => rank(b) - rank(a) || displayName(a).localeCompare(displayName(b))
  return [...groups.values(), online, offline].filter((g) => g.members.length > 0).map((g) => ({ ...g, members: g.members.sort(order) }))
}

/** Members whose name, user name, rank or status message contains the query. */
export function filterMembers(users: UserView[], roles: Record<string, RoleView>, query: string): UserView[] {
  const q = query.trim().toLowerCase()
  if (!q) return users
  return users.filter((u) =>
    [displayName(u), u.username, topRole(u, roles)?.name ?? '', u.status_text ?? ''].some((text) => text.toLowerCase().includes(q)),
  )
}

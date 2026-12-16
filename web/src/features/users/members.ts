// Grouping of the member list.

import type { RoleView, UserView } from '../../api/types'
import { displayName } from '../../stores/realtime'

export interface Group {
  id: string
  label: string
  members: UserView[]
}

/** Groups users: each online user under their highest hoisted role. */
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
  const byName = (a: UserView, b: UserView) => displayName(a).localeCompare(displayName(b))
  return [...groups.values(), online, offline].filter((g) => g.members.length > 0).map((g) => ({ ...g, members: g.members.sort(byName) }))
}

// Sections of the admin dashboard and the permissions that unlock them.
// The server checks every request; this only decides what is shown.

import { hasPermission, Permission } from '../../api/permissions'
import type { IconName } from '../../components/icons'

export type AdminSection =
  | 'overview'
  | 'updates'
  | 'users'
  | 'roles'
  | 'invites'
  | 'emojis'
  | 'apps'
  | 'integrations'
  | 'federation'
  | 'settings'
  | 'audit'
  | 'backups'
  | 'bans'

export interface AdminSectionInfo {
  id: AdminSection
  icon: IconName
  /** Any of these permissions opens the section. */
  anyOf: number[]
}

export const ADMIN_SECTIONS: AdminSectionInfo[] = [
  { id: 'overview', icon: 'activity', anyOf: [Permission.ManageServer, Permission.ManageUpdates] },
  { id: 'updates', icon: 'refresh', anyOf: [Permission.ManageUpdates] },
  { id: 'users', icon: 'users', anyOf: [Permission.ManageUsers] },
  { id: 'roles', icon: 'shield', anyOf: [Permission.ManageRoles] },
  { id: 'invites', icon: 'ticket', anyOf: [Permission.ManageInvites] },
  { id: 'emojis', icon: 'smile', anyOf: [Permission.ManageServer] },
  { id: 'apps', icon: 'puzzle', anyOf: [Permission.ManageServer] },
  { id: 'integrations', icon: 'plug', anyOf: [Permission.ManageServer] },
  { id: 'federation', icon: 'globe', anyOf: [Permission.ManageServer] },
  { id: 'settings', icon: 'sliders', anyOf: [Permission.ManageServer] },
  { id: 'audit', icon: 'list', anyOf: [Permission.ViewAuditLog] },
  { id: 'backups', icon: 'archive', anyOf: [Permission.ManageBackups] },
  { id: 'bans', icon: 'ban', anyOf: [Permission.BanMembers] },
]

export function canOpenSection(perms: number, id: AdminSection): boolean {
  const section = ADMIN_SECTIONS.find((s) => s.id === id)
  return !!section && section.anyOf.some((bit) => hasPermission(perms, bit))
}

export function allowedSections(perms: number): AdminSectionInfo[] {
  return ADMIN_SECTIONS.filter((s) => s.anyOf.some((bit) => hasPermission(perms, bit)))
}

/** Whether the dashboard link is shown at all. */
export function adminAccess(perms: number): boolean {
  return allowedSections(perms).length > 0
}

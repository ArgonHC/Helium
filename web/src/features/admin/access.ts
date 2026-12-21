// Sections of the admin dashboard and the permissions that unlock them.
// The server checks every request; this only decides what is shown.

import { hasPermission, Permission } from '../../api/permissions'
import type { IconName } from '../../components/icons'

export type AdminSection =
  | 'overview'
  | 'updates'
  | 'users'
  | 'roles'
  | 'channels'
  | 'invites'
  | 'emojis'
  | 'branding'
  | 'apps'
  | 'recordings'
  | 'integrations'
  | 'federation'
  | 'domain'
  | 'settings'
  | 'audit'
  | 'backups'
  | 'bans'

export interface AdminSectionInfo {
  id: AdminSection
  icon: IconName
  /** Any of these permissions opens the section. */
  anyOf: number[]
  /** An app permission that opens the section too (while the app is enabled). */
  app?: { id: string; perm: string }
}

/** Whether the signed-in member holds an app permission. */
export type AppAccess = (appId: string, perm: string) => boolean

const NO_APPS: AppAccess = () => false

export const ADMIN_SECTIONS: AdminSectionInfo[] = [
  { id: 'overview', icon: 'activity', anyOf: [Permission.ManageServer, Permission.ManageUpdates] },
  { id: 'updates', icon: 'refresh', anyOf: [Permission.ManageUpdates] },
  { id: 'users', icon: 'users', anyOf: [Permission.ManageUsers] },
  { id: 'roles', icon: 'shield', anyOf: [Permission.ManageRoles] },
  { id: 'channels', icon: 'hash', anyOf: [Permission.ManageRoles] },
  { id: 'invites', icon: 'ticket', anyOf: [Permission.ManageInvites] },
  { id: 'emojis', icon: 'smile', anyOf: [Permission.ManageServer] },
  { id: 'branding', icon: 'palette', anyOf: [Permission.ManageServer] },
  { id: 'apps', icon: 'puzzle', anyOf: [Permission.ManageServer] },
  { id: 'recordings', icon: 'record', anyOf: [], app: { id: 'podcaster', perm: 'recordings' } },
  { id: 'integrations', icon: 'plug', anyOf: [Permission.ManageServer] },
  { id: 'federation', icon: 'globe', anyOf: [Permission.ManageServer] },
  { id: 'domain', icon: 'lock', anyOf: [Permission.Administrator] },
  { id: 'settings', icon: 'sliders', anyOf: [Permission.ManageServer] },
  { id: 'audit', icon: 'list', anyOf: [Permission.ViewAuditLog] },
  { id: 'backups', icon: 'archive', anyOf: [Permission.ManageBackups] },
  { id: 'bans', icon: 'ban', anyOf: [Permission.BanMembers] },
]

function opens(section: AdminSectionInfo, perms: number, apps: AppAccess): boolean {
  return section.anyOf.some((bit) => hasPermission(perms, bit)) || (!!section.app && apps(section.app.id, section.app.perm))
}

export function canOpenSection(perms: number, id: AdminSection, apps: AppAccess = NO_APPS): boolean {
  const section = ADMIN_SECTIONS.find((s) => s.id === id)
  return !!section && opens(section, perms, apps)
}

export function allowedSections(perms: number, apps: AppAccess = NO_APPS): AdminSectionInfo[] {
  return ADMIN_SECTIONS.filter((s) => opens(s, perms, apps))
}

/** Whether the dashboard link is shown at all. */
export function adminAccess(perms: number, apps: AppAccess = NO_APPS): boolean {
  return allowedSections(perms, apps).length > 0
}

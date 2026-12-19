// Apps: the admin catalog (MANAGE_SERVER) and the member APIs of the apps.

import { request } from './http'
import type { AppView, ISODate, UUID } from './types'

export interface AppPermission {
  key: string
}

/** An app of the catalog with its installation state. */
export interface AdminApp {
  id: string
  version: string
  permissions: AppPermission[]
  installed: boolean
  enabled: boolean
  /** App specific; null while not installed. */
  settings: unknown
  /** App permission → role ids (every permission is listed). */
  grants: Record<string, UUID[]>
  installed_by: UUID | null
  installed_at: ISODate | null
  updated_at: ISODate | null
}

export type AppUpdate = {
  enabled?: boolean
  settings?: unknown
  grants?: Record<string, UUID[]>
}

const appPath = (id: string) => `/api/admin/apps/${encodeURIComponent(id)}`

export async function listApps(): Promise<AppView[]> {
  const res = await request<{ apps: AppView[] }>('/api/apps')
  return res.apps
}

/** A role app permissions can be granted to (administrators hold them all). */
export interface GrantableRole {
  id: UUID
  name: string
  color: number | null
  position: number
}

export interface AdminApps {
  apps: AdminApp[]
  roles: GrantableRole[]
}

export function listAdminApps(): Promise<AdminApps> {
  return request<AdminApps>('/api/admin/apps')
}

export async function installApp(id: string): Promise<AdminApp> {
  const res = await request<{ app: AdminApp }>(`${appPath(id)}/install`, { method: 'POST' })
  return res.app
}

export async function updateApp(id: string, update: AppUpdate): Promise<AdminApp> {
  const res = await request<{ app: AdminApp }>(appPath(id), { method: 'PATCH', body: update })
  return res.app
}

export function uninstallApp(id: string): Promise<void> {
  return request(appPath(id), { method: 'DELETE' })
}

// ---------------------------------------------------------------------------
// Raid Voices
// ---------------------------------------------------------------------------

/** channel id → user id → raid role key */
export type RaidAssignments = Record<UUID, Record<UUID, string>>

export async function listRaidRoles(): Promise<RaidAssignments> {
  const res = await request<{ roles: RaidAssignments }>('/api/apps/raid-voices/roles')
  return res.roles
}

const raidPath = (channelId: UUID) => `/api/apps/raid-voices/channels/${encodeURIComponent(channelId)}/roles`

export function setRaidRole(channelId: UUID, userId: UUID, role: string | null): Promise<void> {
  const path = `${raidPath(channelId)}/${encodeURIComponent(userId)}`
  return role ? request(path, { method: 'PUT', body: { role } }) : request(path, { method: 'DELETE' })
}

export function clearRaidRoles(channelId: UUID): Promise<void> {
  return request(raidPath(channelId), { method: 'DELETE' })
}

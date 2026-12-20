// Administration endpoints (/api/admin, docs/api.md "Administration").

import { request } from './http'
import type { ISODate, Locale, PresencePreference, UUID } from './types'
import type { Overwrite } from './chat'

export type AccountStatus = 'active' | 'disabled' | 'pending_approval'

export interface AdminUser {
  id: UUID
  username: string
  display_name: string | null
  email?: string
  account_status: AccountStatus
  is_guest: boolean
  guest_expires_at?: ISODate
  is_bot: boolean
  home_server_id?: UUID | null
  presence: PresencePreference
  status_text: string | null
  avatar_file_id: string | null
  locale: Locale
  totp_enabled: boolean
  mfa_required: boolean
  has_password: boolean
  server_muted: boolean
  server_deafened: boolean
  locked_until?: ISODate
  last_login_at: ISODate | null
  last_seen_at: ISODate | null
  created_at: ISODate
  role_ids: UUID[]
}

export interface SessionInfo {
  id: UUID
  auth_method: string
  device_label: string | null
  user_agent: string | null
  ip_address: string | null
  mfa_verified: boolean
  created_at: ISODate
  last_seen_at: ISODate
  expires_at: ISODate
  current: boolean
}

export interface AdminRole {
  id: UUID
  name: string
  system_key: string | null
  description: string | null
  permissions: number
  permission_names: string[]
  position: number
  color: number | null
  hoist: boolean
  mentionable: boolean
  created_at: ISODate
  updated_at: ISODate
}

export interface PermissionInfo {
  bit: number
  value: number
  name: string
}

export interface Invite {
  id: UUID
  code_hint: string
  label: string | null
  role_id: UUID | null
  creates_guest: boolean
  guest_ttl_hours: number | null
  max_uses: number | null
  use_count: number
  expires_at: ISODate | null
  revoked_at: ISODate | null
  created_by: UUID | null
  created_at: ISODate
  usable: boolean
  code?: string
  url?: string
}

export interface AuditEntry {
  id: number
  occurred_at: ISODate
  actor_id: UUID | null
  actor_username: string | null
  actor_ip: string | null
  user_agent: string | null
  action: string
  outcome: 'success' | 'failure' | 'denied'
  target_type: string | null
  target_id: string | null
  metadata: Record<string, unknown> | null
}

export interface Release {
  tag: string
  name: string
  published_at: ISODate
  html_url: string
  notes: string
}

export interface UpdateStatus {
  current_version: string
  latest_version?: string
  update_available: boolean
  release?: Release
  checked_at?: ISODate
  error?: string
  check_enabled: boolean
  update_command: string
  repository: string
}

export interface SystemInfo {
  build: { version: string; commit: string; build_date: string }
  go_version: string
  started_at: ISODate
  uptime_seconds: number
  users: number
  postgres: string
  goroutines: number
  memory_bytes: number
  heap_bytes: number
  db_pool: { total: number; idle: number; max: number }
  domain: string
  update_command: string
}

export interface Metrics {
  uptime_seconds: number
  connections: number
  online_users: number
  media: { rooms: number; participants: number; video_tracks: number; bytes_in: number; bytes_out: number }
  storage: { files_bytes: number; disk: { total_bytes?: number; free_bytes?: number } }
  runtime: {
    goroutines: number
    heap_bytes: number
    sys_bytes: number
    gc_pause_ns: number
    num_gc: number
    cpus: number
    go_version: string
    virus_scanning: boolean
  }
  database: { total_conns: number; idle_conns: number; acquired_conns: number; max_conns: number; acquire_count: number }
}

export interface BackupInfo {
  name: string
  kind: 'manual' | 'scheduled' | 'pre-update'
  created_at: ISODate
  version: string
  commit: string
  source: 'script' | 'admin-panel' | 'schedule'
  includes_uploads: boolean
  includes_config: boolean
  database_bytes: number
  total_bytes: number
  complete: boolean
}

export interface BackupJob {
  name: string
  running: boolean
  started_at: ISODate
  finished_at?: ISODate
  error?: string
}

export interface BackupList {
  backups: BackupInfo[]
  job: BackupJob | null
  available: boolean
  disk: { free_bytes: number; total_bytes: number } | null
}

// ---------------------------------------------------------------------------
// Users
// ---------------------------------------------------------------------------

export interface UserQuery {
  q?: string
  status?: AccountStatus | ''
  role_id?: string
  limit?: number
  offset?: number
}

export function listAdminUsers(q: UserQuery, signal?: AbortSignal): Promise<{ users: AdminUser[]; total: number; limit: number; offset: number }> {
  return request('/api/admin/users', { query: { ...q }, signal })
}

export function getAdminUser(id: string): Promise<{ user: AdminUser; sessions: SessionInfo[]; passkeys: number }> {
  return request(`/api/admin/users/${encodeURIComponent(id)}`)
}

export interface CreateUserInput {
  username: string
  password: string
  display_name?: string
  email?: string
  role_ids?: string[]
  is_guest?: boolean
  guest_expires_at?: string
  mfa_required?: boolean
}

export async function createAdminUser(input: CreateUserInput): Promise<AdminUser> {
  const res = await request<{ user: AdminUser }>('/api/admin/users', { method: 'POST', body: { ...input } })
  return res.user
}

export interface UpdateUserInput {
  email?: string
  display_name?: string
  mfa_required?: boolean
  guest_expires_at?: string
}

export async function updateAdminUser(id: string, input: UpdateUserInput): Promise<AdminUser> {
  const res = await request<{ user: AdminUser }>(`/api/admin/users/${encodeURIComponent(id)}`, { method: 'PATCH', body: { ...input } })
  return res.user
}

export async function setUserStatus(id: string, action: 'approve' | 'enable' | 'disable'): Promise<AdminUser> {
  const res = await request<{ user: AdminUser }>(`/api/admin/users/${encodeURIComponent(id)}/${action}`, { method: 'POST', body: {} })
  return res.user
}

export function resetUserPassword(id: string, password: string): Promise<unknown> {
  return request(`/api/admin/users/${encodeURIComponent(id)}/password`, { method: 'POST', body: { password } })
}

export function revokeUserSessions(id: string): Promise<{ revoked: number }> {
  return request(`/api/admin/users/${encodeURIComponent(id)}/revoke-sessions`, { method: 'POST', body: {} })
}

export function resetUserMfa(id: string): Promise<void> {
  return request(`/api/admin/users/${encodeURIComponent(id)}/mfa`, { method: 'DELETE' })
}

export async function setUserRoles(id: string, roleIds: string[]): Promise<AdminUser> {
  const res = await request<{ user: AdminUser }>(`/api/admin/users/${encodeURIComponent(id)}/roles`, { method: 'PUT', body: { role_ids: roleIds } })
  return res.user
}

export function deleteAdminUser(id: string): Promise<void> {
  return request(`/api/admin/users/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

// ---------------------------------------------------------------------------
// Roles
// ---------------------------------------------------------------------------

export function listRoles(): Promise<{ roles: AdminRole[]; permissions: PermissionInfo[] }> {
  return request('/api/admin/roles')
}

/** Overwrites of every channel the member can see, by channel id (MANAGE_ROLES). */
export async function getChannelAccess(): Promise<Record<string, Overwrite[]>> {
  const res = await request<{ overwrites: Record<string, Overwrite[]> }>('/api/admin/channel-access')
  return res.overwrites
}

export interface RoleInput {
  name?: string
  description?: string
  permissions?: number
  position?: number
  color?: number
  clear_color?: boolean
  hoist?: boolean
  mentionable?: boolean
}

export async function createRole(input: RoleInput): Promise<AdminRole> {
  const res = await request<{ role: AdminRole }>('/api/admin/roles', { method: 'POST', body: { ...input } })
  return res.role
}

export async function updateRole(id: string, input: RoleInput): Promise<AdminRole> {
  const res = await request<{ role: AdminRole }>(`/api/admin/roles/${encodeURIComponent(id)}`, { method: 'PATCH', body: { ...input } })
  return res.role
}

export function deleteRole(id: string): Promise<void> {
  return request(`/api/admin/roles/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

// ---------------------------------------------------------------------------
// Invites
// ---------------------------------------------------------------------------

export async function listInvites(all: boolean): Promise<Invite[]> {
  const res = await request<{ invites: Invite[] }>('/api/admin/invites', { query: { all: all ? '1' : undefined } })
  return res.invites
}

export interface InviteInput {
  label?: string
  role_id?: string
  creates_guest?: boolean
  guest_ttl_hours?: number
  max_uses?: number
  expires_in_hours?: number
}

export async function createInvite(input: InviteInput): Promise<Invite> {
  const res = await request<{ invite: Invite }>('/api/admin/invites', { method: 'POST', body: { ...input } })
  return res.invite
}

export function revokeInvite(id: string): Promise<void> {
  return request(`/api/admin/invites/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

// ---------------------------------------------------------------------------
// Settings, audit log, updates, system
// ---------------------------------------------------------------------------

export type ServerSettings = Record<string, unknown>

export async function getServerSettings(): Promise<ServerSettings> {
  const res = await request<{ settings: ServerSettings }>('/api/admin/settings')
  return res.settings
}

export async function updateServerSettings(changes: ServerSettings): Promise<ServerSettings> {
  const res = await request<{ settings: ServerSettings }>('/api/admin/settings', { method: 'PATCH', body: { ...changes } })
  return res.settings
}

export interface AuditQuery {
  action?: string
  actor_id?: string
  target_id?: string
  outcome?: string
  ip?: string
  q?: string
  from?: string
  to?: string
  before?: number
  limit?: number
}

export function queryAudit(q: AuditQuery, signal?: AbortSignal): Promise<{ entries: AuditEntry[]; next_before: number | null }> {
  return request('/api/admin/audit', { query: { ...q }, signal })
}

export function verifyAudit(): Promise<{ valid: boolean; entries: number; first_broken_id: number | null }> {
  return request('/api/admin/audit/verify')
}

export function getUpdates(): Promise<UpdateStatus> {
  return request('/api/admin/updates')
}

export function checkUpdates(): Promise<UpdateStatus> {
  return request('/api/admin/updates/check', { method: 'POST', body: {} })
}

export function getSystemInfo(): Promise<SystemInfo> {
  return request('/api/admin/system')
}

export function getMetrics(): Promise<Metrics> {
  return request('/api/admin/metrics')
}

export type CheckStatus = 'ok' | 'warning' | 'error' | 'off'

export interface StatusCheck {
  name: 'database' | 'redis' | 'disk' | 'backups' | 'updates' | 'metrics'
  status: CheckStatus
  latency_ms?: number
  total_bytes?: number
  free_bytes?: number
  /** backups: newest complete backup; updates: last check. */
  at?: ISODate
  scheduled?: boolean
  /** updates: the newer release. */
  version?: string
  error?: string
}

export interface ServerStatus {
  status: CheckStatus
  checked_at: ISODate
  checks: StatusCheck[]
}

export function getServerStatus(): Promise<ServerStatus> {
  return request('/api/admin/status')
}

// ---------------------------------------------------------------------------
// Backups
// ---------------------------------------------------------------------------

export function listBackups(): Promise<BackupList> {
  return request('/api/admin/backups')
}

export async function createBackup(): Promise<BackupJob> {
  const res = await request<{ job: BackupJob }>('/api/admin/backups', { method: 'POST', body: {} })
  return res.job
}

export function backupDownloadUrl(name: string): Promise<{ url: string; expires_at: ISODate }> {
  return request(`/api/admin/backups/${encodeURIComponent(name)}/download`, { method: 'POST', body: {} })
}

export function deleteBackup(name: string): Promise<void> {
  return request(`/api/admin/backups/${encodeURIComponent(name)}`, { method: 'DELETE' })
}

// ---------------------------------------------------------------------------
// Backup schedule and off-site copies
// ---------------------------------------------------------------------------

export type BackupTarget = 'none' | 's3' | 'webdav'

export interface BackupSchedule {
  enabled: boolean
  interval_hours: number
  /** First run of the day (0-23) in the server's time zone. */
  hour: number
  keep: number
  target: BackupTarget
  /** Copies kept remotely; 0 keeps all. */
  remote_keep: number
  s3: { endpoint: string; region: string; bucket: string; prefix: string; access_key: string; path_style: boolean }
  webdav: { url: string; username: string }
  updated_at?: ISODate
}

export interface BackupScheduleState {
  last_run_at: ISODate | null
  last_backup?: string
  last_success_at: ISODate | null
  last_error?: string
  last_upload_at: ISODate | null
  last_upload_error?: string
}

export interface BackupScheduleView {
  schedule: BackupSchedule
  has_s3_secret_key: boolean
  has_webdav_password: boolean
  state: BackupScheduleState
  running: boolean
  next_run_at: ISODate | null
  time_zone: string
  available: boolean
}

/** Secrets are write-only: null keeps the stored value. */
export interface BackupScheduleInput extends BackupSchedule {
  s3_secret_key: string | null
  webdav_password: string | null
}

export function getBackupSchedule(): Promise<BackupScheduleView> {
  return request('/api/admin/backup-schedule')
}

export function saveBackupSchedule(input: BackupScheduleInput): Promise<BackupScheduleView> {
  return request('/api/admin/backup-schedule', { method: 'PUT', body: { ...input } })
}

export function testBackupSchedule(input: BackupScheduleInput): Promise<void> {
  return request('/api/admin/backup-schedule/test', { method: 'POST', body: { ...input } })
}

export function runBackupSchedule(): Promise<void> {
  return request('/api/admin/backup-schedule/run', { method: 'POST', body: {} })
}

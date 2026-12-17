// /api/users/me endpoints used by the client core (profile, MFA enrollment,
// passkeys, preferences and per-user volumes).

import { request, setAccessToken, upload } from './http'
import type { SessionInfo } from './admin'
import type { ISODate, MeResponse, MfaStatus, PresencePreference, Reauth, SelfUser, SocialLinks, TotpSetup, Locale } from './types'
import { createCredential, type JsonCreationOptions } from './webauthn'

export interface TokenRefresh {
  access_token: string
  expires_at: string
  mfa_enrollment_required: boolean
}

function applyToken(tok: TokenRefresh): TokenRefresh {
  setAccessToken(tok.access_token, tok.expires_at)
  return tok
}

export function getMe(): Promise<MeResponse> {
  return request<MeResponse>('/api/users/me')
}

export interface ProfilePatch {
  display_name?: string
  status_text?: string
  presence?: PresencePreference
  locale?: Locale
  /** Replaces all links; empty values remove a platform. */
  social_links?: SocialLinks
  read_receipts?: boolean
}

export async function updateMe(patch: ProfilePatch): Promise<SelfUser> {
  const res = await request<{ user: SelfUser }>('/api/users/me', { method: 'PATCH', body: { ...patch } })
  return res.user
}

export function getMfaStatus(): Promise<MfaStatus> {
  return request<MfaStatus>('/api/users/me/mfa')
}

export function setupTotp(): Promise<TotpSetup> {
  return request<TotpSetup>('/api/users/me/mfa/totp/setup', { method: 'POST', body: {} })
}

/** Enables TOTP; returns the one-time recovery codes and installs the fresh token. */
export async function enableTotp(code: string, reauth: Reauth): Promise<{ recovery_codes: string[]; token: TokenRefresh }> {
  const res = await request<{ recovery_codes: string[]; token: TokenRefresh }>('/api/users/me/mfa/totp/enable', {
    method: 'POST',
    body: { code, reauth: { ...reauth } },
  })
  applyToken(res.token)
  return res
}

/** Registers a new passkey for the signed-in account. */
export async function addPasskey(reauth: Reauth, name?: string, signal?: AbortSignal): Promise<{ token: TokenRefresh }> {
  const options = await request<JsonCreationOptions | { publicKey: JsonCreationOptions }>('/api/users/me/passkeys/begin', {
    method: 'POST',
    body: { reauth: { ...reauth } },
  })
  const credential = await createCredential(options, signal)
  const body: Record<string, unknown> = { credential }
  if (name) body.name = name
  const res = await request<{ token: TokenRefresh }>('/api/users/me/passkeys/finish', { method: 'POST', body })
  applyToken(res.token)
  return res
}

export async function getClientSettings(): Promise<Record<string, unknown>> {
  const res = await request<{ settings: Record<string, unknown> | null }>('/api/users/me/settings')
  return res.settings ?? {}
}

export async function putClientSettings(settings: Record<string, unknown>): Promise<void> {
  await request<void>('/api/users/me/settings', { method: 'PUT', body: { settings } })
}

export interface VolumeOverride {
  user_id: string
  volume: number
  muted: boolean
}

export async function getVolumes(): Promise<VolumeOverride[]> {
  const res = await request<{ volumes: VolumeOverride[] }>('/api/users/me/volumes')
  return res.volumes
}

export async function putVolume(userId: string, volume: number, muted: boolean): Promise<void> {
  await request<void>(`/api/users/me/volumes/${encodeURIComponent(userId)}`, {
    method: 'PUT',
    body: { volume, muted },
  })
}

export function uploadAvatar(file: Blob, name: string): Promise<{ avatar_file_id: string; avatar_url: string }> {
  return upload('/api/users/me/avatar', file, name, { method: 'PUT' })
}

export function deleteAvatar(): Promise<void> {
  return request<void>('/api/users/me/avatar', { method: 'DELETE' })
}

/** Changes the password; other sessions are signed out. */
export async function changePassword(currentPassword: string, newPassword: string): Promise<void> {
  const tok = await request<TokenRefresh>('/api/users/me/password', {
    method: 'POST',
    body: { current_password: currentPassword, new_password: newPassword },
  })
  applyToken(tok)
}

export async function listSessions(): Promise<SessionInfo[]> {
  const res = await request<{ sessions: SessionInfo[] }>('/api/users/me/sessions')
  return res.sessions
}

export function revokeSession(id: string): Promise<void> {
  return request<void>(`/api/users/me/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export function revokeOtherSessions(): Promise<{ revoked: number }> {
  return request('/api/users/me/sessions/revoke-others', { method: 'POST', body: {} })
}

export function disableTotp(reauth: Reauth): Promise<void> {
  return request<void>('/api/users/me/mfa/totp/disable', { method: 'POST', body: { reauth: { ...reauth } } })
}

export async function regenerateRecoveryCodes(reauth: Reauth): Promise<string[]> {
  const res = await request<{ recovery_codes: string[] }>('/api/users/me/mfa/recovery-codes', { method: 'POST', body: { reauth: { ...reauth } } })
  return res.recovery_codes
}

export interface Passkey {
  id: string
  name: string
  credential_id: string
  backup_eligible: boolean
  backup_state: boolean
  clone_warning: boolean
  transports: string[]
  created_at: ISODate
  last_used_at: ISODate | null
}

export async function listPasskeys(): Promise<Passkey[]> {
  const res = await request<{ passkeys: Passkey[] }>('/api/users/me/passkeys')
  return res.passkeys
}

export function renamePasskey(id: string, name: string): Promise<unknown> {
  return request(`/api/users/me/passkeys/${encodeURIComponent(id)}`, { method: 'PATCH', body: { name } })
}

export function deletePasskey(id: string, reauth: Reauth): Promise<void> {
  return request<void>(`/api/users/me/passkeys/${encodeURIComponent(id)}`, { method: 'DELETE', body: { reauth: { ...reauth } } })
}

export interface LinkedIdentity {
  id: string
  provider: string
  email: string | null
  created_at: ISODate
  last_login_at: ISODate | null
}

export async function listIdentities(): Promise<LinkedIdentity[]> {
  const res = await request<{ identities: LinkedIdentity[] }>('/api/users/me/identities')
  return res.identities
}

/** Returns the URL that starts linking an SSO identity (a full-page redirect). */
export async function linkIdentity(reauth: Reauth): Promise<string> {
  const res = await request<{ url: string }>('/api/users/me/identities/link', { method: 'POST', body: { reauth: { ...reauth } } })
  return res.url
}

export function unlinkIdentity(id: string, reauth: Reauth): Promise<void> {
  return request<void>(`/api/users/me/identities/${encodeURIComponent(id)}`, { method: 'DELETE', body: { reauth: { ...reauth } } })
}

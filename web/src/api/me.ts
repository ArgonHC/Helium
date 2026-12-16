// /api/users/me endpoints used by the client core (profile, MFA enrollment,
// passkeys, preferences and per-user volumes).

import { request, setAccessToken, upload } from './http'
import type { MeResponse, MfaStatus, PresencePreference, Reauth, SelfUser, TotpSetup, Locale } from './types'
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

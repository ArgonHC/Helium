// Moderation endpoints (/api/moderation): voice actions, timeouts, kicks and bans.

import { request } from './http'
import type { ISODate, UUID } from './types'

export interface Ban {
  id: UUID
  user_id: UUID | null
  ip_range: string | null
  reason: string | null
  created_by: UUID | null
  created_at: ISODate
  expires_at: ISODate | null
  revoked_at: ISODate | null
}

const base = (userId: string) => `/api/moderation/users/${encodeURIComponent(userId)}`

/** Disconnects a user from voice. */
export function voiceKick(userId: string): Promise<void> {
  return request(`${base(userId)}/voice-kick`, { method: 'POST', body: {} })
}

/** Moves a user to another voice channel. */
export function moveUser(userId: string, channelId: string): Promise<void> {
  return request(`${base(userId)}/move`, { method: 'POST', body: { channel_id: channelId } })
}

/** Server mute / deafen (persistent until lifted). */
export function setVoiceRestrictions(userId: string, change: { server_mute?: boolean; server_deaf?: boolean }): Promise<{ server_mute: boolean; server_deaf: boolean }> {
  return request(`${base(userId)}/voice`, { method: 'PUT', body: { ...change } })
}

/** Times a member out for `seconds` (60 s to 28 days); returns the end. */
export function timeoutUser(userId: string, seconds: number, reason?: string): Promise<{ timeout_until: ISODate | null }> {
  return request(`${base(userId)}/timeout`, { method: 'PUT', body: reason ? { duration_seconds: seconds, reason } : { duration_seconds: seconds } })
}

export function liftTimeout(userId: string): Promise<{ timeout_until: ISODate | null }> {
  return request(`${base(userId)}/timeout`, { method: 'DELETE' })
}

/** Ends all sessions of a user; they can sign in again. */
export function kickUser(userId: string, reason?: string): Promise<void> {
  return request(`${base(userId)}/kick`, { method: 'POST', body: reason ? { reason } : {} })
}

export interface BanInput {
  reason?: string
  /** Omitted for a permanent ban. */
  duration_hours?: number
  ban_ip?: boolean
}

export function banUser(userId: string, input: BanInput): Promise<Ban> {
  return request(`${base(userId)}/ban`, { method: 'POST', body: { ...input } })
}

export function banIpRange(input: { ip_range: string; reason?: string; duration_hours?: number }): Promise<Ban> {
  return request('/api/moderation/bans/ip', { method: 'POST', body: { ...input } })
}

export async function listBans(all: boolean): Promise<Ban[]> {
  const res = await request<{ bans: Ban[] }>('/api/moderation/bans', { query: { all: all ? 'true' : undefined } })
  return res.bans
}

export function revokeBan(id: string): Promise<void> {
  return request(`/api/moderation/bans/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

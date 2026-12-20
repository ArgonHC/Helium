// Federation with other Helium servers (docs/api.md "Federation").

import { beforeExternalNavigation } from '../native'
import { request } from './http'
import type { ISODate, UUID } from './types'

/**
 * Trust direction seen from this server: "inbound" lets the other server's
 * users sign in here, "outbound" lets this server's users sign in there.
 */
export type TrustDirection = 'both' | 'inbound' | 'outbound' | 'none'

/** An active connection as shown to members (dashboard, member badges). */
export interface ConnectedServer {
  id: UUID
  server_id: UUID
  name: string
  url: string
  trust: TrustDirection
  reachable: boolean
  /** Users online on that server (null while it is not reachable). */
  online_users: number | null
  /** Users of that server who are online here. */
  here_online: number
  last_seen_at: ISODate | null
}

/** Why the last exchange with a peer failed (null when it worked). */
export type PeerError = 'not_added' | 'remote_removed' | 'unreachable' | 'invalid_response' | 'bad_signature'

export interface FederationPeer {
  id: UUID
  server_id: UUID
  name: string
  url: string
  fingerprint: string
  status: 'pending' | 'active'
  trust_inbound: boolean
  remote_trusts_us: boolean
  trust: TrustDirection
  default_role_id: UUID | null
  require_approval: boolean
  remote_version: string | null
  reachable: boolean
  online_users: number | null
  here_online: number
  /** Accounts of the peer's users on this server. */
  accounts: number
  last_seen_at: ISODate | null
  last_error: PeerError | null
  activated_at: ISODate | null
  created_at: ISODate
}

export interface ServerIdentity {
  server_id: UUID
  name: string
  url: string
  fingerprint: string
}

/** A channel of this server shared with another server. */
export interface ChannelShare {
  id: UUID
  channel_id: UUID
  channel_name: string
  peer_id: UUID
  /** The other server accepted the channel and receives its messages. */
  subscribed: boolean
  last_delivered_at: ISODate | null
  /** Why the last delivery failed (a peer error or an API error code). */
  last_error: string | null
  created_at: ISODate
}

/** A channel another server offers, and its local copy once accepted. */
export interface ChannelLink {
  id: UUID
  server_id: UUID
  server_name: string
  remote_channel_id: UUID
  remote_name: string
  remote_topic: string | null
  /** False once the other server stopped sharing it (the copy stays readable). */
  offered: boolean
  /** The local copy (null until accepted). */
  channel_id: UUID | null
  accepted_at: ISODate | null
  created_at: ISODate
}

export interface FederationOverview {
  server: ServerIdentity
  peers: FederationPeer[]
  shares: ChannelShare[]
  links: ChannelLink[]
}

export interface PeerPreview {
  server_id: UUID
  name: string
  url: string
  fingerprint: string
}

export type PeerSettings = {
  trust_inbound: boolean
  default_role_id: UUID | null
  require_approval: boolean
}

export interface RefreshResult {
  peer: FederationPeer
  /** The key changed; unless confirmed with its fingerprint, nothing was saved. */
  key_changed: boolean
  fingerprint: string
}

export interface AuthorizeInfo {
  server: { server_id: UUID; name: string; url: string }
  /** The other server lets users of this server sign in. */
  trusts_us: boolean
  /** The signed-in account may sign in elsewhere (not a guest or a visitor). */
  user_allowed: boolean
  cancel_url: string | null
}

export function listConnectedServers(): Promise<ConnectedServer[]> {
  return request<ConnectedServer[]>('/api/federation/servers')
}

export function getFederation(): Promise<FederationOverview> {
  return request<FederationOverview>('/api/admin/federation')
}

export function previewPeer(url: string): Promise<PeerPreview> {
  return request<PeerPreview>('/api/admin/federation/preview', { method: 'POST', body: { url } })
}

export function addPeer(input: PeerSettings & { url: string; fingerprint: string }): Promise<FederationPeer> {
  return request<FederationPeer>('/api/admin/federation/peers', { method: 'POST', body: { ...input } })
}

export function updatePeer(id: UUID, settings: PeerSettings): Promise<FederationPeer> {
  return request<FederationPeer>(`/api/admin/federation/peers/${encodeURIComponent(id)}`, { method: 'PATCH', body: { ...settings } })
}

/** Fetches the peer's identity again; pass the new fingerprint to accept a changed key. */
export function refreshPeer(id: UUID, fingerprint = ''): Promise<RefreshResult> {
  return request<RefreshResult>(`/api/admin/federation/peers/${encodeURIComponent(id)}/refresh`, { method: 'POST', body: { fingerprint } })
}

export function removePeer(id: UUID): Promise<void> {
  return request(`/api/admin/federation/peers/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export function shareChannel(peerId: UUID, channelId: UUID): Promise<ChannelShare> {
  return request<ChannelShare>(`/api/admin/federation/peers/${encodeURIComponent(peerId)}/shares`, {
    method: 'POST',
    body: { channel_id: channelId },
  })
}

export function unshareChannel(shareId: UUID): Promise<void> {
  return request(`/api/admin/federation/shares/${encodeURIComponent(shareId)}`, { method: 'DELETE' })
}

/** Creates the local copy of an offered channel. */
export function acceptChannel(linkId: UUID, input: { name: string; parent_id: UUID | null }): Promise<ChannelLink> {
  return request<ChannelLink>(`/api/admin/federation/links/${encodeURIComponent(linkId)}/accept`, { method: 'POST', body: { ...input } })
}

/** Deletes the local copy; the offer stays and can be accepted again. */
export function leaveChannel(linkId: UUID): Promise<void> {
  return request(`/api/admin/federation/links/${encodeURIComponent(linkId)}/leave`, { method: 'POST' })
}

export function getAuthorizeInfo(server: string, state: string): Promise<AuthorizeInfo> {
  const q = new URLSearchParams({ server, state })
  return request<AuthorizeInfo>(`/api/federation/authorize?${q.toString()}`)
}

export function authorize(server: string, state: string, nonce: string): Promise<{ redirect: string }> {
  return request<{ redirect: string }>('/api/federation/authorize', { method: 'POST', body: { server, state, nonce } })
}

/** Starts a sign-in with an account of a trusted server (browser redirect). */
export async function startFederatedLogin(peerId: UUID): Promise<void> {
  await beforeExternalNavigation()
  window.location.assign(`/api/auth/federation/start?server=${encodeURIComponent(peerId)}`)
}

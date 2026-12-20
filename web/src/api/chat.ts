// Channels, messages, direct messages, files and voice helpers (REST).

import { request, upload, type UploadOptions } from './http'
import type { ChannelKind, ChannelView, DMView, IceServer, MediaItem, MessageThread, MessageView, ReadState, UploadedFile, UserView, VoiceState } from './types'

/** A conversation is either a channel or a direct message thread. */
export type Conversation = { kind: 'channel'; id: string } | { kind: 'dm'; id: string }

export function conversationKey(c: Conversation): string {
  return `${c.kind === 'channel' ? 'c' : 'd'}:${c.id}`
}

export function parseConversationKey(key: string): Conversation | null {
  const [prefix, id] = key.split(':', 2)
  if (!id) return null
  if (prefix === 'c') return { kind: 'channel', id }
  if (prefix === 'd') return { kind: 'dm', id }
  return null
}

function base(c: Conversation): string {
  return c.kind === 'channel' ? `/api/channels/${encodeURIComponent(c.id)}` : `/api/dms/${encodeURIComponent(c.id)}`
}

export interface HistoryQuery {
  before?: string
  after?: string
  around?: string
  limit?: number
}

/** Message history, newest first (as returned by the server). */
export async function listMessages(c: Conversation, q: HistoryQuery = {}, signal?: AbortSignal): Promise<MessageView[]> {
  const res = await request<{ messages: MessageView[] }>(`${base(c)}/messages`, {
    query: { before: q.before, after: q.after, around: q.around, limit: q.limit },
    signal,
  })
  return res.messages
}

export interface SendMessageInput {
  content: string
  reply_to_id?: string
  attachment_ids?: string[]
  nonce?: string
}

export function sendMessage(c: Conversation, input: SendMessageInput): Promise<MessageView> {
  const body: Record<string, unknown> = { content: input.content }
  if (input.reply_to_id) body.reply_to_id = input.reply_to_id
  if (input.attachment_ids?.length) body.attachment_ids = input.attachment_ids
  if (input.nonce) body.nonce = input.nonce
  return request<MessageView>(`${base(c)}/messages`, { method: 'POST', body })
}

/** A message with a page of its replies, oldest first. */
export function listReplies(id: string, q: { after?: string; limit?: number } = {}, signal?: AbortSignal): Promise<MessageThread> {
  return request<MessageThread>(`/api/messages/${encodeURIComponent(id)}/replies`, { query: { after: q.after, limit: q.limit }, signal })
}

/** Pins or unpins a message (MANAGE_MESSAGES in channels). */
export function setPinned(id: string, pinned: boolean): Promise<MessageView> {
  return request<MessageView>(`/api/messages/${encodeURIComponent(id)}/pin`, { method: pinned ? 'PUT' : 'DELETE' })
}

/** Pinned messages of a conversation, latest pin first. */
export async function listPins(c: Conversation, signal?: AbortSignal): Promise<MessageView[]> {
  const res = await request<{ messages: MessageView[] }>(`${base(c)}/pins`, { signal })
  return res.messages
}

export interface MediaQuery {
  before?: string
  /** Images and videos (default) or all files. */
  kind?: 'media' | 'all'
  /** Messages per page (default 30). */
  limit?: number
}

/** Attachments of a conversation, newest first. */
export async function listMedia(c: Conversation, q: MediaQuery = {}, signal?: AbortSignal): Promise<MediaItem[]> {
  const res = await request<{ items: MediaItem[] }>(`${base(c)}/media`, {
    query: { before: q.before, kind: q.kind === 'all' ? 'all' : undefined, limit: q.limit },
    signal,
  })
  return res.items
}

export function editMessage(id: string, content: string): Promise<MessageView> {
  return request<MessageView>(`/api/messages/${encodeURIComponent(id)}`, { method: 'PATCH', body: { content } })
}

export function deleteMessage(id: string): Promise<void> {
  return request<void>(`/api/messages/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

function reactionPath(id: string, emoji: string): string {
  return `/api/messages/${encodeURIComponent(id)}/reactions/${encodeURIComponent(emoji)}`
}

export function addReaction(id: string, emoji: string): Promise<void> {
  return request<void>(reactionPath(id, emoji), { method: 'PUT' })
}

export function removeReaction(id: string, emoji: string): Promise<void> {
  return request<void>(reactionPath(id, emoji), { method: 'DELETE' })
}

export function getMessage(id: string): Promise<MessageView> {
  return request<MessageView>(`/api/messages/${encodeURIComponent(id)}`)
}

export function ackConversation(c: Conversation, messageId: string): Promise<void> {
  return request<void>(`${base(c)}/ack`, { method: 'POST', body: { message_id: messageId } })
}

export interface SearchQuery {
  q: string
  channel_id?: string
  author_id?: string
  before?: string
  limit?: number
}

export async function searchMessages(q: SearchQuery, signal?: AbortSignal): Promise<MessageView[]> {
  const res = await request<{ messages: MessageView[] }>('/api/search', { query: { ...q }, signal })
  return res.messages
}

export async function getReadStates(): Promise<ReadState[]> {
  const res = await request<{ read_states: ReadState[] }>('/api/read-states')
  return res.read_states
}

export async function listChannels(): Promise<ChannelView[]> {
  const res = await request<{ channels: ChannelView[] }>('/api/channels')
  return res.channels
}

export async function getVoiceStates(channelId: string): Promise<VoiceState[]> {
  const res = await request<{ voice_states: VoiceState[] }>(`/api/channels/${encodeURIComponent(channelId)}/voice`)
  return res.voice_states
}

/** Fields accepted when creating or editing a channel (docs/api.md). */
export interface ChannelInput {
  kind?: 'category' | 'text' | 'voice'
  name?: string
  parent_id?: string
  topic?: string
  position?: number
  temporary?: boolean
  is_afk?: boolean
  max_participants?: number
  /** An empty string removes the password. */
  password?: string
  audio_bitrate?: number
  audio_stereo?: boolean
  audio_music_mode?: boolean
  video_enabled?: boolean
  e2ee_enabled?: boolean
  force_push_to_talk?: boolean
  slowmode_seconds?: number
  retention_days?: number
  clear_parent?: boolean
  clear_max_participants?: boolean
  clear_retention_days?: boolean
}

export type CreateChannelInput = ChannelInput & { kind: 'category' | 'text' | 'voice'; name: string }

export function createChannel(input: CreateChannelInput): Promise<ChannelView> {
  return request<ChannelView>('/api/channels', { method: 'POST', body: { ...input } })
}

export function updateChannel(id: string, input: ChannelInput): Promise<ChannelView> {
  return request<ChannelView>(`/api/channels/${encodeURIComponent(id)}`, { method: 'PATCH', body: { ...input } })
}

export function deleteChannel(id: string): Promise<void> {
  return request<void>(`/api/channels/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export interface ChannelPosition {
  id: string
  parent_id: string | null
  position: number
}

/** Moves channels (MANAGE_CHANNELS); the server broadcasts channels.update. */
export function reorderChannels(items: ChannelPosition[]): Promise<void> {
  return request<void>('/api/channels/positions', { method: 'PUT', body: { items } })
}

/** A permission overwrite for a role, a member or (everyone: true) every member. */
export interface Overwrite {
  role_id?: string
  user_id?: string
  everyone?: boolean
  allow: number
  deny: number
}

/** The overwrites of a parent channel, which apply before the channel's own. */
export interface InheritedLevel {
  channel_id: string
  name: string
  kind: ChannelKind
  overwrites: Overwrite[]
}

export interface ChannelOverwrites {
  overwrites: Overwrite[]
  /** Parents of the channel, root first. */
  inherited: InheritedLevel[]
}

export function getOverwrites(channelId: string): Promise<ChannelOverwrites> {
  return request<ChannelOverwrites>(`/api/channels/${encodeURIComponent(channelId)}/overwrites`)
}

export function putOverwrites(channelId: string, overwrites: Overwrite[]): Promise<void> {
  return request<void>(`/api/channels/${encodeURIComponent(channelId)}/overwrites`, { method: 'PUT', body: { overwrites } })
}

export async function listDMs(): Promise<DMView[]> {
  const res = await request<{ dms: DMView[] }>('/api/dms')
  return res.dms
}

export function openDM(userId: string): Promise<DMView> {
  return request<DMView>('/api/dms', { method: 'POST', body: { user_id: userId } })
}

export async function listUsers(): Promise<UserView[]> {
  const res = await request<{ users: UserView[] }>('/api/users')
  return res.users
}

export function getUser(id: string): Promise<{ user: UserView; voice_channel_id: string | null }> {
  return request(`/api/users/${encodeURIComponent(id)}`)
}

export function uploadFile(file: File, opts: UploadOptions = {}): Promise<UploadedFile> {
  return upload<UploadedFile>('/api/files', file, file.name, opts)
}

export function getIceServers(): Promise<{ ice_servers: IceServer[]; expires_at: string }> {
  return request('/api/voice/ice-servers')
}

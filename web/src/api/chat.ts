// Channels, messages, direct messages, files and voice helpers (REST).

import { request, upload, type UploadOptions } from './http'
import type { ChannelView, DMView, IceServer, MessageView, ReadState, UploadedFile, UserView, VoiceState } from './types'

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

export function editMessage(id: string, content: string): Promise<MessageView> {
  return request<MessageView>(`/api/messages/${encodeURIComponent(id)}`, { method: 'PATCH', body: { content } })
}

export function deleteMessage(id: string): Promise<void> {
  return request<void>(`/api/messages/${encodeURIComponent(id)}`, { method: 'DELETE' })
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

export interface CreateChannelInput {
  kind: 'category' | 'text' | 'voice'
  name: string
  parent_id?: string
  topic?: string
  temporary?: boolean
  password?: string
  max_participants?: number
}

export function createChannel(input: CreateChannelInput): Promise<ChannelView> {
  return request<ChannelView>('/api/channels', { method: 'POST', body: { ...input } })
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

export function uploadFile(file: File, opts: UploadOptions = {}): Promise<UploadedFile> {
  return upload<UploadedFile>('/api/files', file, file.name, opts)
}

export function getIceServers(): Promise<{ ice_servers: IceServer[]; expires_at: string }> {
  return request('/api/voice/ice-servers')
}

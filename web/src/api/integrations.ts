// Incoming webhooks and bot accounts (MANAGE_SERVER).

import { request } from './http'
import type { AccountStatus } from './admin'
import type { ISODate, UUID } from './types'

export interface Webhook {
  id: UUID
  channel_id: UUID
  name: string
  created_by: UUID | null
  created_at: ISODate
  last_used_at: ISODate | null
}

/** A webhook with its URL, returned once when created or reset. */
export interface WebhookSecret {
  webhook: Webhook
  url: string
}

export interface Bot {
  user_id: UUID
  username: string
  display_name: string | null
  account_status: AccountStatus
  has_token: boolean
  created_by: UUID | null
  created_at: ISODate
  last_used_at: ISODate | null
}

/** A bot with its token, returned once when created or reset. */
export interface BotSecret {
  bot: Bot
  token: string
}

export async function listWebhooks(): Promise<Webhook[]> {
  const res = await request<{ webhooks: Webhook[] }>('/api/admin/webhooks')
  return res.webhooks
}

export function createWebhook(input: { channel_id: UUID; name: string }): Promise<WebhookSecret> {
  return request('/api/admin/webhooks', { method: 'POST', body: input })
}

export async function updateWebhook(id: UUID, input: { channel_id: UUID; name: string }): Promise<Webhook> {
  const res = await request<{ webhook: Webhook }>(`/api/admin/webhooks/${encodeURIComponent(id)}`, { method: 'PATCH', body: input })
  return res.webhook
}

export function resetWebhookToken(id: UUID): Promise<WebhookSecret> {
  return request(`/api/admin/webhooks/${encodeURIComponent(id)}/token`, { method: 'POST' })
}

export function deleteWebhook(id: UUID): Promise<void> {
  return request(`/api/admin/webhooks/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export async function listBots(): Promise<Bot[]> {
  const res = await request<{ bots: Bot[] }>('/api/admin/bots')
  return res.bots
}

export function createBot(input: { username: string; display_name?: string }): Promise<BotSecret> {
  return request('/api/admin/bots', { method: 'POST', body: input })
}

export function resetBotToken(userId: UUID): Promise<BotSecret> {
  return request(`/api/admin/bots/${encodeURIComponent(userId)}/token`, { method: 'POST' })
}

export function revokeBotToken(userId: UUID): Promise<void> {
  return request(`/api/admin/bots/${encodeURIComponent(userId)}/token`, { method: 'DELETE' })
}

// Custom server emojis (/api/emojis).

import { request, upload } from './http'
import type { CustomEmoji } from './types'

export async function listEmojis(): Promise<CustomEmoji[]> {
  const res = await request<{ emojis: CustomEmoji[] }>('/api/emojis')
  return res.emojis
}

/** Uploads an image as a new emoji (MANAGE_SERVER). */
export function createEmoji(name: string, file: Blob, fileName: string): Promise<CustomEmoji> {
  return upload(`/api/emojis?name=${encodeURIComponent(name)}`, file, fileName)
}

export function renameEmoji(id: string, name: string): Promise<CustomEmoji> {
  return request(`/api/emojis/${encodeURIComponent(id)}`, { method: 'PATCH', body: { name } })
}

export function deleteEmoji(id: string): Promise<void> {
  return request(`/api/emojis/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

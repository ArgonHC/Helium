// Server icon and dashboard banners (/api/branding, /api/banners).

import { request, upload } from './http'
import type { Banner, BannersView } from './types'

export function listBanners(): Promise<BannersView> {
  return request<BannersView>('/api/banners')
}

/** Replaces the Helium logo with an own image (MANAGE_SERVER). */
export function setServerIcon(file: Blob, fileName: string): Promise<{ icon_url: string }> {
  return upload('/api/admin/branding/icon', file, fileName, { method: 'PUT' })
}

/** Restores the Helium logo. */
export function removeServerIcon(): Promise<void> {
  return request('/api/admin/branding/icon', { method: 'DELETE' })
}

export interface BannerInput {
  title: string
  text: string
  link_url: string
}

export function createBanner(input: BannerInput, file: Blob, fileName: string): Promise<Banner> {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(input)) if (v.trim()) q.set(k, v.trim())
  const query = q.toString()
  return upload(`/api/admin/banners${query ? `?${query}` : ''}`, file, fileName)
}

export function updateBanner(id: string, input: BannerInput): Promise<Banner> {
  return request(`/api/admin/banners/${encodeURIComponent(id)}`, { method: 'PATCH', body: { ...input } })
}

export function replaceBannerImage(id: string, file: Blob, fileName: string): Promise<Banner> {
  return upload(`/api/admin/banners/${encodeURIComponent(id)}/image`, file, fileName, { method: 'PUT' })
}

/** Stores the display order (every banner id exactly once). */
export function orderBanners(ids: string[]): Promise<BannersView> {
  return request('/api/admin/banners/order', { method: 'PUT', body: { ids } })
}

export function deleteBanner(id: string): Promise<void> {
  return request(`/api/admin/banners/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

// Dashboard banners: loaded by the dashboard and the admin page, replaced by
// every banners.update socket event.

import { create } from 'zustand'
import { listBanners } from '../api/branding'
import type { Banner, BannersView } from '../api/types'

/** Signed file URLs last one to two hours: reload the list in time. */
export const BANNER_RENEW_MS = 45 * 60_000

interface BannersState {
  banners: Banner[]
  /** Seconds between slides (0 = only manually). */
  intervalSeconds: number
  /** When the list (and its signed image URLs) arrived; 0 = never. */
  loadedAt: number
  load: () => Promise<void>
  /** Loads the list unless it is younger than BANNER_RENEW_MS. */
  ensureFresh: () => Promise<void>
  apply: (v: BannersView) => void
  reset: () => void
}

export const useBanners = create<BannersState>((set, get) => ({
  banners: [],
  intervalSeconds: 0,
  loadedAt: 0,
  async load() {
    get().apply(await listBanners())
  },
  async ensureFresh() {
    if (Date.now() - get().loadedAt < BANNER_RENEW_MS) return
    await get().load()
  },
  apply: (v) => set({ banners: v.banners, intervalSeconds: v.interval_seconds, loadedAt: Date.now() }),
  reset: () => set({ banners: [], intervalSeconds: 0, loadedAt: 0 }),
}))

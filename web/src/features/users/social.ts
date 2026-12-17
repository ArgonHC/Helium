// Social links on profiles: the supported platforms (same keys and order as
// server/internal/profile) and the links built from the stored values.

import type { SocialLinks } from '../../api/types'

export interface SocialPlatform {
  key: string
  name: string
  /** Example input, shown as placeholder. */
  example: string
  /** Profile URL for platforms with public profile pages. */
  url?: (value: string) => string
}

export const SOCIAL_PLATFORMS: readonly SocialPlatform[] = [
  { key: 'battlenet', name: 'Battle.net', example: 'Name#1234' },
  {
    key: 'steam',
    name: 'Steam',
    example: 'steamcommunity.com/id/name',
    url: (v) => `https://steamcommunity.com/${/^7656\d{13}$/.test(v) ? 'profiles' : 'id'}/${encodeURIComponent(v)}`,
  },
  { key: 'epic', name: 'Epic Games', example: 'Name' },
  { key: 'riot', name: 'Riot Games', example: 'Name#EUW' },
  { key: 'ea', name: 'EA', example: 'Name' },
  { key: 'ubisoft', name: 'Ubisoft Connect', example: 'Name' },
  { key: 'xbox', name: 'Xbox', example: 'Gamertag' },
  { key: 'playstation', name: 'PlayStation', example: 'Online-ID' },
  { key: 'nintendo', name: 'Nintendo Switch', example: 'SW-1234-5678-9012' },
  { key: 'discord', name: 'Discord', example: 'name' },
  { key: 'twitch', name: 'Twitch', example: 'twitch.tv/name', url: (v) => `https://www.twitch.tv/${encodeURIComponent(v)}` },
  { key: 'youtube', name: 'YouTube', example: '@name', url: (v) => `https://www.youtube.com/@${encodeURIComponent(v.replace(/^@/, ''))}` },
]

export interface ProfileLink {
  platform: SocialPlatform
  value: string
  url: string | null
}

/** The links of a profile in display order; unknown platforms are skipped. */
export function profileLinks(links: SocialLinks | undefined): ProfileLink[] {
  if (!links) return []
  const out: ProfileLink[] = []
  for (const platform of SOCIAL_PLATFORMS) {
    const value = links[platform.key]?.trim()
    if (value) out.push({ platform, value, url: platform.url ? platform.url(value) : null })
  }
  return out
}

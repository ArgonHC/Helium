// WoW Forever: the main character of every member (shown in voice
// channels). Loaded while the app is enabled, after every ready and
// apps.update, and kept current by wow.characters events, which also tell
// open profiles to reload a member's characters.

import { useQuery } from '@tanstack/react-query'
import { create } from 'zustand'
import { listWoWCharacters, listWoWMains, type WoWMain } from '../../../api/apps'
import { socket } from '../../../api/socket'
import { useRealtime } from '../../../stores/realtime'
import { parseWoWSettings, WOW_APP, type WoWPublicSettings } from './settings'

interface WoWState {
  mains: Record<string, WoWMain>
  /** Bumped when a member's characters change (part of query keys). */
  revision: Record<string, number>
}

export const useWoW = create<WoWState>(() => ({ mains: {}, revision: {} }))

let loadGeneration = 0

/** Reloads all mains, or clears them while the app is off. */
export function reloadWoWMains(): void {
  const generation = ++loadGeneration
  if (!useRealtime.getState().apps[WOW_APP]) {
    useWoW.setState({ mains: {} })
    return
  }
  listWoWMains().then(
    (mains) => {
      if (generation === loadGeneration) useWoW.setState({ mains })
    },
    (err: unknown) => console.warn('loading WoW characters failed', err),
  )
}

/** Applies a wow.characters event. */
export function applyWoWCharacters(userId: string, main: WoWMain | null): void {
  useWoW.setState((s) => {
    const mains = { ...s.mains }
    if (main) mains[userId] = main
    else delete mains[userId]
    return { mains, revision: { ...s.revision, [userId]: (s.revision[userId] ?? 0) + 1 } }
  })
}

// The realtime store applies ready/apps.update first (connection.ts).
socket.events.on('ready', () => queueMicrotask(reloadWoWMains))
socket.events.on('apps.update', () => queueMicrotask(reloadWoWMains))
socket.events.on('wow.characters', ({ user_id, main }) => applyWoWCharacters(user_id, main))

/** The WoW Forever settings while the app is enabled, else null. */
export function useWoWSettings(): WoWPublicSettings | null {
  const settings = useRealtime((s) => s.apps[WOW_APP]?.settings)
  const enabled = useRealtime((s) => !!s.apps[WOW_APP])
  return enabled ? parseWoWSettings(settings) : null
}

/** A member's main character, when it is shown in voice channels. */
export function useVoiceMain(userId: string): WoWMain | null {
  const settings = useWoWSettings()
  const main = useWoW((s) => s.mains[userId])
  return settings?.show_in_voice && main ? main : null
}

/** Loads a member's characters; reloads when they change. */
export function useWoWCharacters(userId: string | undefined, enabled = true) {
  const revision = useWoW((s) => (userId ? (s.revision[userId] ?? 0) : 0))
  return useQuery({
    queryKey: ['wow', 'characters', userId, revision],
    queryFn: () => listWoWCharacters(userId),
    enabled: enabled && !!userId,
    // Avatar links are signed for about an hour.
    staleTime: 30 * 60_000,
  })
}

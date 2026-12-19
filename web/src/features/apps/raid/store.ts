// Raid roles per voice channel and member. Loaded while the Raid Voices app
// is enabled (after every ready and apps.update, since events may have been
// missed), kept current by raid.roles events.

import { useTranslation } from 'react-i18next'
import { create } from 'zustand'
import { listRaidRoles, type RaidAssignments } from '../../../api/apps'
import { socket } from '../../../api/socket'
import { DUCK_GAIN } from '../../../audio/mixer'
import { useRealtime } from '../../../stores/realtime'
import { duckGain, parseRaidSettings, RAID_APP, raidRoleName, type RaidRole, type RaidSettings } from './settings'

interface RaidState {
  roles: RaidAssignments
}

export const useRaid = create<RaidState>(() => ({ roles: {} }))

let loadGeneration = 0

/** Reloads all raid roles, or clears them while the app is off. */
export function reloadRaidRoles(): void {
  const generation = ++loadGeneration
  if (!useRealtime.getState().apps[RAID_APP]) {
    useRaid.setState({ roles: {} })
    return
  }
  listRaidRoles().then(
    (roles) => {
      if (generation === loadGeneration) useRaid.setState({ roles })
    },
    (err: unknown) => console.warn('loading raid roles failed', err),
  )
}

// The realtime store applies ready/apps.update first (connection.ts).
socket.events.on('ready', () => queueMicrotask(reloadRaidRoles))
socket.events.on('apps.update', () => queueMicrotask(reloadRaidRoles))
socket.events.on('raid.roles', ({ channel_id, roles }) => {
  useRaid.setState((s) => {
    const next = { ...s.roles }
    if (Object.keys(roles).length > 0) next[channel_id] = roles
    else delete next[channel_id]
    return { roles: next }
  })
})

/** The Raid Voices settings while the app is enabled, else null. */
export function currentRaidSettings(): RaidSettings | null {
  const app = useRealtime.getState().apps[RAID_APP]
  return app ? parseRaidSettings(app.settings) : null
}

export function useRaidSettings(): RaidSettings | null {
  const settings = useRealtime((s) => s.apps[RAID_APP]?.settings)
  const enabled = useRealtime((s) => !!s.apps[RAID_APP])
  return enabled ? parseRaidSettings(settings) : null
}

/** Role of a member in a channel (null without a role or app). */
export function findRaidRole(settings: RaidSettings | null, key: string | undefined): RaidRole | null {
  if (!settings || !key) return null
  return settings.roles.find((r) => r.key === key) ?? null
}

export function useRaidRole(channelId: string | null | undefined, userId: string): RaidRole | null {
  const settings = useRaidSettings()
  const key = useRaid((s) => (channelId ? s.roles[channelId]?.[userId] : undefined))
  return findRaidRole(settings, key)
}

/** The role and its shown name, for labels. */
export function useRaidRoleLabel(channelId: string | null | undefined, userId: string): { role: RaidRole; name: string } | null {
  const { t } = useTranslation()
  const role = useRaidRole(channelId, userId)
  return role ? { role, name: raidRoleName(role, t) } : null
}

/**
 * How much to lower everyone else while a priority speaker talks: members
 * with a priority raid role use the app's ducking, others the default.
 */
export function priorityDuckGain(channelId: string, userId: string): number {
  const settings = currentRaidSettings()
  const role = findRaidRole(settings, useRaid.getState().roles[channelId]?.[userId])
  return settings && role?.priority ? duckGain(settings.ducking_db) : DUCK_GAIN
}

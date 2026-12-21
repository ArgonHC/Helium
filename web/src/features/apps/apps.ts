// Apps bundled with the server: catalog metadata for the UI and the
// permission check members use for app features. The server checks every
// request; this only decides what is shown.

import { Permission, hasPermission } from '../../api/permissions'
import type { AppView } from '../../api/types'
import type { IconName } from '../../components/icons'
import { useRealtime } from '../../stores/realtime'

/** Icons of the bundled apps (names and descriptions are in i18n apps.<id>). */
export const APP_ICONS: Record<string, IconName> = {
  'raid-voices': 'crown',
  'wow-forever': 'shield',
  soundboard: 'music',
  podcaster: 'podcast',
  'pen-and-paper': 'dice',
}

export function appIcon(id: string): IconName {
  return APP_ICONS[id] ?? 'puzzle'
}

/**
 * Whether a member holds an app permission: administrators always do,
 * timed out members never, everyone else through one of their roles.
 */
export function appAllowed(app: AppView | undefined, perm: string, roleIds: readonly string[], permissions: number, timedOut = false): boolean {
  if (!app) return false
  if (hasPermission(permissions, Permission.Administrator)) return true
  if (timedOut) return false
  const granted = app.grants[perm] ?? []
  return roleIds.some((id) => granted.includes(id))
}

/** The enabled app with this id, or null. */
export function useApp(id: string): AppView | null {
  return useRealtime((s) => s.apps[id] ?? null)
}

/** Whether the signed-in member holds an app permission. */
export function useAppAllowed(id: string, perm: string): boolean {
  return useRealtime((s) => {
    const self = s.selfId ? s.users[s.selfId] : undefined
    const timedOut = !!self?.timeout_until && Date.parse(self.timeout_until) > Date.now()
    return appAllowed(s.apps[id], perm, self?.role_ids ?? [], s.permissions, timedOut)
  })
}

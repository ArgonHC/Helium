// The app permissions of the signed-in member that open admin sections
// (such as the Podcaster recordings), as an AppAccess check.

import { useMemo } from 'react'
import { useRealtime } from '../../stores/realtime'
import { appAllowed } from '../apps/apps'
import { ADMIN_SECTIONS, type AppAccess } from './access'

const APP_SECTIONS = ADMIN_SECTIONS.flatMap((s) => (s.app ? [s.app] : []))

export function useAppAccess(): AppAccess {
  // A string keeps the selector result stable between renders.
  const granted = useRealtime((s) => {
    const self = s.selfId ? s.users[s.selfId] : undefined
    const timedOut = !!self?.timeout_until && Date.parse(self.timeout_until) > Date.now()
    return APP_SECTIONS.filter((a) => appAllowed(s.apps[a.id], a.perm, self?.role_ids ?? [], s.permissions, timedOut))
      .map((a) => `${a.id}:${a.perm}`)
      .join(' ')
  })
  return useMemo(() => {
    const set = new Set(granted.split(' '))
    return (appId: string, perm: string) => set.has(`${appId}:${perm}`)
  }, [granted])
}

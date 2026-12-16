// Role list for the admin pages (users, invites and roles share the cache).

import { useQuery } from '@tanstack/react-query'
import { listRoles } from '../../api/admin'

export const ADMIN_ROLES_KEY = ['admin', 'roles'] as const

export function useAdminRoles(enabled = true) {
  return useQuery({ queryKey: ADMIN_ROLES_KEY, queryFn: listRoles, enabled, staleTime: 30_000 })
}

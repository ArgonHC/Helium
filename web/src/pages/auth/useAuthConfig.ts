import { useQuery } from '@tanstack/react-query'
import { getAuthConfig } from '../../api/auth'
import type { AuthConfig } from '../../api/types'

/** Public server configuration for the sign-in pages (cached 5 minutes). */
export function useAuthConfig() {
  return useQuery<AuthConfig>({ queryKey: ['auth-config'], queryFn: getAuthConfig, staleTime: 5 * 60_000, retry: 1 })
}

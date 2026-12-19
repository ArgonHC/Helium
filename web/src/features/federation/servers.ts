// Connected Helium servers, shared by the dashboard card and the badges of
// users from other servers.

import { useQuery } from '@tanstack/react-query'
import { listConnectedServers, type ConnectedServer } from '../../api/federation'

export const CONNECTED_SERVERS_KEY = ['federation', 'servers'] as const

export function useConnectedServers(enabled = true) {
  return useQuery({ queryKey: CONNECTED_SERVERS_KEY, queryFn: listConnectedServers, enabled, staleTime: 30_000, refetchInterval: enabled ? 60_000 : false })
}

/** The connected server with a server id, if it is (still) connected. */
export function serverById(servers: ConnectedServer[] | undefined, serverId: string | null | undefined): ConnectedServer | undefined {
  if (!serverId || !servers) return undefined
  return servers.find((s) => s.server_id === serverId)
}

/** Host name of a server URL, for compact labels. */
export function hostOf(url: string): string {
  try {
    return new URL(url).host
  } catch {
    return url
  }
}

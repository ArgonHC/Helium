import { useQuery } from '@tanstack/react-query'
import { getAppDownloads, type AppDownloadList } from '../../api/client'

/** Installers known to the server (cached 10 minutes). */
export function useAppDownloads(enabled = true) {
  return useQuery<AppDownloadList>({ queryKey: ['app-downloads'], queryFn: getAppDownloads, staleTime: 10 * 60_000, enabled })
}

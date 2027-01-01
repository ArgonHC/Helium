// Installers of the desktop and mobile apps (/api/client/downloads).

import { request } from './http'
import type { ISODate } from './types'

export type DownloadPlatform = 'windows' | 'macos' | 'linux' | 'android'

export interface AppDownload {
  platform: DownloadPlatform
  version: string
  file_name: string
  size_bytes: number
  /** Release asset on GitHub. */
  url: string
  /** Android build without a release signature. */
  test_build: boolean
  published_at: ISODate
}

export interface AppDownloadList {
  releases_url: string
  /** Newest installer per platform; empty while the server knows none. */
  downloads: AppDownload[]
}

export function getAppDownloads(): Promise<AppDownloadList> {
  return request<AppDownloadList>('/api/client/downloads', { auth: false })
}

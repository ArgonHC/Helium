// Helpers for text channels shared between Helium servers.

import type { TFunction } from 'i18next'
import type { ChannelFederation, ChannelView } from '../../api/types'

/** Describes how a channel is shared ("Shared by …" / "Shared with …"). */
export function sharedLabel(t: TFunction, f: ChannelFederation): string {
  if (f.host) return f.available ? t('federation.shared.from', { name: f.host.name }) : t('federation.shared.withdrawn', { name: f.host.name })
  return t('federation.shared.with', { names: f.servers.map((s) => s.name).join(', ') })
}

/** Whether members of this server can write in a channel (false for copies the owner stopped sharing). */
export function sharedWritable(channel: Pick<ChannelView, 'federation'> | undefined): boolean {
  const f = channel?.federation
  return !f?.host || f.available
}

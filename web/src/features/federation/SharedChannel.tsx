// Marks text channels shared between Helium servers: copies of another
// server's channel and this server's channels that other servers receive.

import { useTranslation } from 'react-i18next'
import type { ChannelView } from '../../api/types'
import { Icon } from '../../components/icons'
import { sharedLabel } from './shared'

/** A small globe after the channel name in the sidebar. */
export function SharedChannelIcon({ channel }: { channel: ChannelView }) {
  const { t } = useTranslation()
  const f = channel.federation
  if (!f || (!f.host && f.servers.length === 0)) return null
  const label = sharedLabel(t, f)
  return (
    <span title={label} className={`shrink-0 ${f.host && !f.available ? 'text-faint opacity-60' : 'text-faint'}`}>
      <Icon name="globe" size={12} />
      <span className="sr-only">{label}</span>
    </span>
  )
}

/** A tag in the conversation header. */
export function SharedChannelTag({ channel }: { channel: ChannelView | undefined }) {
  const { t } = useTranslation()
  const f = channel?.federation
  if (!f || (!f.host && f.servers.length === 0)) return null
  const label = sharedLabel(t, f)
  const tone = f.host && !f.available ? 'bg-warning/15 text-warning' : 'bg-accent/15 text-accent'
  return (
    <span title={label} className={`inline-flex max-w-72 shrink-0 items-center gap-1 rounded px-1.5 py-0.5 text-xs font-medium ${tone}`}>
      <Icon name="globe" size={12} className="shrink-0" />
      <span className="truncate">{label}</span>
    </span>
  )
}

// Marks users of another Helium server with the name of their home server.

import { useTranslation } from 'react-i18next'
import { Icon } from '../../components/icons'
import { serverById, useConnectedServers } from './servers'

export function HomeServerTag({ serverId, compact = false }: { serverId: string | null | undefined; compact?: boolean }) {
  const { t } = useTranslation()
  const servers = useConnectedServers(!!serverId)
  if (!serverId) return null
  const server = serverById(servers.data, serverId)
  const name = server?.name ?? t('federation.otherServer')
  const label = t('federation.fromServer', { name })
  return (
    <span
      title={label}
      aria-label={label}
      className={`inline-flex min-w-0 items-center gap-1 rounded bg-surface-3 px-1 text-[10px] leading-4 font-semibold text-muted ${compact ? 'max-w-24' : 'max-w-48'}`}
    >
      <Icon name="globe" size={10} className="shrink-0" />
      <span className="truncate">{name}</span>
    </span>
  )
}

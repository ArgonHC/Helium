// Avatar with a presence indicator.

import { useTranslation } from 'react-i18next'
import type { Presence } from '../../api/types'
import { Avatar } from '../../components/ui'

const DOT: Record<Presence, string> = {
  online: 'bg-success',
  idle: 'bg-warning',
  dnd: 'bg-danger',
  offline: 'bg-faint',
}

export function PresenceDot({ presence, className = '' }: { presence: Presence; className?: string }) {
  const { t } = useTranslation()
  return (
    <span
      role="img"
      aria-label={t(`presence.state.${presence}`)}
      title={t(`presence.state.${presence}`)}
      className={`inline-block h-2.5 w-2.5 rounded-full ring-2 ring-surface ${DOT[presence]} ${className}`}
    />
  )
}

export function UserAvatar({
  name,
  url,
  size = 32,
  presence,
  speaking = false,
}: {
  name: string
  url?: string | null
  size?: number
  presence?: Presence
  speaking?: boolean
}) {
  return (
    <span className="relative inline-flex shrink-0">
      <Avatar name={name} url={url} size={size} speaking={speaking} />
      {presence && <PresenceDot presence={presence} className="absolute -right-0.5 -bottom-0.5" />}
    </span>
  )
}

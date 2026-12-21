// Secret rolls: only the roller and the game masters see them. The table
// panel lists the latest ones of the channel; new ones also show above the
// composer until dismissed.

import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { PnpSecretRoll } from '../../../api/apps'
import { Icon } from '../../../components/icons'
import { IconButton, Spinner } from '../../../components/ui'
import { apiErrorText } from '../../../i18n'
import { formatTime } from '../../../lib/format'
import { displayName, useRealtime } from '../../../stores/realtime'
import { useAppAllowed } from '../apps'
import { RollCard } from './RollCard'
import { PNP_APP, PNP_GM } from './rules'
import { dismissSecretRoll, loadSecretRolls, usePnp, usePnpSettings } from './store'

const EMPTY: PnpSecretRoll[] = []

export function SecretRollsTab({ channelId }: { channelId: string }) {
  const { t } = useTranslation()
  const gm = useAppAllowed(PNP_APP, PNP_GM)
  const settings = usePnpSettings()
  const rolls = usePnp((s) => s.secretRolls[channelId])
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    loadSecretRolls(channelId).catch((err: unknown) => setError(apiErrorText(err)))
  }, [channelId])

  return (
    <div className="flex flex-col gap-3 p-3">
      <p className="text-xs text-muted">{t(gm ? 'apps.pnp.secret.introGm' : settings?.secret_rolls ? 'apps.pnp.secret.intro' : 'apps.pnp.secret.off')}</p>
      {error ? (
        <p className="text-sm text-danger">{error}</p>
      ) : !rolls ? (
        <div className="flex justify-center p-4">
          <Spinner label={t('app.loading')} />
        </div>
      ) : rolls.length === 0 ? (
        <p className="rounded-lg border border-dashed border-border p-4 text-center text-sm text-muted">{t('apps.pnp.secret.empty')}</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {rolls.map((r) => (
            <SecretRollItem key={r.id} roll={r} />
          ))}
        </ul>
      )}
    </div>
  )
}

function SecretRollItem({ roll, onDismiss }: { roll: PnpSecretRoll; onDismiss?: () => void }) {
  const { t, i18n } = useTranslation()
  const user = useRealtime((s) => s.users[roll.user_id])
  return (
    <li className="flex flex-col">
      <div className="flex items-center gap-2 text-xs text-muted">
        <span className="font-medium text-text">{displayName(user)}</span>
        <time dateTime={roll.created_at}>{formatTime(roll.created_at, i18n.language)}</time>
        {onDismiss && <IconButton icon="close" size="sm" className="ml-auto" label={t('apps.pnp.secret.dismiss')} onClick={onDismiss} />}
      </div>
      <RollCard roll={roll.roll} compact />
    </li>
  )
}

/** New secret rolls of the channel above the composer. */
export function SecretRollTray({ channelId }: { channelId: string }) {
  const { t } = useTranslation()
  const rolls = usePnp((s) => s.recentSecret[channelId] ?? EMPTY)
  if (rolls.length === 0) return null
  return (
    <section
      aria-label={t('apps.pnp.secret.title')}
      className="mx-4 mb-2 flex max-h-64 flex-col gap-2 overflow-y-auto rounded-lg border border-warning/40 bg-warning/5 p-2"
    >
      <p className="flex items-center gap-1.5 text-xs font-semibold text-warning">
        <Icon name="eye" size={14} />
        {t('apps.pnp.secret.trayTitle')}
      </p>
      <ul className="flex flex-col gap-2">
        {rolls.map((r) => (
          <SecretRollItem key={r.id} roll={r} onDismiss={() => dismissSecretRoll(channelId, r.id)} />
        ))}
      </ul>
    </section>
  )
}

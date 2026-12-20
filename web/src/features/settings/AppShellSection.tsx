// Shown inside the mobile and desktop apps: which server the app is
// connected to, the app version, and the way back to the server picker.

import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Section } from '../../components/form'
import { Button } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { changeServer, inAppShell, shellInfo, type ShellInfo } from '../../native'
import { toast } from '../../stores/toasts'

export function AppShellSection() {
  const { t } = useTranslation()
  const [info, setInfo] = useState<ShellInfo | null>(null)

  useEffect(() => {
    if (!inAppShell) return
    let cancelled = false
    shellInfo().then(
      (i) => {
        if (!cancelled) setInfo(i)
      },
      () => undefined,
    )
    return () => {
      cancelled = true
    }
  }, [])

  if (!inAppShell) return null
  const server = info?.server ? new URL(info.server).host : window.location.host
  return (
    <Section title={t('settings.app.title')} description={t('settings.app.hint', { server })}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <span className="text-sm text-muted">{info ? t('settings.app.version', { version: info.version }) : null}</span>
        <Button variant="secondary" onClick={() => changeServer().catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))}>
          {t('app.changeServer')}
        </Button>
      </div>
    </Section>
  )
}

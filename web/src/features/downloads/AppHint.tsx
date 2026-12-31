// Dashboard hint: the installer for the visitor's system. Only in the
// browser, only when there is an installer, and until it is closed.

import { useTranslation } from 'react-i18next'
import { Icon } from '../../components/icons'
import { ButtonLink, IconButton } from '../../components/ui'
import { inAppShell } from '../../native'
import { useUi } from '../../stores/ui'
import { detectSystem } from './system'
import { useAppDownloads } from './useAppDownloads'

export function AppHint() {
  const { t } = useTranslation()
  const closed = useUi((s) => s.appHintClosed)
  const system = detectSystem(navigator)
  const visible = !inAppShell && !closed
  const query = useAppDownloads(visible)
  const download = query.data?.downloads.find((d) => d.platform === system)
  if (!visible || !system || !download) return null
  const title = t('downloads.hint.title', { system: t(`downloads.system.${system}`) })
  return (
    <section aria-label={title} className="flex flex-wrap items-center gap-3 rounded-xl border border-accent/40 bg-accent/5 p-4">
      <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-accent/15 text-accent">
        <Icon name={system === 'android' ? 'smartphone' : 'monitor'} size={20} />
      </span>
      <div className="min-w-48 flex-1">
        <h2 className="text-sm font-semibold">{title}</h2>
        <p className="text-xs text-muted">{t(system === 'android' ? 'downloads.hint.mobile' : 'downloads.hint.desktop')}</p>
      </div>
      <button type="button" className="text-xs text-accent hover:underline" onClick={() => useUi.getState().openSettings('downloads')}>
        {t('downloads.hint.more')}
      </button>
      <ButtonLink href={download.url} aria-label={t('downloads.downloadFor', { system: t(`downloads.system.${system}`) })}>
        <Icon name="download" size={16} />
        {t('downloads.download')}
      </ButtonLink>
      <IconButton icon="close" size="sm" label={t('downloads.hint.close')} onClick={() => useUi.getState().closeAppHint()} />
    </section>
  )
}

// List of the desktop and mobile apps with their installers, the visitor's
// own system first. Shown in the settings and on the public /download page.

import { useTranslation } from 'react-i18next'
import type { AppDownload } from '../../api/client'
import { Icon } from '../../components/icons'
import { Alert, ButtonLink, Spinner, Tag } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { formatBytes } from '../../lib/format'
import { detectSystem, orderSystems, type System } from './system'
import { useAppDownloads } from './useAppDownloads'

export function AppDownloads() {
  const { t } = useTranslation()
  const query = useAppDownloads()
  if (query.isLoading) {
    return (
      <div className="flex justify-center py-8">
        <Spinner label={t('app.loading')} />
      </div>
    )
  }
  if (!query.data) return <Alert>{apiErrorText(query.error)}</Alert>
  const { downloads, releases_url: releasesUrl } = query.data
  const own = detectSystem(navigator)
  return (
    <div className="flex flex-col gap-4">
      {downloads.length === 0 && <Alert tone="info">{t('downloads.unknown')}</Alert>}
      <ul className="flex flex-col gap-3">
        {orderSystems(own).map((system) => (
          <SystemRow
            key={system}
            system={system}
            own={system === own}
            download={downloads.find((d) => d.platform === system)}
            releasesUrl={releasesUrl}
          />
        ))}
      </ul>
      <a href={releasesUrl} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 self-start text-sm text-accent hover:underline">
        {t('downloads.releases')}
        <Icon name="external" size={14} />
      </a>
    </div>
  )
}

function SystemRow({ system, own, download, releasesUrl }: { system: System; own: boolean; download?: AppDownload; releasesUrl: string }) {
  const { t, i18n } = useTranslation()
  const name = t(`downloads.system.${system}`)
  const phone = system === 'android' || system === 'ios'
  // iOS has no installer; it uses the installed web app.
  const hasInstaller = system !== 'ios'
  return (
    <li className={`rounded-lg border p-3 ${own ? 'border-accent/50 bg-accent/5' : 'border-border'}`}>
      <div className="flex flex-wrap items-center gap-3">
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-accent/15 text-accent">
          <Icon name={phone ? 'smartphone' : 'monitor'} size={20} />
        </span>
        <div className="min-w-40 flex-1">
          <h3 className="flex flex-wrap items-center gap-2 text-sm font-semibold">
            {name}
            {own && <Tag tone="accent">{t('downloads.yourDevice')}</Tag>}
            {download?.test_build && <Tag tone="warning">{t('downloads.testBuild')}</Tag>}
          </h3>
          <p className="text-xs text-muted">{t(`downloads.requires.${system}`)}</p>
          {download && (
            <p className="text-xs text-muted" title={download.file_name}>
              {t('downloads.details', { version: download.version, size: formatBytes(download.size_bytes, i18n.language) })}
            </p>
          )}
        </div>
        {hasInstaller && (
          <ButtonLink
            href={download?.url ?? releasesUrl}
            variant={own ? 'primary' : 'secondary'}
            aria-label={download ? t('downloads.downloadFor', { system: name }) : `${name}: ${t('downloads.openReleases')}`}
          >
            <Icon name={download ? 'download' : 'external'} size={16} />
            {download ? t('downloads.download') : t('downloads.openReleases')}
          </ButtonLink>
        )}
      </div>
      <details open={own} className="mt-2 text-xs text-muted">
        <summary className="cursor-pointer select-none hover:text-text">{t('downloads.howTo')}</summary>
        <p className="mt-1.5">
          {t(`downloads.install.${system}`)}
          {download?.test_build && ` ${t('downloads.install.androidTest')}`}
        </p>
        {system === 'linux' && (
          <code className="mt-1.5 block overflow-x-auto rounded bg-surface-3 px-2 py-1.5 font-mono whitespace-nowrap text-text select-all">
            flatpak install --user ./{download?.file_name ?? 'Helium-*-linux-x86_64.flatpak'}
          </code>
        )}
      </details>
    </li>
  )
}

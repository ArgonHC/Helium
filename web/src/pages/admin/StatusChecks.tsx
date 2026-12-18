// Status list on the admin overview: the services Helium depends on and
// what an administrator should act on (disk space, backups, updates).

import { useQuery } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { getServerStatus, type CheckStatus, type StatusCheck } from '../../api/admin'
import { Section } from '../../components/form'
import { Alert, Spinner, Tag } from '../../components/ui'
import { canOpenSection, type AdminSection } from '../../features/admin/access'
import { apiErrorText } from '../../i18n'
import { formatBytes, formatRelative } from '../../lib/format'
import { useRealtime } from '../../stores/realtime'

const POLL_MS = 60_000

const TONES: Record<CheckStatus, 'success' | 'warning' | 'danger' | 'muted'> = { ok: 'success', warning: 'warning', error: 'danger', off: 'muted' }

/** The admin page where a check can be acted on. */
const SECTIONS: Partial<Record<StatusCheck['name'], AdminSection>> = { backups: 'backups', updates: 'updates' }

const DOTS: Record<CheckStatus, string> = { ok: 'bg-success', warning: 'bg-warning', error: 'bg-danger', off: 'bg-muted/50' }

/** One line on the state of a check; relative times count from the check. */
function describe(c: StatusCheck, t: TFunction, locale: string, now: number): string {
  switch (c.name) {
    case 'database':
    case 'redis':
      return c.status === 'ok'
        ? t('admin.status.reachable', { ms: new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(c.latency_ms ?? 0) })
        : t('admin.status.unreachable')
    case 'disk':
      return t('admin.status.diskFree', { free: formatBytes(c.free_bytes ?? 0, locale), total: formatBytes(c.total_bytes ?? 0, locale) })
    case 'backups': {
      if (c.status === 'error') return t('admin.status.backupFailed', { error: c.error })
      if (c.error) return t('admin.status.uploadFailed', { error: c.error })
      const last = c.at ? t('admin.status.lastBackup', { when: formatRelative(c.at, now, locale) }) : t('admin.status.noBackup')
      return `${last} · ${c.scheduled ? t('admin.status.scheduleOn') : t('admin.status.scheduleOff')}`
    }
    case 'updates':
      if (c.status === 'off') return t('admin.status.updatesOff')
      if (c.error) return t('admin.status.updateCheckFailed', { error: c.error })
      return c.status === 'warning' && c.version ? t('admin.status.updateAvailable', { version: c.version }) : t('admin.status.upToDate')
    case 'metrics':
      return c.status === 'ok' ? t('admin.status.metricsOn') : t('admin.status.metricsOff')
  }
}

export function StatusChecks() {
  const { t, i18n } = useTranslation()
  const perms = useRealtime((s) => s.permissions)
  const status = useQuery({ queryKey: ['admin', 'status'], queryFn: getServerStatus, refetchInterval: POLL_MS })
  const tone = status.data ? TONES[status.data.status] : 'muted'
  return (
    <Section
      title={t('admin.status.title')}
      description={t('admin.status.description')}
      actions={status.data && <Tag tone={tone}>{t(`admin.status.overall.${status.data.status}`)}</Tag>}
    >
      {status.isLoading ? (
        <div className="flex justify-center py-4">
          <Spinner label={t('app.loading')} />
        </div>
      ) : status.isError || !status.data ? (
        <Alert>{apiErrorText(status.error)}</Alert>
      ) : (
        <ul className="flex flex-col divide-y divide-border">
          {status.data.checks.map((c) => {
            const section = SECTIONS[c.name]
            return (
              <li key={c.name} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 first:pt-0 last:pb-0">
                <span aria-hidden="true" className={`h-2.5 w-2.5 shrink-0 rounded-full ${DOTS[c.status]}`} />
                <span className="w-32 shrink-0 text-sm font-medium">{t(`admin.status.checks.${c.name}`)}</span>
                <span className="min-w-0 flex-1 text-sm break-words text-muted">{describe(c, t, i18n.language, Date.parse(status.data.checked_at))}</span>
                <Tag tone={TONES[c.status]}>{t(`admin.status.states.${c.status}`)}</Tag>
                {section && c.status !== 'ok' && canOpenSection(perms, section) && (
                  <Link to={`/admin/${section}`} className="text-sm text-accent hover:underline">
                    {t('admin.status.open')}
                  </Link>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </Section>
  )
}

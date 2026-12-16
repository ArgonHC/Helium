// Update status from the GitHub release checker, release notes and the
// command that installs the update on the host (scripts/update.sh).

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { checkUpdates, getUpdates } from '../../api/admin'
import { Section } from '../../components/form'
import { Icon } from '../../components/icons'
import { Markdown } from '../../components/Markdown'
import { Alert, Button, Spinner, Tag } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { formatDateTime } from '../../lib/format'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'

function CopyCommand({ command }: { command: string }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(command)
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    } catch {
      toast('admin.updates.copyFailed', 'error')
    }
  }
  return (
    <div className="flex items-stretch overflow-hidden rounded-md border border-border bg-surface-2">
      <code className="min-w-0 flex-1 overflow-x-auto px-3 py-2 font-mono text-sm whitespace-pre select-all">{command}</code>
      <button type="button" onClick={() => void copy()} className="flex items-center gap-1.5 border-l border-border px-3 text-sm text-muted hover:bg-surface-3 hover:text-text">
        <Icon name={copied ? 'check' : 'copy'} size={16} />
        {copied ? t('ui.copied') : t('ui.copy')}
      </button>
    </div>
  )
}

export function UpdatesPage() {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const status = useQuery({ queryKey: ['admin', 'updates'], queryFn: getUpdates })
  const check = useMutation({
    mutationFn: checkUpdates,
    onSuccess: (data) => {
      qc.setQueryData(['admin', 'updates'], data)
      toast(data.update_available ? 'admin.updates.found' : 'admin.updates.upToDate', data.update_available ? 'info' : 'success', {
        version: data.latest_version ?? '',
      })
    },
    onError: (err) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }),
  })
  const s = status.data
  return (
    <SectionGuard section="updates">
      <AdminPage
        title={t('admin.sections.updates')}
        description={t('admin.updates.description')}
        actions={
          <Button variant="secondary" busy={check.isPending} onClick={() => check.mutate()}>
            <Icon name="refresh" size={16} />
            {t('admin.updates.checkNow')}
          </Button>
        }
      >
        {status.isLoading && (
          <div className="flex justify-center py-8">
            <Spinner label={t('app.loading')} />
          </div>
        )}
        {status.isError && <Alert>{apiErrorText(status.error)}</Alert>}
        {s && (
          <>
            <Section
              title={s.update_available ? t('admin.updates.available', { version: s.latest_version ?? '' }) : t('admin.updates.current')}
              actions={s.update_available ? <Tag tone="warning">{t('admin.updates.newVersion')}</Tag> : <Tag tone="success">{t('admin.updates.upToDateTag')}</Tag>}
            >
              <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-sm sm:grid-cols-[max-content_1fr]">
                <dt className="text-muted">{t('admin.updates.installed')}</dt>
                <dd>{s.current_version}</dd>
                <dt className="text-muted">{t('admin.updates.latest')}</dt>
                <dd>{s.latest_version ?? '–'}</dd>
                <dt className="text-muted">{t('admin.updates.checkedAt')}</dt>
                <dd>{s.checked_at ? formatDateTime(s.checked_at, i18n.language) : t('admin.updates.never')}</dd>
                <dt className="text-muted">{t('admin.updates.repository')}</dt>
                <dd>
                  <a href={`https://github.com/${s.repository}`} target="_blank" rel="noopener noreferrer" className="text-accent hover:underline">
                    {s.repository}
                  </a>
                </dd>
              </dl>
              {!s.check_enabled && <Alert tone="info">{t('admin.updates.checkDisabled')}</Alert>}
              {s.error && <Alert tone="warning">{t('admin.updates.checkError', { error: s.error })}</Alert>}
            </Section>
            <Section title={t('admin.updates.howTo')} description={t('admin.updates.howToHint')}>
              <CopyCommand command={s.update_command} />
              <p className="text-xs text-muted">{t('admin.updates.backupNote')}</p>
            </Section>
            {s.release && (
              <Section
                title={s.release.name || s.release.tag}
                description={t('admin.updates.published', { date: formatDateTime(s.release.published_at, i18n.language) })}
                actions={
                  <a href={s.release.html_url} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 text-sm text-accent hover:underline">
                    {t('admin.updates.onGitHub')}
                    <Icon name="external" size={14} />
                  </a>
                }
              >
                {s.release.notes.trim() ? <Markdown source={s.release.notes} variant="document" /> : <p className="text-sm text-muted">{t('admin.updates.noNotes')}</p>}
              </Section>
            )}
          </>
        )}
      </AdminPage>
    </SectionGuard>
  )
}

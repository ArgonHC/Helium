// Backups: start a backup, follow its progress, download the database dump
// through a short-lived signed link, delete old backups and schedule
// automatic backups with off-site copies. Restoring is done on the host with
// scripts/restore.sh.

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { backupDownloadUrl, createBackup, deleteBackup, listBackups, type BackupInfo } from '../../api/admin'
import { ConfirmDialog } from '../../components/Dialog'
import { Icon } from '../../components/icons'
import { DataTable, type Column } from '../../components/Table'
import { Alert, Button, IconButton, Spinner, Tag } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { formatBytes, formatDateTime } from '../../lib/format'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'
import { BackupScheduleSection } from './BackupSchedule'

const BACKUPS_KEY = ['admin', 'backups'] as const

export function BackupsPage() {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const [removing, setRemoving] = useState<BackupInfo | null>(null)
  const [downloading, setDownloading] = useState<string | null>(null)
  const list = useQuery({
    queryKey: BACKUPS_KEY,
    queryFn: listBackups,
    // Follow a running backup until it finishes.
    refetchInterval: (q) => (q.state.data?.job?.running ? 2000 : false),
  })
  const create = useMutation({
    mutationFn: createBackup,
    onSuccess: () => {
      toast('admin.backups.started', 'info')
      void qc.invalidateQueries({ queryKey: BACKUPS_KEY })
    },
    onError: (err) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }),
  })

  const download = async (b: BackupInfo) => {
    setDownloading(b.name)
    try {
      const { url } = await backupDownloadUrl(b.name)
      // The signed link is same-origin and served as an attachment.
      window.location.assign(url)
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setDownloading(null)
    }
  }

  const data = list.data
  const job = data?.job ?? null
  const running = job?.running ?? false
  const columns: Column<BackupInfo>[] = [
    {
      key: 'name',
      header: t('admin.backups.name'),
      render: (b) => (
        <span className="flex flex-col">
          <span className="font-mono text-xs">{b.name}</span>
          <span className="text-xs text-muted">{formatDateTime(b.created_at, i18n.language)}</span>
        </span>
      ),
    },
    {
      key: 'kind',
      header: t('admin.backups.kind'),
      render: (b) => (
        <span className="inline-flex flex-wrap gap-1">
          <Tag tone={b.kind === 'pre-update' ? 'accent' : 'muted'}>{t(`admin.backups.kinds.${b.kind}`)}</Tag>
          {!b.complete && <Tag tone="danger">{t('admin.backups.incomplete')}</Tag>}
        </span>
      ),
    },
    { key: 'version', header: t('admin.backups.version'), render: (b) => b.version || '–' },
    {
      key: 'contents',
      header: t('admin.backups.contents'),
      render: (b) => (
        <span className="inline-flex flex-wrap gap-1">
          <Tag>{t('admin.backups.database')}</Tag>
          {b.includes_uploads && <Tag>{t('admin.backups.uploads')}</Tag>}
          {b.includes_config && <Tag>{t('admin.backups.config')}</Tag>}
        </span>
      ),
    },
    {
      key: 'size',
      header: t('admin.backups.size'),
      className: 'whitespace-nowrap tabular-nums',
      render: (b) => (
        <span className="flex flex-col">
          <span>{formatBytes(b.total_bytes, i18n.language)}</span>
          <span className="text-xs text-muted">{t('admin.backups.dbSize', { size: formatBytes(b.database_bytes, i18n.language) })}</span>
        </span>
      ),
    },
    {
      key: 'actions',
      header: t('admin.users.actions'),
      srOnlyHeader: true,
      className: 'text-right whitespace-nowrap',
      render: (b) => (
        <span className="inline-flex gap-1">
          <IconButton
            icon="download"
            size="sm"
            label={t('admin.backups.download', { name: b.name })}
            disabled={!b.complete || b.database_bytes === 0 || downloading !== null}
            onClick={() => void download(b)}
          />
          <IconButton icon="trash" size="sm" tone="danger" label={t('admin.backups.delete', { name: b.name })} disabled={running && job?.name === b.name} onClick={() => setRemoving(b)} />
        </span>
      ),
    },
  ]

  return (
    <SectionGuard section="backups">
      <AdminPage
        title={t('admin.sections.backups')}
        description={t('admin.backups.description')}
        actions={
          <Button busy={create.isPending || running} disabled={!data?.available} onClick={() => create.mutate()}>
            <Icon name="archive" size={16} />
            {running ? t('admin.backups.running') : t('admin.backups.create')}
          </Button>
        }
      >
        {list.isError && <Alert>{apiErrorText(list.error)}</Alert>}
        {data && !data.available && <Alert tone="warning">{t('admin.backups.unavailable')}</Alert>}
        {job?.running && (
          <Alert tone="info">
            <span className="inline-flex items-center gap-2">
              <Spinner small />
              {t('admin.backups.progress', { name: job.name, time: formatDateTime(job.started_at, i18n.language) })}
            </span>
          </Alert>
        )}
        {job && !job.running && job.error && <Alert>{t('admin.backups.failed', { name: job.name, error: job.error })}</Alert>}
        {job && !job.running && !job.error && job.finished_at && (
          <Alert tone="success">{t('admin.backups.finished', { name: job.name, time: formatDateTime(job.finished_at, i18n.language) })}</Alert>
        )}
        {data?.disk && (
          <p className="text-sm text-muted">
            {t('admin.backups.disk', { free: formatBytes(data.disk.free_bytes, i18n.language), total: formatBytes(data.disk.total_bytes, i18n.language) })}
          </p>
        )}
        <DataTable label={t('admin.sections.backups')} rows={data?.backups ?? []} columns={columns} rowKey={(b) => b.name} loading={list.isLoading} empty={t('admin.backups.none')} />
        <p className="text-xs text-muted">{t('admin.backups.restoreHint')}</p>
        <BackupScheduleSection onRun={() => void qc.invalidateQueries({ queryKey: BACKUPS_KEY })} />
        {removing && (
          <ConfirmDialog
            title={t('admin.backups.deleteTitle', { name: removing.name })}
            message={t('admin.backups.deleteText')}
            confirmLabel={t('ui.delete')}
            onClose={() => setRemoving(null)}
            onConfirm={async () => {
              await deleteBackup(removing.name)
              toast('admin.backups.deleted', 'success')
              await qc.invalidateQueries({ queryKey: BACKUPS_KEY })
            }}
          />
        )}
      </AdminPage>
    </SectionGuard>
  )
}

// Bans: list active (or all) account and IP bans, lift them and ban IP
// ranges directly. Account bans are issued from the user menu.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { isApiError } from '../../api/errors'
import { banIpRange, listBans, revokeBan, type Ban } from '../../api/moderation'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { SelectField, Switch } from '../../components/form'
import { Icon } from '../../components/icons'
import { DataTable, type Column } from '../../components/Table'
import { Alert, Button, IconButton, Tag, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { formatDateTime } from '../../lib/format'
import { displayName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'

const DURATIONS = ['1', '24', '168', '720', 'permanent'] as const

function IpBanDialog({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const [range, setRange] = useState('')
  const [reason, setReason] = useState('')
  const [duration, setDuration] = useState<(typeof DURATIONS)[number]>('168')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await banIpRange({
        ip_range: range.trim(),
        reason: reason.trim() || undefined,
        duration_hours: duration === 'permanent' ? undefined : Number(duration),
      })
      toast('admin.bans.ipBanned', 'success', { range: range.trim() })
      onDone()
      onClose()
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
      setBusy(false)
    }
  }
  return (
    <Dialog
      title={t('admin.bans.banIp')}
      description={t('admin.bans.banIpText')}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="ip-ban" variant="danger" busy={busy} disabled={!range.trim()}>
            {t('admin.bans.banIp')}
          </Button>
        </>
      }
    >
      <form id="ip-ban" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        <TextField
          label={t('admin.bans.range')}
          value={range}
          placeholder="203.0.113.0/24"
          hint={t('admin.bans.rangeHint')}
          error={error?.field === 'ip_range' ? error.text : null}
          onChange={(e) => setRange(e.target.value)}
          data-autofocus
        />
        <TextField label={t('moderation.reason')} value={reason} maxLength={512} onChange={(e) => setReason(e.target.value)} />
        <SelectField
          label={t('moderation.duration')}
          value={duration}
          onChange={(e) => setDuration(e.target.value as (typeof DURATIONS)[number])}
          options={DURATIONS.map((d) => ({ value: d, label: t(`moderation.durations.${d}`) }))}
        />
        {error && error.field !== 'ip_range' && <Alert>{error.text}</Alert>}
      </form>
    </Dialog>
  )
}

export function BansPage() {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const users = useRealtime((s) => s.users)
  const [all, setAll] = useState(false)
  const [ipBan, setIpBan] = useState(false)
  const [lifting, setLifting] = useState<Ban | null>(null)
  const bans = useQuery({ queryKey: ['admin', 'bans', all], queryFn: () => listBans(all) })
  const refresh = () => void qc.invalidateQueries({ queryKey: ['admin', 'bans'] })
  const userName = (id: string | null) => (id ? (users[id] ? displayName(users[id]) : t('admin.bans.deletedUser')) : '–')
  const subject = (b: Ban) => (b.user_id ? userName(b.user_id) : (b.ip_range ?? '–'))

  const columns: Column<Ban>[] = [
    {
      key: 'subject',
      header: t('admin.bans.subject'),
      render: (b) => (
        <span className="flex flex-col">
          <span className="font-medium">{b.user_id ? userName(b.user_id) : t('admin.bans.ipOnly')}</span>
          {b.ip_range && <span className="font-mono text-xs text-muted">{b.ip_range}</span>}
        </span>
      ),
    },
    { key: 'reason', header: t('moderation.reason'), render: (b) => b.reason || <span className="text-muted">–</span> },
    {
      key: 'by',
      header: t('admin.bans.by'),
      render: (b) => (
        <span className="flex flex-col">
          <span>{userName(b.created_by)}</span>
          <span className="text-xs text-muted">{formatDateTime(b.created_at, i18n.language)}</span>
        </span>
      ),
    },
    {
      key: 'expires',
      header: t('admin.bans.expires'),
      className: 'whitespace-nowrap',
      render: (b) => (b.expires_at ? formatDateTime(b.expires_at, i18n.language) : t('moderation.durations.permanent')),
    },
    {
      key: 'state',
      header: t('admin.bans.state'),
      render: (b) => (b.revoked_at ? <Tag>{t('admin.bans.lifted')}</Tag> : <Tag tone="danger">{t('admin.bans.active')}</Tag>),
    },
    {
      key: 'actions',
      header: t('admin.users.actions'),
      srOnlyHeader: true,
      className: 'text-right',
      render: (b) => (b.revoked_at ? null : <IconButton icon="close" size="sm" label={t('admin.bans.lift', { name: subject(b) })} onClick={() => setLifting(b)} />),
    },
  ]

  return (
    <SectionGuard section="bans">
      <AdminPage
        title={t('admin.sections.bans')}
        description={t('admin.bans.description')}
        actions={
          <Button variant="danger" onClick={() => setIpBan(true)}>
            <Icon name="ban" size={16} />
            {t('admin.bans.banIp')}
          </Button>
        }
      >
        <Switch label={t('admin.bans.showAll')} checked={all} onChange={setAll} className="max-w-md" />
        {bans.isError && <Alert>{apiErrorText(bans.error)}</Alert>}
        <DataTable label={t('admin.sections.bans')} rows={bans.data ?? []} columns={columns} rowKey={(b) => b.id} loading={bans.isLoading} empty={t('admin.bans.none')} />
        {ipBan && <IpBanDialog onClose={() => setIpBan(false)} onDone={refresh} />}
        {lifting && (
          <ConfirmDialog
            title={t('admin.bans.liftTitle', { name: subject(lifting) })}
            message={t('admin.bans.liftText')}
            confirmLabel={t('admin.bans.liftShort')}
            tone="primary"
            onClose={() => setLifting(null)}
            onConfirm={async () => {
              await revokeBan(lifting.id)
              toast('admin.bans.liftedToast', 'success')
              refresh()
            }}
          />
        )}
      </AdminPage>
    </SectionGuard>
  )
}

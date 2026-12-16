// Invite links: create (the code is shown once), list and revoke.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { createInvite, listInvites, revokeInvite, type Invite, type InviteInput } from '../../api/admin'
import { isApiError } from '../../api/errors'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { SelectField, Switch } from '../../components/form'
import { Icon } from '../../components/icons'
import { DataTable, type Column } from '../../components/Table'
import { Alert, Button, IconButton, Tag, TextField } from '../../components/ui'
import { useAdminRoles } from '../../features/admin/useAdminRoles'
import { apiErrorText } from '../../i18n'
import { formatDateTime } from '../../lib/format'
import { displayName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'

const EXPIRY_OPTIONS = [1, 24, 168, 720, 8760] as const

function inviteUrl(invite: Invite): string {
  if (invite.url) return invite.url
  return `${window.location.origin}/invite/${encodeURIComponent(invite.code ?? '')}`
}

function CreatedInviteDialog({ invite, onClose }: { invite: Invite; onClose: () => void }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const url = inviteUrl(invite)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url)
      setCopied(true)
    } catch {
      toast('admin.updates.copyFailed', 'error')
    }
  }
  return (
    <Dialog
      title={t('admin.invites.createdTitle')}
      description={t('admin.invites.createdText')}
      onClose={onClose}
      footer={<Button onClick={onClose}>{t('ui.close')}</Button>}
    >
      <div className="flex items-stretch overflow-hidden rounded-md border border-border bg-surface-2">
        <input readOnly value={url} aria-label={t('admin.invites.link')} className="min-w-0 flex-1 bg-transparent px-3 py-2 font-mono text-sm" onFocus={(e) => e.target.select()} data-autofocus />
        <button type="button" onClick={() => void copy()} className="flex items-center gap-1.5 border-l border-border px-3 text-sm text-muted hover:bg-surface-3 hover:text-text">
          <Icon name={copied ? 'check' : 'copy'} size={16} />
          {copied ? t('ui.copied') : t('ui.copy')}
        </button>
      </div>
    </Dialog>
  )
}

function CreateInviteDialog({ onClose, onCreated }: { onClose: () => void; onCreated: (invite: Invite) => void }) {
  const { t } = useTranslation()
  const roles = useAdminRoles()
  const [label, setLabel] = useState('')
  const [roleId, setRoleId] = useState('')
  const [guest, setGuest] = useState(false)
  const [guestTtl, setGuestTtl] = useState('168')
  const [maxUses, setMaxUses] = useState('1')
  const [expires, setExpires] = useState('168')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)
  const list = [...(roles.data?.roles ?? [])].sort((a, b) => b.position - a.position)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    const input: InviteInput = { label: label.trim() || undefined, creates_guest: guest || undefined }
    if (roleId) input.role_id = roleId
    if (guest) input.guest_ttl_hours = Number(guestTtl)
    if (maxUses) input.max_uses = Number(maxUses)
    if (expires) input.expires_in_hours = Number(expires)
    try {
      const invite = await createInvite(input)
      onCreated(invite)
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
      setBusy(false)
    }
  }

  const fieldError = (f: string) => (error?.field === f ? error.text : null)
  return (
    <Dialog
      title={t('admin.invites.create')}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="create-invite" busy={busy}>
            {t('admin.invites.create')}
          </Button>
        </>
      }
    >
      <form id="create-invite" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        <TextField label={t('admin.invites.label')} value={label} maxLength={128} hint={t('admin.invites.labelHint')} error={fieldError('label')} onChange={(e) => setLabel(e.target.value)} data-autofocus />
        <SelectField
          label={t('admin.invites.role')}
          value={roleId}
          hint={t('admin.invites.roleHint')}
          error={fieldError('role_id')}
          onChange={(e) => setRoleId(e.target.value)}
          options={[{ value: '', label: t('admin.invites.defaultRole') }, ...list.map((r) => ({ value: r.id, label: r.name }))]}
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField
            label={t('admin.invites.maxUses')}
            value={maxUses}
            error={fieldError('max_uses')}
            onChange={(e) => setMaxUses(e.target.value)}
            options={[
              { value: '1', label: t('admin.invites.uses', { count: 1 }) },
              { value: '5', label: t('admin.invites.uses', { count: 5 }) },
              { value: '10', label: t('admin.invites.uses', { count: 10 }) },
              { value: '25', label: t('admin.invites.uses', { count: 25 }) },
              { value: '100', label: t('admin.invites.uses', { count: 100 }) },
              { value: '', label: t('admin.invites.unlimited') },
            ]}
          />
          <SelectField
            label={t('admin.invites.expiresIn')}
            value={expires}
            error={fieldError('expires_in_hours')}
            onChange={(e) => setExpires(e.target.value)}
            options={[
              ...EXPIRY_OPTIONS.map((h) => ({ value: String(h), label: t(`admin.invites.expiry.${h}`) })),
              { value: '', label: t('admin.invites.never') },
            ]}
          />
        </div>
        <Switch label={t('admin.invites.guest')} description={t('admin.invites.guestHint')} checked={guest} onChange={setGuest} />
        {guest && (
          <SelectField
            label={t('admin.invites.guestTtl')}
            value={guestTtl}
            error={fieldError('guest_ttl_hours')}
            onChange={(e) => setGuestTtl(e.target.value)}
            options={EXPIRY_OPTIONS.map((h) => ({ value: String(h), label: t(`admin.invites.expiry.${h}`) }))}
          />
        )}
        {error && !error.field && <Alert>{error.text}</Alert>}
      </form>
    </Dialog>
  )
}

export function InvitesPage() {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const [all, setAll] = useState(false)
  const [creating, setCreating] = useState(false)
  const [created, setCreated] = useState<Invite | null>(null)
  const [revoking, setRevoking] = useState<Invite | null>(null)
  const invites = useQuery({ queryKey: ['admin', 'invites', all], queryFn: () => listInvites(all) })
  const roles = useAdminRoles()
  const users = useRealtime((s) => s.users)
  const roleName = (id: string | null) => (id ? (roles.data?.roles.find((r) => r.id === id)?.name ?? '–') : t('admin.invites.defaultRole'))

  const columns: Column<Invite>[] = [
    {
      key: 'invite',
      header: t('admin.invites.invite'),
      render: (i) => (
        <span className="flex flex-col">
          <span className="font-medium">{i.label || t('admin.invites.unnamed')}</span>
          <span className="font-mono text-xs text-muted">{i.code_hint}…</span>
        </span>
      ),
    },
    {
      key: 'role',
      header: t('admin.invites.role'),
      render: (i) => (
        <span className="inline-flex flex-wrap gap-1">
          {roleName(i.role_id)}
          {i.creates_guest && <Tag tone="warning">{t('users.guest')}</Tag>}
        </span>
      ),
    },
    {
      key: 'uses',
      header: t('admin.invites.usesLabel'),
      className: 'whitespace-nowrap tabular-nums',
      render: (i) => (i.max_uses ? `${i.use_count} / ${i.max_uses}` : `${i.use_count} / ∞`),
    },
    {
      key: 'expires',
      header: t('admin.invites.expires'),
      className: 'whitespace-nowrap',
      render: (i) => (i.expires_at ? formatDateTime(i.expires_at, i18n.language) : t('admin.invites.never')),
    },
    {
      key: 'state',
      header: t('admin.invites.state'),
      render: (i) =>
        i.revoked_at ? <Tag tone="danger">{t('admin.invites.revoked')}</Tag> : i.usable ? <Tag tone="success">{t('admin.invites.active')}</Tag> : <Tag>{t('admin.invites.used')}</Tag>,
    },
    {
      key: 'creator',
      header: t('admin.invites.createdBy'),
      render: (i) => (
        <span className="flex flex-col">
          <span>{i.created_by ? displayName(users[i.created_by]) : '–'}</span>
          <span className="text-xs text-muted">{formatDateTime(i.created_at, i18n.language)}</span>
        </span>
      ),
    },
    {
      key: 'actions',
      header: t('admin.users.actions'),
      srOnlyHeader: true,
      className: 'text-right',
      render: (i) =>
        !i.revoked_at && i.usable ? <IconButton icon="trash" size="sm" tone="danger" label={t('admin.invites.revoke', { name: i.label || i.code_hint })} onClick={() => setRevoking(i)} /> : null,
    },
  ]

  return (
    <SectionGuard section="invites">
      <AdminPage
        title={t('admin.sections.invites')}
        description={t('admin.invites.description')}
        actions={
          <Button onClick={() => setCreating(true)}>
            <Icon name="plus" size={16} />
            {t('admin.invites.create')}
          </Button>
        }
      >
        <Switch label={t('admin.invites.showAll')} checked={all} onChange={setAll} className="max-w-md" />
        {invites.isError && <Alert>{apiErrorText(invites.error)}</Alert>}
        <DataTable label={t('admin.sections.invites')} rows={invites.data ?? []} columns={columns} rowKey={(i) => i.id} loading={invites.isLoading} empty={t('admin.invites.none')} />
        {creating && (
          <CreateInviteDialog
            onClose={() => setCreating(false)}
            onCreated={(invite) => {
              setCreating(false)
              setCreated(invite)
              void qc.invalidateQueries({ queryKey: ['admin', 'invites'] })
            }}
          />
        )}
        {created && <CreatedInviteDialog invite={created} onClose={() => setCreated(null)} />}
        {revoking && (
          <ConfirmDialog
            title={t('admin.invites.revokeTitle')}
            message={t('admin.invites.revokeText')}
            confirmLabel={t('admin.invites.revokeShort')}
            onClose={() => setRevoking(null)}
            onConfirm={async () => {
              await revokeInvite(revoking.id)
              toast('admin.invites.revokedToast', 'success')
              await qc.invalidateQueries({ queryKey: ['admin', 'invites'] })
            }}
          />
        )}
      </AdminPage>
    </SectionGuard>
  )
}

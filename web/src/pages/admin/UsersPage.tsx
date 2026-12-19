// User management: search and filter accounts, create users and open the
// detail dialog (?user=<id>, also linked from the user menu).

import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { createAdminUser, listAdminUsers, type AccountStatus, type AdminRole, type AdminUser } from '../../api/admin'
import { isApiError } from '../../api/errors'
import { Dialog } from '../../components/Dialog'
import { SelectField, Switch } from '../../components/form'
import { Icon } from '../../components/icons'
import { DataTable, Pager, type Column } from '../../components/Table'
import { Alert, Button, Tag, TextField } from '../../components/ui'
import { RolePicker } from '../../features/admin/RolePicker'
import { RoleTags, StatusTag } from '../../features/admin/UserTags'
import { useAdminRoles } from '../../features/admin/useAdminRoles'
import { UserAvatar } from '../../features/users/UserAvatar'
import { apiErrorText } from '../../i18n'
import { bytesToBase64Url } from '../../lib/base64'
import { formatDateTime, fromDateTimeLocal } from '../../lib/format'
import { useAuthConfig } from '../auth/useAuthConfig'
import { displayName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'
import { UserDetailDialog } from './UserDetail'
import { HomeServerTag } from '../../features/federation/HomeServerTag'

const PAGE_SIZE = 50

/** A random 24-character password for new accounts (144 bits). */
function generatePassword(): string {
  const bytes = new Uint8Array(18)
  crypto.getRandomValues(bytes)
  return bytesToBase64Url(bytes)
}

function CreateUserDialog({ roles, onClose, onCreated }: { roles: AdminRole[]; onClose: () => void; onCreated: (u: AdminUser) => void }) {
  const { t } = useTranslation()
  const config = useAuthConfig()
  const [username, setUsername] = useState('')
  const [display, setDisplay] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [roleIds, setRoleIds] = useState<string[]>([])
  const [guest, setGuest] = useState(false)
  const [guestUntil, setGuestUntil] = useState('')
  const [mfa, setMfa] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)
  const min = config.data?.password_min_length ?? 12

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const user = await createAdminUser({
        username: username.trim(),
        password,
        display_name: display.trim() || undefined,
        email: email.trim() || undefined,
        role_ids: roleIds.length > 0 ? roleIds : undefined,
        is_guest: guest || undefined,
        guest_expires_at: guest ? (fromDateTimeLocal(guestUntil) ?? undefined) : undefined,
        mfa_required: mfa || undefined,
      })
      toast('admin.users.created', 'success', { name: user.username })
      onCreated(user)
      onClose()
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
      setBusy(false)
    }
  }

  const fieldError = (f: string) => (error?.field === f ? error.text : null)
  return (
    <Dialog
      title={t('admin.users.create')}
      onClose={onClose}
      size="lg"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="create-user" busy={busy} disabled={!username.trim() || password.length < min}>
            {t('admin.users.create')}
          </Button>
        </>
      }
    >
      <form id="create-user" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4" noValidate>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            label={t('auth.register.username')}
            value={username}
            autoComplete="off"
            maxLength={32}
            hint={t('auth.register.usernameRule')}
            error={fieldError('username')}
            onChange={(e) => setUsername(e.target.value)}
            data-autofocus
          />
          <TextField
            label={t('admin.users.displayName')}
            value={display}
            maxLength={64}
            error={fieldError('display_name')}
            onChange={(e) => setDisplay(e.target.value)}
          />
          <TextField label={t('admin.users.email')} type="email" value={email} error={fieldError('email')} onChange={(e) => setEmail(e.target.value)} />
          <div className="flex flex-col gap-1.5">
            <TextField
              label={t('admin.users.initialPassword')}
              type={showPassword ? 'text' : 'password'}
              autoComplete="new-password"
              value={password}
              hint={fieldError('password') ? undefined : t('auth.register.passwordRule', { count: min })}
              error={fieldError('password')}
              onChange={(e) => setPassword(e.target.value)}
            />
            <div className="flex gap-2">
              <Button
                variant="ghost"
                className="px-2 py-1 text-xs"
                onClick={() => {
                  setPassword(generatePassword())
                  setShowPassword(true)
                }}
              >
                {t('admin.users.generate')}
              </Button>
              <Button variant="ghost" className="px-2 py-1 text-xs" onClick={() => setShowPassword((v) => !v)} aria-pressed={showPassword}>
                {showPassword ? t('admin.users.hidePassword') : t('admin.users.showPassword')}
              </Button>
            </div>
          </div>
        </div>
        <RolePicker roles={roles} value={roleIds} onChange={setRoleIds} label={t('admin.users.roles')} />
        <p className="-mt-2 text-xs text-muted">{t('admin.users.rolesDefault')}</p>
        <Switch label={t('admin.users.guest')} description={t('admin.users.guestHint')} checked={guest} onChange={setGuest} />
        {guest && (
          <TextField
            label={t('admin.users.guestUntil')}
            type="datetime-local"
            value={guestUntil}
            error={fieldError('guest_expires_at')}
            hint={t('admin.users.guestUntilHint')}
            onChange={(e) => setGuestUntil(e.target.value)}
          />
        )}
        <Switch label={t('admin.users.mfaRequired')} description={t('admin.users.mfaRequiredHint')} checked={mfa} onChange={setMfa} />
        {error && !error.field && <Alert>{error.text}</Alert>}
      </form>
    </Dialog>
  )
}

export function UsersPage() {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const [params, setParams] = useSearchParams()
  const [search, setSearch] = useState('')
  const [query, setQuery] = useState('')
  const [status, setStatus] = useState<AccountStatus | ''>('')
  const [roleId, setRoleId] = useState('')
  const [offset, setOffset] = useState(0)
  const [creating, setCreating] = useState(false)
  const roles = useAdminRoles()
  const selfId = useRealtime((s) => s.selfId)
  const avatars = useRealtime((s) => s.users)
  const openId = params.get('user')

  // Searching waits for a short pause in typing.
  useEffect(() => {
    const timer = setTimeout(() => {
      setQuery(search.trim())
      setOffset(0)
    }, 300)
    return () => clearTimeout(timer)
  }, [search])

  const users = useQuery({
    queryKey: ['admin', 'users', { query, status, roleId, offset }],
    queryFn: ({ signal }) => listAdminUsers({ q: query || undefined, status: status || undefined, role_id: roleId || undefined, limit: PAGE_SIZE, offset }, signal),
    placeholderData: keepPreviousData,
  })

  const open = (id: string | null) => {
    const next = new URLSearchParams(params)
    if (id) next.set('user', id)
    else next.delete('user')
    setParams(next, { replace: !id })
  }

  const roleList = roles.data?.roles ?? []
  const columns: Column<AdminUser>[] = [
    {
      key: 'user',
      header: t('admin.users.user'),
      render: (u) => (
        <button type="button" onClick={() => open(u.id)} className="flex items-center gap-2 text-left hover:underline">
          <UserAvatar name={displayName(u)} url={avatars[u.id]?.avatar_url} size={28} />
          <span className="min-w-0">
            <span className="block truncate font-medium">
              {displayName(u)}
              {u.id === selfId && <span className="ml-1 text-xs text-muted">({t('admin.users.you')})</span>}
            </span>
            <span className="block truncate text-xs text-muted">@{u.username}</span>
          </span>
        </button>
      ),
    },
    { key: 'status', header: t('admin.users.statusLabel'), render: (u) => <StatusTag user={u} /> },
    {
      key: 'roles',
      header: t('admin.users.roles'),
      render: (u) => (
        <span className="inline-flex flex-wrap gap-1">
          {u.is_guest && <Tag tone="warning">{t('users.guest')}</Tag>}
          {u.is_bot && <Tag tone="accent">{t('users.bot')}</Tag>}
          {u.home_server_id && <HomeServerTag serverId={u.home_server_id} />}
          <RoleTags ids={u.role_ids} roles={roleList} />
        </span>
      ),
    },
    {
      key: 'mfa',
      header: t('admin.users.mfa'),
      render: (u) =>
        u.totp_enabled ? (
          <span className="inline-flex text-success" title={t('settings.security.enabled')}>
            <Icon name="shieldCheck" size={16} />
            <span className="sr-only">{t('settings.security.enabled')}</span>
          </span>
        ) : (
          <span className="text-muted">–</span>
        ),
    },
    { key: 'login', header: t('admin.users.lastLogin'), className: 'whitespace-nowrap', render: (u) => (u.last_login_at ? formatDateTime(u.last_login_at, i18n.language) : t('admin.updates.never')) },
    { key: 'created', header: t('admin.users.createdAt'), className: 'whitespace-nowrap', render: (u) => formatDateTime(u.created_at, i18n.language) },
    {
      key: 'actions',
      header: t('admin.users.actions'),
      srOnlyHeader: true,
      className: 'text-right',
      render: (u) => (
        <Button variant="secondary" className="px-3 py-1" onClick={() => open(u.id)} aria-label={t('admin.users.manage', { name: u.username })}>
          {t('admin.users.manageShort')}
        </Button>
      ),
    },
  ]

  return (
    <SectionGuard section="users">
      <AdminPage
        title={t('admin.sections.users')}
        description={t('admin.users.description')}
        actions={
          <Button onClick={() => setCreating(true)}>
            <Icon name="plus" size={16} />
            {t('admin.users.create')}
          </Button>
        }
      >
        <div className="flex flex-wrap items-end gap-3" role="search">
          <TextField
            label={t('admin.users.search')}
            type="search"
            value={search}
            placeholder={t('admin.users.searchPlaceholder')}
            onChange={(e) => setSearch(e.target.value)}
            className="min-w-56 flex-1"
          />
          <SelectField
            label={t('admin.users.statusLabel')}
            value={status}
            onChange={(e) => {
              setStatus(e.target.value as AccountStatus | '')
              setOffset(0)
            }}
            options={[
              { value: '', label: t('admin.users.anyStatus') },
              { value: 'active', label: t('admin.users.status.active') },
              { value: 'pending_approval', label: t('admin.users.status.pending_approval') },
              { value: 'disabled', label: t('admin.users.status.disabled') },
            ]}
          />
          <SelectField
            label={t('admin.users.role')}
            value={roleId}
            onChange={(e) => {
              setRoleId(e.target.value)
              setOffset(0)
            }}
            options={[{ value: '', label: t('admin.users.anyRole') }, ...roleList.map((r) => ({ value: r.id, label: r.name }))]}
          />
        </div>
        {users.isError && <Alert>{apiErrorText(users.error)}</Alert>}
        <DataTable
          label={t('admin.sections.users')}
          rows={users.data?.users ?? []}
          columns={columns}
          rowKey={(u) => u.id}
          loading={users.isLoading}
          empty={t('admin.users.none')}
          rowClassName={(u) => (u.id === openId ? 'bg-accent/10' : '')}
        />
        {users.data && <Pager offset={users.data.offset} limit={users.data.limit} total={users.data.total} onChange={setOffset} />}
        {creating && (
          <CreateUserDialog
            roles={roleList}
            onClose={() => setCreating(false)}
            onCreated={(u) => {
              void qc.invalidateQueries({ queryKey: ['admin', 'users'] })
              open(u.id)
            }}
          />
        )}
        {openId && <UserDetailDialog key={openId} userId={openId} roles={roleList} onClose={() => open(null)} />}
      </AdminPage>
    </SectionGuard>
  )
}

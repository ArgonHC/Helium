// Detail dialog of one account: profile, roles, second factor, password,
// sessions, approval/disable and deletion.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  deleteAdminUser,
  getAdminUser,
  resetUserMfa,
  resetUserPassword,
  revokeUserSessions,
  setUserRoles,
  setUserStatus,
  updateAdminUser,
  type AdminRole,
  type AdminUser,
} from '../../api/admin'
import { isApiError } from '../../api/errors'
import { hasPermission, Permission } from '../../api/permissions'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Section, Switch } from '../../components/form'
import { DataTable } from '../../components/Table'
import { Tabs } from '../../components/Tabs'
import { Alert, Button, Spinner, Tag, TextField } from '../../components/ui'
import { RolePicker } from '../../features/admin/RolePicker'
import { RoleTags, StatusTag } from '../../features/admin/UserTags'
import { UserAvatar } from '../../features/users/UserAvatar'
import { apiErrorText } from '../../i18n'
import { describeUserAgent, formatDateTime, fromDateTimeLocal, toDateTimeLocal } from '../../lib/format'
import { useAuthConfig } from '../auth/useAuthConfig'
import { displayName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { useUi } from '../../stores/ui'

type DetailTab = 'profile' | 'roles' | 'security'
type Pending = 'disable' | 'revoke' | 'mfa' | 'delete' | null

export function UserDetailDialog({ userId, roles, onClose }: { userId: string; roles: AdminRole[]; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const perms = useRealtime((s) => s.permissions)
  const live = useRealtime((s) => s.users[userId])
  const selfId = useRealtime((s) => s.selfId)
  const detail = useQuery({ queryKey: ['admin', 'user', userId], queryFn: () => getAdminUser(userId) })
  const [tab, setTab] = useState<DetailTab>('profile')
  const [pending, setPending] = useState<Pending>(null)
  const [busy, setBusy] = useState(false)

  const refresh = async (user?: AdminUser) => {
    if (user) qc.setQueryData(['admin', 'user', userId], (old: Awaited<ReturnType<typeof getAdminUser>> | undefined) => (old ? { ...old, user } : old))
    await qc.invalidateQueries({ queryKey: ['admin', 'user', userId] })
    await qc.invalidateQueries({ queryKey: ['admin', 'users'] })
  }

  const changeStatus = async (action: 'approve' | 'enable' | 'disable') => {
    setBusy(true)
    try {
      const user = await setUserStatus(userId, action)
      toast(`admin.users.done.${action}`, 'success', { name: user.username })
      await refresh(user)
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }

  const data = detail.data
  const user = data?.user
  const self = userId === selfId
  return (
    <Dialog title={user ? t('admin.users.detailTitle', { name: user.username }) : t('admin.users.detail')} onClose={onClose} size="xl" flush>
      {detail.isLoading && (
        <div className="flex justify-center py-10">
          <Spinner label={t('app.loading')} />
        </div>
      )}
      {detail.isError && (
        <div className="p-5">
          <Alert>{apiErrorText(detail.error)}</Alert>
        </div>
      )}
      {data && user && (
        <div className="flex flex-col">
          <div className="flex flex-wrap items-center gap-4 border-b border-border px-5 py-4">
            <UserAvatar name={displayName(user)} url={live?.avatar_url} size={56} presence={live?.presence} />
            <div className="min-w-0 flex-1">
              <p className="truncate text-lg font-semibold">{displayName(user)}</p>
              <p className="truncate text-sm text-muted">@{user.username}</p>
              <div className="mt-1 flex flex-wrap gap-1">
                <StatusTag user={user} />
                {user.is_guest && <Tag tone="warning">{t('users.guest')}</Tag>}
                <RoleTags ids={user.role_ids} roles={roles} />
              </div>
            </div>
            <div className="flex flex-wrap gap-2">
              {user.account_status === 'pending_approval' && (
                <Button busy={busy} onClick={() => void changeStatus('approve')}>
                  {t('admin.users.approve')}
                </Button>
              )}
              {user.account_status === 'disabled' && (
                <Button variant="secondary" busy={busy} onClick={() => void changeStatus('enable')}>
                  {t('admin.users.enable')}
                </Button>
              )}
              {user.account_status === 'active' && !self && (
                <Button variant="secondary" disabled={busy} onClick={() => setPending('disable')}>
                  {t('admin.users.disable')}
                </Button>
              )}
              {!self && hasPermission(perms, Permission.BanMembers) && (
                <Button variant="secondary" onClick={() => useUi.getState().openModal({ kind: 'ban', userId })}>
                  {t('moderation.ban')}
                </Button>
              )}
              {!self && (
                <Button variant="danger" onClick={() => setPending('delete')}>
                  {t('ui.delete')}
                </Button>
              )}
            </div>
          </div>
          <Tabs
            label={t('admin.users.detail')}
            value={tab}
            onChange={setTab}
            className="px-5"
            tabs={[
              { id: 'profile', label: t('admin.users.tabs.profile') },
              { id: 'roles', label: t('admin.users.tabs.roles') },
              { id: 'security', label: t('admin.users.tabs.security') },
            ]}
          >
            <div className="flex flex-col gap-4 py-4">
              {tab === 'profile' && <ProfileForm user={user} onSaved={(u) => void refresh(u)} />}
              {tab === 'roles' && <RolesForm user={user} roles={roles} onSaved={(u) => void refresh(u)} />}
              {tab === 'security' && (
                <>
                  <Section title={t('admin.users.secondFactor')}>
                    <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-sm sm:grid-cols-[max-content_1fr]">
                      <dt className="text-muted">{t('settings.security.totp')}</dt>
                      <dd>{user.totp_enabled ? t('settings.security.enabled') : t('settings.security.disabled')}</dd>
                      <dt className="text-muted">{t('settings.security.passkeys')}</dt>
                      <dd>{data.passkeys}</dd>
                      <dt className="text-muted">{t('admin.users.password')}</dt>
                      <dd>{user.has_password ? t('admin.users.passwordSet') : t('admin.users.passwordNone')}</dd>
                      {user.locked_until && (
                        <>
                          <dt className="text-muted">{t('admin.users.lockedUntil')}</dt>
                          <dd>{formatDateTime(user.locked_until, i18n.language)}</dd>
                        </>
                      )}
                    </dl>
                    {(user.totp_enabled || data.passkeys > 0) && !self && (
                      <div>
                        <Button variant="secondary" onClick={() => setPending('mfa')}>
                          {t('admin.users.resetMfa')}
                        </Button>
                      </div>
                    )}
                  </Section>
                  {!self && <PasswordForm userId={userId} />}
                  <Section
                    title={t('settings.security.sessions')}
                    actions={
                      data.sessions.length > 0 && !self ? (
                        <Button variant="secondary" onClick={() => setPending('revoke')}>
                          {t('admin.users.revokeSessions')}
                        </Button>
                      ) : undefined
                    }
                  >
                    <DataTable
                      label={t('settings.security.sessions')}
                      rows={data.sessions}
                      rowKey={(s) => s.id}
                      empty={t('admin.users.noSessions')}
                      columns={[
                        { key: 'device', header: t('admin.users.device'), render: (s) => s.device_label || describeUserAgent(s.user_agent) },
                        { key: 'ip', header: t('admin.users.ip'), render: (s) => <span className="font-mono text-xs">{s.ip_address ?? '–'}</span> },
                        { key: 'method', header: t('admin.users.method'), render: (s) => t(`settings.security.method.${s.auth_method === 'passkey' || s.auth_method === 'oidc' ? s.auth_method : 'password'}`) },
                        { key: 'seen', header: t('admin.users.lastSeen'), className: 'whitespace-nowrap', render: (s) => formatDateTime(s.last_seen_at, i18n.language) },
                      ]}
                    />
                  </Section>
                </>
              )}
            </div>
          </Tabs>
        </div>
      )}

      {user && pending === 'disable' && (
        <ConfirmDialog
          title={t('admin.users.disable')}
          message={t('admin.users.disableText', { name: user.username })}
          confirmLabel={t('admin.users.disable')}
          onClose={() => setPending(null)}
          onConfirm={async () => {
            const u = await setUserStatus(userId, 'disable')
            toast('admin.users.done.disable', 'success', { name: u.username })
            await refresh(u)
          }}
        />
      )}
      {user && pending === 'revoke' && (
        <ConfirmDialog
          title={t('admin.users.revokeSessions')}
          message={t('admin.users.revokeText', { name: user.username })}
          confirmLabel={t('admin.users.revokeSessions')}
          onClose={() => setPending(null)}
          onConfirm={async () => {
            const res = await revokeUserSessions(userId)
            toast('settings.security.revokedCount', 'success', { count: res.revoked })
            await refresh()
          }}
        />
      )}
      {user && pending === 'mfa' && (
        <ConfirmDialog
          title={t('admin.users.resetMfa')}
          message={t('admin.users.resetMfaText', { name: user.username })}
          confirmLabel={t('admin.users.resetMfa')}
          onClose={() => setPending(null)}
          onConfirm={async () => {
            await resetUserMfa(userId)
            toast('admin.users.mfaReset', 'success', { name: user.username })
            await refresh()
          }}
        />
      )}
      {user && pending === 'delete' && (
        <DeleteUserDialog
          user={user}
          onClose={() => setPending(null)}
          onDeleted={() => {
            void qc.invalidateQueries({ queryKey: ['admin', 'users'] })
            onClose()
          }}
        />
      )}
    </Dialog>
  )
}

function FieldRow({ children }: { children: ReactNode }) {
  return <div className="grid gap-4 sm:grid-cols-2">{children}</div>
}

function ProfileForm({ user, onSaved }: { user: AdminUser; onSaved: (u: AdminUser) => void }) {
  const { t, i18n } = useTranslation()
  const [display, setDisplay] = useState(user.display_name ?? '')
  const [email, setEmail] = useState(user.email ?? '')
  const [mfa, setMfa] = useState(user.mfa_required)
  const [guestUntil, setGuestUntil] = useState(toDateTimeLocal(user.guest_expires_at))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const patch: Parameters<typeof updateAdminUser>[1] = {}
      if (display.trim() !== (user.display_name ?? '')) patch.display_name = display.trim()
      if (email.trim() !== (user.email ?? '')) patch.email = email.trim()
      if (mfa !== user.mfa_required) patch.mfa_required = mfa
      const exp = fromDateTimeLocal(guestUntil)
      if (user.is_guest && exp && exp !== user.guest_expires_at) patch.guest_expires_at = exp
      const updated = await updateAdminUser(user.id, patch)
      toast('settings.saved', 'success')
      onSaved(updated)
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }

  const fieldError = (f: string) => (error?.field === f ? error.text : null)
  return (
    <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
      <FieldRow>
        <TextField label={t('admin.users.displayName')} value={display} maxLength={64} error={fieldError('display_name')} onChange={(e) => setDisplay(e.target.value)} />
        <TextField label={t('admin.users.email')} type="email" value={email} error={fieldError('email')} onChange={(e) => setEmail(e.target.value)} />
      </FieldRow>
      {user.is_guest && (
        <TextField
          label={t('admin.users.guestUntil')}
          type="datetime-local"
          value={guestUntil}
          error={fieldError('guest_expires_at')}
          onChange={(e) => setGuestUntil(e.target.value)}
          className="max-w-xs"
        />
      )}
      <Switch label={t('admin.users.mfaRequired')} description={t('admin.users.mfaRequiredHint')} checked={mfa} onChange={setMfa} />
      <dl className="grid grid-cols-1 gap-x-6 gap-y-1 text-sm sm:grid-cols-[max-content_1fr]">
        <dt className="text-muted">{t('admin.users.createdAt')}</dt>
        <dd>{formatDateTime(user.created_at, i18n.language)}</dd>
        <dt className="text-muted">{t('admin.users.lastLogin')}</dt>
        <dd>{user.last_login_at ? formatDateTime(user.last_login_at, i18n.language) : t('admin.updates.never')}</dd>
        <dt className="text-muted">{t('admin.users.lastSeen')}</dt>
        <dd>{user.last_seen_at ? formatDateTime(user.last_seen_at, i18n.language) : t('admin.updates.never')}</dd>
        <dt className="text-muted">{t('app.language')}</dt>
        <dd>{user.locale === 'de' ? 'Deutsch' : 'English'}</dd>
      </dl>
      {error && !error.field && <Alert>{error.text}</Alert>}
      <div className="flex justify-end">
        <Button type="submit" busy={busy}>
          {t('ui.save')}
        </Button>
      </div>
    </form>
  )
}

function RolesForm({ user, roles, onSaved }: { user: AdminUser; roles: AdminRole[]; onSaved: (u: AdminUser) => void }) {
  const { t } = useTranslation()
  const [ids, setIds] = useState<string[]>(user.role_ids)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const dirty = ids.length !== user.role_ids.length || ids.some((id) => !user.role_ids.includes(id))
  const save = async () => {
    setBusy(true)
    setError(null)
    try {
      const updated = await setUserRoles(user.id, ids)
      toast('settings.saved', 'success')
      onSaved(updated)
    } catch (err) {
      setError(apiErrorText(err))
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="flex flex-col gap-4">
      <RolePicker roles={roles} value={ids} onChange={setIds} label={t('admin.users.roles')} />
      {ids.length === 0 && <Alert tone="warning">{t('admin.users.needsRole')}</Alert>}
      {error && <Alert>{error}</Alert>}
      <div className="flex justify-end">
        <Button busy={busy} disabled={!dirty || ids.length === 0} onClick={() => void save()}>
          {t('ui.save')}
        </Button>
      </div>
    </div>
  )
}

function PasswordForm({ userId }: { userId: string }) {
  const { t } = useTranslation()
  const config = useAuthConfig()
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const min = config.data?.password_min_length ?? 12
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await resetUserPassword(userId, password)
      setPassword('')
      toast('admin.users.passwordReset', 'success')
    } catch (err) {
      setError(apiErrorText(err))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Section title={t('admin.users.setPassword')} description={t('admin.users.setPasswordHint')}>
      <form onSubmit={(e) => void submit(e)} className="flex flex-wrap items-end gap-2" noValidate>
        <TextField
          label={t('settings.account.newPassword')}
          type="password"
          autoComplete="new-password"
          value={password}
          hint={t('auth.register.passwordRule', { count: min })}
          onChange={(e) => setPassword(e.target.value)}
          className="min-w-60 flex-1"
        />
        <Button type="submit" variant="secondary" busy={busy} disabled={password.length < min}>
          {t('admin.users.setPassword')}
        </Button>
      </form>
      {error && <Alert>{error}</Alert>}
    </Section>
  )
}

function DeleteUserDialog({ user, onClose, onDeleted }: { user: AdminUser; onClose: () => void; onDeleted: () => void }) {
  const { t } = useTranslation()
  const [confirm, setConfirm] = useState('')
  return (
    <ConfirmDialog
      title={t('admin.users.deleteTitle', { name: user.username })}
      message={t('admin.users.deleteText')}
      confirmLabel={t('ui.delete')}
      disabled={confirm !== user.username}
      onClose={onClose}
      onConfirm={async () => {
        await deleteAdminUser(user.id)
        toast('admin.users.deleted', 'success', { name: user.username })
        onDeleted()
      }}
    >
      <TextField label={t('admin.users.typeToConfirm', { name: user.username })} value={confirm} autoComplete="off" onChange={(e) => setConfirm(e.target.value)} />
    </ConfirmDialog>
  )
}

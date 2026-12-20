// Account settings: profile picture, display name, status, social links,
// language, privacy (read receipts), password and account details.

import { useRef, useState, type ChangeEvent, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { listDMs } from '../../api/chat'
import { isApiError } from '../../api/errors'
import { changePassword, deleteAvatar, updateMe, uploadAvatar } from '../../api/me'
import { hasPermission, Permission } from '../../api/permissions'
import type { Locale, SocialLinks } from '../../api/types'
import { Section, SelectField, Switch } from '../../components/form'
import { Alert, Button, Tag, TextField } from '../../components/ui'
import { apiErrorText, LOCALES, setLocale } from '../../i18n'
import { formatDateTime, roleColor } from '../../lib/format'
import { displayName, useRealtime } from '../../stores/realtime'
import { useSession } from '../../stores/session'
import { toast } from '../../stores/toasts'
import { useAuthConfig } from '../../pages/auth/useAuthConfig'
import { SOCIAL_PLATFORMS } from '../users/social'
import { UserAvatar } from '../users/UserAvatar'
import { AppShellSection } from './AppShellSection'

const AVATAR_TYPES = 'image/png,image/jpeg,image/gif,image/webp'
const AVATAR_MAX_BYTES = 10 << 20
const LANGUAGE_NAMES: Record<Locale, string> = { en: 'English', de: 'Deutsch' }

export function AccountTab() {
  return (
    <>
      <ProfileSection />
      <SocialSection />
      <LanguageSection />
      <PrivacySection />
      <PasswordSection />
      <AccountInfo />
      <AppShellSection />
    </>
  )
}

function ProfileSection() {
  const { t } = useTranslation()
  const user = useSession((s) => s.user)
  const perms = useRealtime((s) => s.permissions)
  const live = useRealtime((s) => (user ? s.users[user.id] : undefined))
  const [name, setName] = useState(user?.display_name ?? '')
  const [status, setStatus] = useState(user?.status_text ?? '')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)
  const [avatarBusy, setAvatarBusy] = useState(false)
  const [preview, setPreview] = useState<string | null>(null)
  const fileRef = useRef<HTMLInputElement>(null)
  if (!user) return null
  const canRename = hasPermission(perms, Permission.ChangeNickname)
  const dirty = (canRename && name.trim() !== (user.display_name ?? '')) || status.trim() !== (user.status_text ?? '')
  const avatarUrl = preview ?? live?.avatar_url ?? null

  const save = async (e: FormEvent) => {
    e.preventDefault()
    setSaving(true)
    setError(null)
    try {
      const patch: { display_name?: string; status_text?: string } = { status_text: status.trim() }
      if (canRename) patch.display_name = name.trim()
      const updated = await updateMe(patch)
      useSession.getState().setUser(updated)
      setName(updated.display_name ?? '')
      setStatus(updated.status_text ?? '')
      toast('settings.saved', 'success')
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
    } finally {
      setSaving(false)
    }
  }

  const onFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    if (file.size > AVATAR_MAX_BYTES) {
      toast('errors.file_too_large', 'error')
      return
    }
    setAvatarBusy(true)
    try {
      const res = await uploadAvatar(file, file.name)
      setPreview(res.avatar_url)
      await useSession.getState().reloadUser()
      toast('settings.account.avatarUpdated', 'success')
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setAvatarBusy(false)
    }
  }

  const removeAvatar = async () => {
    setAvatarBusy(true)
    try {
      await deleteAvatar()
      setPreview(null)
      await useSession.getState().reloadUser()
      toast('settings.account.avatarRemoved', 'success')
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setAvatarBusy(false)
    }
  }

  return (
    <Section title={t('settings.account.profile')} description={t('settings.account.profileHint')}>
      <div className="flex flex-wrap items-center gap-4">
        <UserAvatar name={displayName(user)} url={avatarUrl} size={72} />
        <div className="flex flex-wrap gap-2">
          <input ref={fileRef} type="file" accept={AVATAR_TYPES} className="hidden" onChange={(e) => void onFile(e)} tabIndex={-1} aria-hidden="true" />
          <Button variant="secondary" busy={avatarBusy} onClick={() => fileRef.current?.click()}>
            {t('settings.account.uploadAvatar')}
          </Button>
          {(user.avatar_file_id || preview) && (
            <Button variant="ghost" disabled={avatarBusy} onClick={() => void removeAvatar()}>
              {t('settings.account.removeAvatar')}
            </Button>
          )}
        </div>
        <p className="w-full text-xs text-muted">{t('settings.account.avatarHint')}</p>
      </div>
      <form onSubmit={(e) => void save(e)} className="flex flex-col gap-4">
        <TextField
          label={t('settings.account.displayName')}
          value={name}
          maxLength={64}
          placeholder={user.username}
          disabled={!canRename}
          hint={canRename ? t('settings.account.displayNameHint') : t('settings.account.displayNameLocked')}
          error={error?.field === 'display_name' ? error.text : null}
          onChange={(e) => setName(e.target.value)}
        />
        <TextField
          label={t('settings.account.status')}
          value={status}
          maxLength={128}
          placeholder={t('settings.account.statusPlaceholder')}
          error={error?.field === 'status_text' ? error.text : null}
          onChange={(e) => setStatus(e.target.value)}
        />
        {error && !error.field && <Alert>{error.text}</Alert>}
        <div className="flex justify-end">
          <Button type="submit" busy={saving} disabled={!dirty}>
            {t('ui.save')}
          </Button>
        </div>
      </form>
    </Section>
  )
}

function linkValues(links: SocialLinks | undefined): Record<string, string> {
  return Object.fromEntries(SOCIAL_PLATFORMS.map((p) => [p.key, links?.[p.key] ?? '']))
}

function SocialSection() {
  const { t } = useTranslation()
  const user = useSession((s) => s.user)
  const [values, setValues] = useState(() => linkValues(user?.social_links))
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)
  if (!user) return null
  const saved = linkValues(user.social_links)
  const dirty = SOCIAL_PLATFORMS.some((p) => values[p.key].trim() !== saved[p.key])

  const save = async (e: FormEvent) => {
    e.preventDefault()
    setSaving(true)
    setError(null)
    try {
      const links = Object.fromEntries(SOCIAL_PLATFORMS.map((p) => [p.key, values[p.key].trim()]).filter(([, v]) => v !== ''))
      const updated = await updateMe({ social_links: links })
      useSession.getState().setUser(updated)
      setValues(linkValues(updated.social_links))
      toast('settings.saved', 'success')
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
    } finally {
      setSaving(false)
    }
  }

  return (
    <Section title={t('social.title')} description={t('social.hint')}>
      <form onSubmit={(e) => void save(e)} className="flex flex-col gap-4">
        <div className="grid gap-4 sm:grid-cols-2">
          {SOCIAL_PLATFORMS.map((p) => (
            <TextField
              key={p.key}
              label={p.name}
              value={values[p.key]}
              maxLength={100}
              placeholder={p.example}
              autoComplete="off"
              spellCheck={false}
              error={error?.field === `social_links.${p.key}` ? t('social.invalid', { example: p.example }) : null}
              onChange={(e) => setValues((cur) => ({ ...cur, [p.key]: e.target.value }))}
            />
          ))}
        </div>
        {error && !error.field?.startsWith('social_links.') && <Alert>{error.text}</Alert>}
        <div className="flex justify-end">
          <Button type="submit" busy={saving} disabled={!dirty}>
            {t('ui.save')}
          </Button>
        </div>
      </form>
    </Section>
  )
}

function LanguageSection() {
  const { t } = useTranslation()
  const locale = useSession((s) => s.user?.locale ?? 'en')
  const change = (value: string) => {
    const next = value as Locale
    setLocale(next)
    updateMe({ locale: next })
      .then((u) => useSession.getState().setUser(u))
      .catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))
  }
  return (
    <Section title={t('settings.account.language')} description={t('settings.account.languageHint')}>
      <SelectField
        label={t('app.language')}
        value={locale}
        onChange={(e) => change(e.target.value)}
        options={LOCALES.map((l) => ({ value: l, label: LANGUAGE_NAMES[l] }))}
        className="max-w-xs"
      />
    </Section>
  )
}

function PrivacySection() {
  const { t } = useTranslation()
  const enabled = useSession((s) => s.user?.read_receipts ?? true)
  const [busy, setBusy] = useState(false)
  // The switch stays enabled while saving, so it keeps the keyboard focus.
  const change = async (next: boolean) => {
    if (busy) return
    setBusy(true)
    try {
      useSession.getState().setUser(await updateMe({ read_receipts: next }))
      // Read positions of conversation partners are only sent while on.
      useRealtime.getState().setDMs(await listDMs())
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }
  return (
    <Section title={t('settings.account.privacy')}>
      <Switch
        label={t('settings.account.readReceipts')}
        description={t('settings.account.readReceiptsHint')}
        checked={enabled}
        onChange={(v) => void change(v)}
      />
    </Section>
  )
}

function PasswordSection() {
  const { t } = useTranslation()
  const user = useSession((s) => s.user)
  const config = useAuthConfig()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)
  if (!user) return null
  const min = config.data?.password_min_length ?? 12
  const mismatch = confirm.length > 0 && next !== confirm
  const valid = next.length >= min && next === confirm && (!user.has_password || current.length > 0)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await changePassword(current, next)
      setCurrent('')
      setNext('')
      setConfirm('')
      await useSession.getState().reloadUser()
      toast('settings.account.passwordChanged', 'success')
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <Section
      title={user.has_password ? t('settings.account.changePassword') : t('settings.account.setPassword')}
      description={user.has_password ? t('settings.account.changePasswordHint') : t('settings.account.setPasswordHint')}
    >
      <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-4" noValidate>
        {/* Lets password managers attach the credentials to the right account. */}
        <input type="text" name="username" autoComplete="username" value={user.username} readOnly hidden />
        {user.has_password && (
          <TextField
            label={t('settings.account.currentPassword')}
            type="password"
            autoComplete="current-password"
            value={current}
            onChange={(e) => setCurrent(e.target.value)}
          />
        )}
        <TextField
          label={t('settings.account.newPassword')}
          type="password"
          autoComplete="new-password"
          value={next}
          hint={t('auth.register.passwordRule', { count: min })}
          error={error?.field === 'new_password' ? error.text : null}
          onChange={(e) => setNext(e.target.value)}
        />
        <TextField
          label={t('settings.account.confirmPassword')}
          type="password"
          autoComplete="new-password"
          value={confirm}
          error={mismatch ? t('auth.register.mismatch') : null}
          onChange={(e) => setConfirm(e.target.value)}
        />
        {error && error.field !== 'new_password' && <Alert>{error.text}</Alert>}
        <div className="flex justify-end">
          <Button type="submit" busy={busy} disabled={!valid}>
            {user.has_password ? t('settings.account.changePassword') : t('settings.account.setPassword')}
          </Button>
        </div>
      </form>
    </Section>
  )
}

function AccountInfo() {
  const { t, i18n } = useTranslation()
  const user = useSession((s) => s.user)
  const roles = useRealtime((s) => s.roles)
  if (!user) return null
  const roleNames = (user.role_ids ?? []).map((id) => roles[id]).filter((r) => r !== undefined)
  const rows: [string, ReactNode][] = [
    [t('settings.account.username'), <span className="font-mono">{user.username}</span>],
    [t('settings.account.email'), user.email || t('settings.account.noEmail')],
    [t('settings.account.memberSince'), formatDateTime(user.created_at, i18n.language)],
  ]
  if (user.is_guest && user.guest_expires_at) rows.push([t('settings.account.guestUntil'), formatDateTime(user.guest_expires_at, i18n.language)])
  return (
    <Section title={t('settings.account.info')}>
      <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-sm sm:grid-cols-[max-content_1fr]">
        {rows.map(([label, value]) => (
          <div key={label} className="contents">
            <dt className="text-muted">{label}</dt>
            <dd className="min-w-0 break-words">{value}</dd>
          </div>
        ))}
        <dt className="text-muted">{t('users.roles')}</dt>
        <dd className="flex flex-wrap gap-1">
          {user.is_guest && <Tag tone="warning">{t('users.guest')}</Tag>}
          {roleNames.length === 0 && !user.is_guest && <span className="text-muted">{t('ui.none')}</span>}
          {roleNames.map((r) => (
            <Tag key={r.id} color={roleColor(r.color)}>
              {r.name}
            </Tag>
          ))}
        </dd>
      </dl>
    </Section>
  )
}

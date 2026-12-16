import { useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams } from 'react-router'
import { getInvite, register } from '../../api/auth'
import { isApiError } from '../../api/errors'
import type { Locale } from '../../api/types'
import { Alert, Button, Spinner, TextField } from '../../components/ui'
import { errorText } from '../../i18n'
import { useSession } from '../../stores/session'
import { AuthLayout } from './AuthLayout'
import { useAuthConfig } from './useAuthConfig'

const USERNAME = /^[A-Za-z0-9._-]{3,32}$/

export function RegisterPage() {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const params = useParams<{ code?: string }>()
  const inviteCode = params.code ?? ''
  const config = useAuthConfig()
  const invite = useQuery({
    queryKey: ['invite', inviteCode],
    queryFn: () => getInvite(inviteCode),
    enabled: inviteCode !== '',
    retry: false,
  })
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ text: string; field?: string } | null>(null)
  const [pending, setPending] = useState(false)

  const minLength = config.data?.password_min_length ?? 12
  const mode = config.data?.registration_mode

  if (config.isLoading || (inviteCode && invite.isLoading)) {
    return (
      <AuthLayout title={t('auth.register.title')}>
        <div className="flex justify-center py-6">
          <Spinner label={t('app.loading')} />
        </div>
      </AuthLayout>
    )
  }

  if (pending) {
    return (
      <AuthLayout title={t('auth.register.pendingTitle')}>
        <Alert tone="info">{t('auth.register.pending')}</Alert>
        <Link to="/login" className="mt-4 block text-center text-sm text-accent hover:underline">
          {t('auth.register.backToLogin')}
        </Link>
      </AuthLayout>
    )
  }

  if (inviteCode && invite.isError) {
    return (
      <AuthLayout title={t('auth.register.title')}>
        <Alert>{errorText(isApiError(invite.error) ? invite.error.code : 'invite_invalid')}</Alert>
        <Link to="/login" className="mt-4 block text-center text-sm text-accent hover:underline">
          {t('auth.register.backToLogin')}
        </Link>
      </AuthLayout>
    )
  }

  if (!inviteCode && mode !== 'open') {
    return (
      <AuthLayout title={t('auth.register.title')}>
        <Alert tone="info">{mode === 'invite' ? t('auth.register.inviteRequired') : t('auth.register.closed')}</Alert>
        <Link to="/login" className="mt-4 block text-center text-sm text-accent hover:underline">
          {t('auth.register.backToLogin')}
        </Link>
      </AuthLayout>
    )
  }

  const validate = (): { text: string; field?: string } | null => {
    if (!USERNAME.test(username)) return { text: t('auth.register.usernameRule'), field: 'username' }
    if (password.length < minLength) return { text: t('auth.register.passwordRule', { count: minLength }), field: 'password' }
    if (password !== confirm) return { text: t('auth.register.mismatch'), field: 'confirm' }
    return null
  }

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    const invalid = validate()
    setError(invalid)
    if (invalid) return
    setBusy(true)
    try {
      const res = await register({
        username,
        password,
        email: email.trim() || undefined,
        display_name: displayName.trim() || undefined,
        invite_code: inviteCode || undefined,
        locale: (i18n.language === 'de' ? 'de' : 'en') as Locale,
      })
      if (res.status === 'pending_approval') {
        setPending(true)
        return
      }
      await useSession.getState().reloadUser()
      navigate('/', { replace: true })
    } catch (err) {
      if (isApiError(err)) setError({ text: errorText(err.code, { seconds: err.retryAfter ?? 60 }), field: err.field })
      else setError({ text: errorText('unknown') })
    } finally {
      setBusy(false)
    }
  }

  const subtitle = invite.data
    ? invite.data.creates_guest
      ? t('auth.register.inviteGuest', { server: invite.data.server_name })
      : t('auth.register.invite', { server: invite.data.server_name })
    : config.data?.requires_approval
      ? t('auth.register.approvalNote')
      : undefined

  const fieldError = (field: string) => (error?.field === field ? error.text : null)

  return (
    <AuthLayout title={t('auth.register.title')} subtitle={subtitle}>
      <form onSubmit={onSubmit} className="flex flex-col gap-4" noValidate>
        {error && !error.field && <Alert>{error.text}</Alert>}
        <TextField
          label={t('auth.register.username')}
          autoComplete="username"
          autoCapitalize="none"
          spellCheck={false}
          required
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          hint={t('auth.register.usernameRule')}
          error={fieldError('username')}
          autoFocus
        />
        <TextField
          label={t('auth.register.displayName')}
          autoComplete="nickname"
          value={displayName}
          maxLength={64}
          onChange={(e) => setDisplayName(e.target.value)}
          error={fieldError('display_name')}
        />
        <TextField
          label={t('auth.register.email')}
          type="email"
          autoComplete="email"
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          hint={t('auth.register.emailHint')}
          error={fieldError('email')}
        />
        <TextField
          label={t('auth.register.password')}
          type="password"
          autoComplete="new-password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          hint={t('auth.register.passwordRule', { count: minLength })}
          error={fieldError('password')}
        />
        <TextField
          label={t('auth.register.confirm')}
          type="password"
          autoComplete="new-password"
          required
          value={confirm}
          onChange={(e) => setConfirm(e.target.value)}
          error={fieldError('confirm')}
        />
        <Button type="submit" busy={busy} disabled={busy} block>
          {t('auth.register.submit')}
        </Button>
      </form>
      <p className="mt-5 text-center text-sm text-muted">
        {t('auth.register.haveAccount')}{' '}
        <Link to="/login" className="text-accent hover:underline">
          {t('auth.register.signIn')}
        </Link>
      </p>
    </AuthLayout>
  )
}

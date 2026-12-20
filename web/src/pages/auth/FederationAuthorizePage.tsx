// Consent page for signing in on another Helium server with an account of
// this one. The other server sends the browser here with its server id, a
// state and a nonce; agreeing issues a one-time code that the browser takes
// back to the other server (docs/api.md "Federation").

import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useLocation } from 'react-router'
import { authorize, getAuthorizeInfo } from '../../api/federation'
import { Icon } from '../../components/icons'
import { Alert, Avatar, Button, Spinner } from '../../components/ui'
import { clearFederationResume, rememberFederationResume } from '../../features/federation/resume'
import { hostOf } from '../../features/federation/servers'
import { apiErrorText } from '../../i18n'
import { beforeExternalNavigation } from '../../native'
import { displayName, useRealtime } from '../../stores/realtime'
import { useSession } from '../../stores/session'
import { AuthLayout } from './AuthLayout'
import { useAuthConfig } from './useAuthConfig'

const TOKEN_RE = /^[A-Za-z0-9_-]{16,64}$/
const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

function useAuthorizeParams() {
  const location = useLocation()
  const params = new URLSearchParams(location.search)
  const server = params.get('server') ?? ''
  const state = params.get('state') ?? ''
  const nonce = params.get('nonce') ?? ''
  const valid = UUID_RE.test(server) && TOKEN_RE.test(state) && TOKEN_RE.test(nonce)
  return { server, state, nonce, valid, path: location.pathname + location.search }
}

export function FederationAuthorizePage() {
  const status = useSession((s) => s.status)
  const enrollment = useSession((s) => s.mfaEnrollmentRequired)
  const { path } = useAuthorizeParams()

  if (status !== 'authenticated' || enrollment) {
    rememberFederationResume(path)
    if (status !== 'authenticated') return <Navigate to="/login" replace state={{ from: path }} />
    return <Navigate to="/setup-2fa" replace />
  }
  return <Consent />
}

function Consent() {
  const { t } = useTranslation()
  const config = useAuthConfig()
  const user = useSession((s) => s.user)
  const avatar = useRealtime((s) => (user ? s.users[user.id]?.avatar_url : null))
  const { server, state, nonce, valid } = useAuthorizeParams()
  const [busy, setBusy] = useState<'continue' | 'cancel' | null>(null)
  const [error, setError] = useState<string | null>(null)
  const info = useQuery({
    queryKey: ['federation', 'authorize', server, state],
    queryFn: () => getAuthorizeInfo(server, state),
    enabled: valid,
    retry: false,
    staleTime: Infinity,
  })

  // The page is shown: a remembered sign-in is done.
  useEffect(() => clearFederationResume(), [])

  const here = config.data?.server_name ?? 'Helium'
  const backHome = (
    <Link to="/" replace className="text-sm text-accent hover:underline">
      {t('federation.authorize.home', { name: here })}
    </Link>
  )

  if (!valid || info.isError) {
    return (
      <AuthLayout title={t('auth.login.title')}>
        <div className="flex flex-col items-start gap-4">
          <Alert>{valid ? apiErrorText(info.error) : t('federation.authorize.invalid')}</Alert>
          {backHome}
        </div>
      </AuthLayout>
    )
  }
  if (!info.data) {
    return (
      <AuthLayout title={t('auth.login.title')}>
        <div className="flex justify-center py-6 text-muted">
          <Spinner label={t('app.loading')} />
        </div>
      </AuthLayout>
    )
  }

  const peer = info.data.server
  const cancelUrl = info.data.cancel_url
  const blocked = !info.data.trusts_us
    ? t('federation.authorize.notTrusted', { name: peer.name })
    : !info.data.user_allowed
      ? t('federation.authorize.notAllowed')
      : null

  const onContinue = async () => {
    setBusy('continue')
    setError(null)
    try {
      const res = await authorize(server, state, nonce)
      await beforeExternalNavigation()
      window.location.assign(res.redirect)
    } catch (err) {
      setError(apiErrorText(err))
      setBusy(null)
    }
  }
  const onCancel = () => {
    setBusy('cancel')
    if (cancelUrl) void beforeExternalNavigation().then(() => window.location.assign(cancelUrl))
  }

  return (
    <AuthLayout title={t('federation.authorize.title', { name: peer.name })} subtitle={hostOf(peer.url)}>
      <div className="flex flex-col gap-5">
        <p className="text-sm">{t('federation.authorize.text', { name: peer.name })}</p>
        {user && (
          <div className="flex items-center gap-3 rounded-lg border border-border bg-surface-2 px-3 py-2.5">
            <Avatar name={displayName(user)} url={avatar} size={36} />
            <div className="min-w-0">
              <p className="text-xs text-muted">{t('federation.authorize.signedInAs')}</p>
              <p className="truncate font-medium">
                {displayName(user)} <span className="font-normal text-muted">@{user.username}</span>
              </p>
            </div>
          </div>
        )}
        {blocked ? (
          <Alert tone="warning">{blocked}</Alert>
        ) : (
          <p className="flex gap-2 text-xs text-muted">
            <Icon name="shieldCheck" size={16} className="shrink-0 text-success" />
            <span>{t('federation.authorize.shares', { name: peer.name })}</span>
          </p>
        )}
        {error && <Alert>{error}</Alert>}
        <div className="flex flex-col gap-2">
          {!blocked && (
            <Button block busy={busy === 'continue'} disabled={busy !== null} onClick={() => void onContinue()} data-autofocus>
              {t('federation.authorize.continue', { name: peer.name })}
            </Button>
          )}
          {cancelUrl ? (
            <Button block variant="ghost" busy={busy === 'cancel'} disabled={busy !== null} onClick={onCancel}>
              {t('federation.authorize.cancel')}
            </Button>
          ) : (
            <div className="text-center">{backHome}</div>
          )}
        </div>
      </div>
    </AuthLayout>
  )
}

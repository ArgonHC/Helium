import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate } from 'react-router'
import { login, loginWithPasskey, startOidc, verifyMfa, verifyMfaPasskey } from '../../api/auth'
import { startFederatedLogin } from '../../api/federation'
import { isApiError } from '../../api/errors'
import type { LoginResponse, MfaMethod } from '../../api/types'
import { passkeysSupported } from '../../api/webauthn'
import { Icon } from '../../components/icons'
import { Alert, Button, TextField } from '../../components/ui'
import { errorText } from '../../i18n'
import { useSession } from '../../stores/session'
import { AuthLayout } from './AuthLayout'
import { useAuthConfig } from './useAuthConfig'

interface MfaStep {
  challenge: string
  methods: MfaMethod[]
}

function describeError(err: unknown): string {
  if (err instanceof DOMException && (err.name === 'NotAllowedError' || err.name === 'AbortError')) {
    return errorText('passkey_cancelled')
  }
  if (isApiError(err)) return errorText(err.code, { seconds: err.retryAfter ?? 60 })
  return errorText('unknown')
}

/** Parses the fragment an OIDC sign-in returns with (#mfa=…, #error=…). */
function parseFragment(hash: string): { mfa?: MfaStep; error?: string } {
  const params = new URLSearchParams(hash.replace(/^#/, ''))
  const challenge = params.get('mfa')
  if (challenge) {
    const methods = (params.get('methods') ?? 'totp')
      .split(',')
      .filter((m): m is MfaMethod => m === 'totp' || m === 'passkey' || m === 'recovery_code')
    if (!methods.includes('recovery_code') && methods.includes('totp')) methods.push('recovery_code')
    return { mfa: { challenge, methods } }
  }
  const error = params.get('error')
  return error ? { error } : {}
}

export function LoginPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const location = useLocation()
  const config = useAuthConfig()
  const endedReason = useSession((s) => s.endedReason)
  const [initial] = useState(() => parseFragment(location.hash))
  const [mfa, setMfa] = useState<MfaStep | null>(initial.mfa ?? null)
  const [error, setError] = useState<string | null>(initial.error ? errorText(initial.error) : null)
  const [busy, setBusy] = useState<'password' | 'passkey' | null>(null)
  const [loginName, setLoginName] = useState('')
  const [password, setPassword] = useState('')

  useEffect(() => {
    if (location.hash) history.replaceState(null, '', location.pathname + location.search)
  }, [location.hash, location.pathname, location.search])

  const from = (location.state as { from?: string } | null)?.from ?? '/'

  const finish = async () => {
    await useSession.getState().reloadUser()
    navigate(from, { replace: true })
  }

  const handleResult = async (res: LoginResponse) => {
    if (res.status === 'mfa_required') {
      setMfa({ challenge: res.challenge, methods: res.methods })
      return
    }
    await finish()
  }

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    setBusy('password')
    try {
      await handleResult(await login(loginName.trim(), password))
    } catch (err) {
      setError(describeError(err))
    } finally {
      setBusy(null)
    }
  }

  const onPasskey = async () => {
    setError(null)
    setBusy('passkey')
    try {
      await handleResult(await loginWithPasskey())
    } catch (err) {
      setError(describeError(err))
    } finally {
      setBusy(null)
    }
  }

  if (mfa) {
    return (
      <AuthLayout title={t('auth.mfa.title')} subtitle={t('auth.mfa.subtitle')}>
        <MfaChallenge
          step={mfa}
          onDone={finish}
          onCancel={() => {
            setMfa(null)
            setPassword('')
          }}
        />
      </AuthLayout>
    )
  }

  const registration = config.data?.registration_mode
  const showPasskey = config.data?.passkeys_enabled && passkeysSupported()
  const federated = config.data?.federation ?? []
  return (
    <AuthLayout title={t('auth.login.title')}>
      <form onSubmit={onSubmit} className="flex flex-col gap-4" noValidate>
        {endedReason && !error && <Alert tone="warning">{errorText(endedReason)}</Alert>}
        {error && <Alert>{error}</Alert>}
        <TextField
          label={t('auth.login.loginName')}
          autoComplete="username webauthn"
          autoCapitalize="none"
          spellCheck={false}
          required
          value={loginName}
          onChange={(e) => setLoginName(e.target.value)}
          autoFocus
        />
        <TextField
          label={t('auth.login.password')}
          type="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        <Button type="submit" busy={busy === 'password'} disabled={!!busy || !loginName || !password} block>
          {t('auth.login.submit')}
        </Button>
      </form>
      {(showPasskey || config.data?.oidc || federated.length > 0) && (
        <div className="mt-4 flex flex-col gap-2">
          <div className="my-1 flex items-center gap-3 text-xs text-faint">
            <span className="h-px flex-1 bg-border" />
            {t('auth.login.or')}
            <span className="h-px flex-1 bg-border" />
          </div>
          {showPasskey && (
            <Button variant="secondary" block busy={busy === 'passkey'} disabled={!!busy} onClick={onPasskey}>
              {t('auth.login.passkey')}
            </Button>
          )}
          {config.data?.oidc && (
            <Button variant="secondary" block disabled={!!busy} onClick={() => void startOidc()}>
              {t('auth.login.oidc', { name: config.data.oidc.name })}
            </Button>
          )}
          {federated.map((s) => (
            <Button key={s.id} variant="secondary" block disabled={!!busy} onClick={() => void startFederatedLogin(s.id)} title={s.url}>
              <Icon name="globe" size={16} />
              {t('auth.login.federated', { name: s.name })}
            </Button>
          ))}
        </div>
      )}
      {(registration === 'open' || registration === 'invite') && (
        <p className="mt-5 text-center text-sm text-muted">
          {registration === 'open' ? (
            <>
              {t('auth.login.noAccount')}{' '}
              <Link to="/register" className="text-accent hover:underline">
                {t('auth.login.register')}
              </Link>
            </>
          ) : (
            t('auth.login.inviteOnly')
          )}
        </p>
      )}
    </AuthLayout>
  )
}

function MfaChallenge({ step, onDone, onCancel }: { step: MfaStep; onDone: () => Promise<void>; onCancel: () => void }) {
  const { t } = useTranslation()
  const hasTotp = step.methods.includes('totp')
  const hasPasskey = step.methods.includes('passkey') && passkeysSupported()
  const [method, setMethod] = useState<'totp' | 'recovery_code'>(hasTotp ? 'totp' : 'recovery_code')
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const autoPasskey = useRef(false)

  const runPasskey = async () => {
    setError(null)
    setBusy(true)
    try {
      await verifyMfaPasskey(step.challenge)
      await onDone()
    } catch (err) {
      setError(describeError(err))
    } finally {
      setBusy(false)
    }
  }

  // With only a passkey available, start the ceremony right away.
  useEffect(() => {
    if (!hasTotp && hasPasskey && !autoPasskey.current) {
      autoPasskey.current = true
      void runPasskey()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    setBusy(true)
    try {
      const normalized = method === 'totp' ? code.replace(/\s+/g, '') : code.trim().toUpperCase()
      await verifyMfa(step.challenge, method, normalized)
      await onDone()
    } catch (err) {
      setError(describeError(err))
      if (isApiError(err, 'mfa_challenge_expired')) onCancel()
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-col gap-4">
      {error && <Alert>{error}</Alert>}
      {(hasTotp || step.methods.includes('recovery_code')) && (
        <form onSubmit={onSubmit} className="flex flex-col gap-4" noValidate>
          {method === 'totp' ? (
            <TextField
              key="totp"
              label={t('auth.mfa.code')}
              inputMode="numeric"
              autoComplete="one-time-code"
              pattern="[0-9 ]*"
              maxLength={8}
              value={code}
              onChange={(e) => setCode(e.target.value)}
              autoFocus
            />
          ) : (
            <TextField
              key="recovery"
              label={t('auth.mfa.recoveryCode')}
              autoComplete="off"
              autoCapitalize="characters"
              spellCheck={false}
              placeholder="XXXXX-XXXXX"
              maxLength={11}
              value={code}
              onChange={(e) => setCode(e.target.value)}
              autoFocus
            />
          )}
          <Button type="submit" busy={busy} disabled={busy || code.trim().length < 6} block>
            {t('auth.mfa.verify')}
          </Button>
          {hasTotp && (
            <button
              type="button"
              className="text-xs text-accent hover:underline"
              onClick={() => {
                setMethod(method === 'totp' ? 'recovery_code' : 'totp')
                setCode('')
              }}
            >
              {method === 'totp' ? t('auth.mfa.useRecovery') : t('auth.mfa.useTotp')}
            </button>
          )}
        </form>
      )}
      {hasPasskey && (
        <Button variant="secondary" block busy={busy} disabled={busy} onClick={runPasskey}>
          {t('auth.mfa.passkey')}
        </Button>
      )}
      <Button variant="ghost" block onClick={onCancel} disabled={busy}>
        {t('auth.mfa.cancel')}
      </Button>
    </div>
  )
}

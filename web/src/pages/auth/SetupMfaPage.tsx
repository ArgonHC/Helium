import { useMutation, useQuery } from '@tanstack/react-query'
import QRCode from 'qrcode'
import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { isApiError } from '../../api/errors'
import { addPasskey, enableTotp, setupTotp } from '../../api/me'
import type { Reauth } from '../../api/types'
import { passkeysSupported } from '../../api/webauthn'
import { Alert, Button, Spinner, TextField } from '../../components/ui'
import { errorText } from '../../i18n'
import { useSession } from '../../stores/session'
import { AuthLayout } from './AuthLayout'
import { useAuthConfig } from './useAuthConfig'

type Method = 'choose' | 'totp' | 'passkey'

function describe(err: unknown): string {
  if (err instanceof DOMException && (err.name === 'NotAllowedError' || err.name === 'AbortError')) {
    return errorText('passkey_cancelled')
  }
  return errorText(isApiError(err) ? err.code : 'unknown')
}

/**
 * Two-factor enrollment, shown when the server requires a second factor
 * before the account can be used (administrators by default).
 */
export function SetupMfaPage() {
  const { t } = useTranslation()
  const user = useSession((s) => s.user)
  const config = useAuthConfig()
  const [method, setMethod] = useState<Method>('choose')
  const [codes, setCodes] = useState<string[] | null>(null)
  const canPasskey = (config.data?.passkeys_enabled ?? false) && passkeysSupported()

  const finish = () => {
    void useSession.getState().reloadUser()
  }

  if (codes) {
    return (
      <AuthLayout title={t('auth.setup.codesTitle')} subtitle={t('auth.setup.codesSubtitle')}>
        <RecoveryCodes codes={codes} onDone={finish} />
      </AuthLayout>
    )
  }

  return (
    <AuthLayout title={t('auth.setup.title')} subtitle={t('auth.setup.subtitle')}>
      {method === 'choose' && (
        <div className="flex flex-col gap-3">
          <Button block onClick={() => setMethod('totp')}>
            {t('auth.setup.useTotp')}
          </Button>
          {canPasskey && (
            <Button variant="secondary" block onClick={() => setMethod('passkey')}>
              {t('auth.setup.usePasskey')}
            </Button>
          )}
        </div>
      )}
      {method === 'totp' && (
        <TotpSetup hasPassword={user?.has_password ?? true} onEnabled={setCodes} onBack={() => setMethod('choose')} />
      )}
      {method === 'passkey' && (
        <PasskeySetup hasPassword={user?.has_password ?? true} onDone={finish} onBack={() => setMethod('choose')} />
      )}
      <Button variant="ghost" block className="mt-4" onClick={() => void useSession.getState().signOut()}>
        {t('auth.setup.signOut')}
      </Button>
    </AuthLayout>
  )
}

function TotpSetup({ hasPassword, onEnabled, onBack }: { hasPassword: boolean; onEnabled: (codes: string[]) => void; onBack: () => void }) {
  const { t } = useTranslation()
  const setup = useQuery({ queryKey: ['totp-setup'], queryFn: setupTotp, staleTime: Infinity, gcTime: 0, retry: false })
  const [qr, setQr] = useState<string | null>(null)
  const [code, setCode] = useState('')
  const [password, setPassword] = useState('')
  const enable = useMutation({
    mutationFn: () => {
      const reauth: Reauth = hasPassword ? { password } : {}
      return enableTotp(code.replace(/\s+/g, ''), reauth)
    },
    onSuccess: (res) => onEnabled(res.recovery_codes),
  })

  useEffect(() => {
    if (!setup.data) return
    let cancelled = false
    QRCode.toString(setup.data.otpauth_uri, { type: 'svg', margin: 1, errorCorrectionLevel: 'M', color: { dark: '#000000', light: '#ffffff' } })
      .then((svg) => {
        if (!cancelled) setQr(`data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`)
      })
      .catch((err: unknown) => console.error('QR code rendering failed', err))
    return () => {
      cancelled = true
    }
  }, [setup.data])

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    enable.mutate()
  }

  if (setup.isLoading) {
    return (
      <div className="flex justify-center py-6">
        <Spinner label={t('app.loading')} />
      </div>
    )
  }
  if (setup.isError || !setup.data) {
    return <Alert>{describe(setup.error)}</Alert>
  }
  const secret = setup.data.secret.replace(/(.{4})/g, '$1 ').trim()
  return (
    <form onSubmit={onSubmit} className="flex flex-col gap-4" noValidate>
      <p className="text-sm text-muted">{t('auth.setup.totpScan')}</p>
      <div className="flex justify-center">
        {qr ? (
          <img src={qr} alt={t('auth.setup.qrAlt')} width={192} height={192} className="rounded-lg bg-white p-2" />
        ) : (
          <Spinner />
        )}
      </div>
      <details className="text-sm text-muted">
        <summary className="cursor-pointer">{t('auth.setup.manual')}</summary>
        <code className="mt-2 block select-all break-all rounded bg-surface-2 px-2 py-1 font-mono text-xs text-text">{secret}</code>
      </details>
      {enable.isError && <Alert>{describe(enable.error)}</Alert>}
      <TextField
        label={t('auth.mfa.code')}
        inputMode="numeric"
        autoComplete="one-time-code"
        maxLength={8}
        value={code}
        onChange={(e) => setCode(e.target.value)}
      />
      {hasPassword && (
        <TextField
          label={t('auth.setup.confirmPassword')}
          type="password"
          autoComplete="current-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
      )}
      <Button type="submit" block busy={enable.isPending} disabled={enable.isPending || code.trim().length < 6 || (hasPassword && !password)}>
        {t('auth.setup.enable')}
      </Button>
      <Button variant="ghost" block onClick={onBack} disabled={enable.isPending}>
        {t('auth.setup.back')}
      </Button>
    </form>
  )
}

function PasskeySetup({ hasPassword, onDone, onBack }: { hasPassword: boolean; onDone: () => void; onBack: () => void }) {
  const { t } = useTranslation()
  const [password, setPassword] = useState('')
  const [name, setName] = useState('')
  const add = useMutation({
    mutationFn: () => addPasskey(hasPassword ? { password } : {}, name.trim() || undefined),
    onSuccess: onDone,
  })
  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    add.mutate()
  }
  return (
    <form onSubmit={onSubmit} className="flex flex-col gap-4" noValidate>
      <p className="text-sm text-muted">{t('auth.setup.passkeyInfo')}</p>
      {add.isError && <Alert>{describe(add.error)}</Alert>}
      <TextField label={t('auth.setup.passkeyName')} value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
      {hasPassword && (
        <TextField
          label={t('auth.setup.confirmPassword')}
          type="password"
          autoComplete="current-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
      )}
      <Button type="submit" block busy={add.isPending} disabled={add.isPending || (hasPassword && !password)}>
        {t('auth.setup.createPasskey')}
      </Button>
      <Button variant="ghost" block onClick={onBack} disabled={add.isPending}>
        {t('auth.setup.back')}
      </Button>
    </form>
  )
}

export function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const { t } = useTranslation()
  const [confirmed, setConfirmed] = useState(false)
  const [copied, setCopied] = useState(false)
  const text = codes.join('\n') + '\n'

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }

  const download = () => {
    const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
    const a = document.createElement('a')
    a.href = url
    a.download = 'helium-recovery-codes.txt'
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }

  return (
    <div className="flex flex-col gap-4">
      <Alert tone="warning">{t('auth.setup.codesWarning')}</Alert>
      <ol className="grid grid-cols-2 gap-2 rounded-lg bg-surface-2 p-3 font-mono text-sm" aria-label={t('auth.setup.codesTitle')}>
        {codes.map((c) => (
          <li key={c} className="select-all text-center">
            {c}
          </li>
        ))}
      </ol>
      <div className="flex gap-2">
        <Button variant="secondary" className="flex-1" onClick={copy}>
          {copied ? t('auth.setup.copied') : t('auth.setup.copy')}
        </Button>
        <Button variant="secondary" className="flex-1" onClick={download}>
          {t('auth.setup.download')}
        </Button>
      </div>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} />
        {t('auth.setup.codesSaved')}
      </label>
      <Button block disabled={!confirmed} onClick={onDone}>
        {t('auth.setup.continue')}
      </Button>
    </div>
  )
}

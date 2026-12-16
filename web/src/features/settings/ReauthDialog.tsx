// Confirms a sensitive change with the password, or the authenticator code
// for accounts without a password (docs/api.md, "reauth").

import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { Reauth } from '../../api/types'
import { Dialog } from '../../components/Dialog'
import { Alert, Button, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { useSession } from '../../stores/session'

export interface ReauthDialogProps {
  title: string
  description?: ReactNode
  confirmLabel: string
  tone?: 'primary' | 'danger'
  onConfirm: (reauth: Reauth) => Promise<void>
  onClose: () => void
  children?: ReactNode
}

export function ReauthDialog({ title, description, confirmLabel, tone = 'primary', onConfirm, onClose, children }: ReauthDialogProps) {
  const { t } = useTranslation()
  const user = useSession((s) => s.user)
  const [secret, setSecret] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const mode = user?.has_password ? 'password' : user?.totp_enabled ? 'code' : 'session'

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await onConfirm(mode === 'password' ? { password: secret } : mode === 'code' ? { code: secret.replace(/\s+/g, '') } : {})
      onClose()
    } catch (err) {
      setError(apiErrorText(err))
      setBusy(false)
    }
  }

  return (
    <Dialog title={title} description={description} onClose={onClose} size="sm">
      <form onSubmit={submit} className="flex flex-col gap-4">
        {children}
        {mode === 'password' && (
          <TextField label={t('settings.reauth.password')} type="password" autoComplete="current-password" value={secret} onChange={(e) => setSecret(e.target.value)} data-autofocus />
        )}
        {mode === 'code' && (
          <TextField
            label={t('settings.reauth.code')}
            inputMode="numeric"
            autoComplete="one-time-code"
            maxLength={8}
            value={secret}
            onChange={(e) => setSecret(e.target.value)}
            data-autofocus
          />
        )}
        {mode === 'session' && <p className="text-sm text-muted">{t('settings.reauth.session')}</p>}
        {error && <Alert>{error}</Alert>}
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" variant={tone} busy={busy} disabled={mode !== 'session' && !secret}>
            {confirmLabel}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

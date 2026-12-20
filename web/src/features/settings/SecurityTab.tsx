// Security settings: two-factor authentication, recovery codes, passkeys,
// linked single sign-on identities and active sessions.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import type { SessionInfo } from '../../api/admin'
import {
  deletePasskey,
  disableTotp,
  getMfaStatus,
  linkIdentity,
  listIdentities,
  listPasskeys,
  listSessions,
  regenerateRecoveryCodes,
  renamePasskey,
  revokeOtherSessions,
  revokeSession,
  unlinkIdentity,
  type Passkey,
} from '../../api/me'
import { passkeysSupported } from '../../api/webauthn'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Section } from '../../components/form'
import { Icon } from '../../components/icons'
import { Alert, Button, EmptyState, IconButton, Spinner, Tag, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { describeUserAgent, formatDateTime, sessionMethodKey } from '../../lib/format'
import { beforeExternalNavigation } from '../../native'
import { useSession } from '../../stores/session'
import { toast } from '../../stores/toasts'
import { useAuthConfig } from '../../pages/auth/useAuthConfig'
import { PasskeySetup, RecoveryCodes, TotpSetup } from './MfaSetup'
import { ReauthDialog } from './ReauthDialog'

export function SecurityTab() {
  return (
    <>
      <TwoFactorSection />
      <PasskeysSection />
      <IdentitiesSection />
      <SessionsSection />
    </>
  )
}

function Loading() {
  const { t } = useTranslation()
  return (
    <div className="flex justify-center py-4">
      <Spinner label={t('app.loading')} />
    </div>
  )
}

function TwoFactorSection() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const user = useSession((s) => s.user)
  const status = useQuery({ queryKey: ['mfa-status'], queryFn: getMfaStatus })
  const [dialog, setDialog] = useState<'setup' | 'disable' | 'regenerate' | null>(null)
  const [codes, setCodes] = useState<string[] | null>(null)

  const refresh = async () => {
    await qc.invalidateQueries({ queryKey: ['mfa-status'] })
    await useSession.getState().reloadUser()
  }

  const enabled = status.data?.totp_enabled ?? user?.totp_enabled ?? false
  return (
    <Section
      title={t('settings.security.totp')}
      description={t('settings.security.totpHint')}
      actions={enabled ? <Tag tone="success">{t('settings.security.enabled')}</Tag> : <Tag>{t('settings.security.disabled')}</Tag>}
    >
      {status.isLoading && <Loading />}
      {status.isError && <Alert>{apiErrorText(status.error)}</Alert>}
      {status.data && (
        <>
          {status.data.required && <Alert tone="info">{t('settings.security.mfaRequired')}</Alert>}
          {enabled && (
            <p className="text-sm text-muted">{t('settings.security.recoveryRemaining', { count: status.data.recovery_codes_remaining })}</p>
          )}
          <div className="flex flex-wrap gap-2">
            {!enabled && <Button onClick={() => setDialog('setup')}>{t('settings.security.setupTotp')}</Button>}
            {enabled && (
              <Button variant="secondary" onClick={() => setDialog('regenerate')}>
                {t('settings.security.regenerateCodes')}
              </Button>
            )}
            {enabled && (
              <Button variant="ghost" className="text-danger" onClick={() => setDialog('disable')}>
                {t('settings.security.disableTotp')}
              </Button>
            )}
          </div>
        </>
      )}

      {dialog === 'setup' && (
        <Dialog title={codes ? t('auth.setup.codesTitle') : t('settings.security.setupTotp')} onClose={() => setDialog(null)} dismissible={!codes}>
          {codes ? (
            <RecoveryCodes
              codes={codes}
              onDone={() => {
                setCodes(null)
                setDialog(null)
                void refresh()
              }}
            />
          ) : (
            <TotpSetup hasPassword={user?.has_password ?? true} onEnabled={setCodes} onBack={() => setDialog(null)} />
          )}
        </Dialog>
      )}
      {dialog === 'disable' && (
        <ReauthDialog
          title={t('settings.security.disableTotp')}
          description={t('settings.security.disableTotpText')}
          confirmLabel={t('settings.security.disableTotp')}
          tone="danger"
          onClose={() => setDialog(null)}
          onConfirm={async (reauth) => {
            await disableTotp(reauth)
            toast('settings.security.totpDisabled', 'success')
            await refresh()
          }}
        />
      )}
      {dialog === 'regenerate' && (
        <ReauthDialog
          title={t('settings.security.regenerateCodes')}
          description={t('settings.security.regenerateText')}
          confirmLabel={t('settings.security.regenerate')}
          onClose={() => setDialog(null)}
          onConfirm={async (reauth) => {
            const fresh = await regenerateRecoveryCodes(reauth)
            setCodes(fresh)
            await qc.invalidateQueries({ queryKey: ['mfa-status'] })
          }}
        />
      )}
      {codes && dialog !== 'setup' && (
        <Dialog title={t('auth.setup.codesTitle')} onClose={() => setCodes(null)} dismissible={false}>
          <RecoveryCodes codes={codes} onDone={() => setCodes(null)} />
        </Dialog>
      )}
    </Section>
  )
}

function PasskeysSection() {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const user = useSession((s) => s.user)
  const config = useAuthConfig()
  const passkeys = useQuery({ queryKey: ['passkeys'], queryFn: listPasskeys })
  const [adding, setAdding] = useState(false)
  const [renaming, setRenaming] = useState<Passkey | null>(null)
  const [removing, setRemoving] = useState<Passkey | null>(null)
  const available = (config.data?.passkeys_enabled ?? false) && passkeysSupported()

  const refresh = async () => {
    await qc.invalidateQueries({ queryKey: ['passkeys'] })
    await qc.invalidateQueries({ queryKey: ['mfa-status'] })
  }

  return (
    <Section
      title={t('settings.security.passkeys')}
      description={t('settings.security.passkeysHint')}
      actions={
        available ? (
          <Button variant="secondary" onClick={() => setAdding(true)}>
            <Icon name="plus" size={16} />
            {t('settings.security.addPasskey')}
          </Button>
        ) : undefined
      }
    >
      {!available && <p className="text-sm text-muted">{t('settings.security.passkeysUnavailable')}</p>}
      {passkeys.isLoading && <Loading />}
      {passkeys.isError && <Alert>{apiErrorText(passkeys.error)}</Alert>}
      {passkeys.data && passkeys.data.length === 0 && <EmptyState icon="key" title={t('settings.security.noPasskeys')} />}
      {passkeys.data && passkeys.data.length > 0 && (
        <ul className="divide-y divide-border rounded-md border border-border">
          {passkeys.data.map((pk) => (
            <li key={pk.id} className="flex flex-wrap items-center gap-3 px-3 py-2">
              <Icon name="key" size={18} className="text-muted" />
              <div className="min-w-0 flex-1">
                <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                  {pk.name}
                  {pk.backup_state && <Tag tone="accent">{t('settings.security.synced')}</Tag>}
                  {pk.clone_warning && <Tag tone="danger">{t('settings.security.cloneWarning')}</Tag>}
                </p>
                <p className="text-xs text-muted">
                  {t('settings.security.passkeyUsage', {
                    created: formatDateTime(pk.created_at, i18n.language),
                    used: pk.last_used_at ? formatDateTime(pk.last_used_at, i18n.language) : t('settings.security.never'),
                  })}
                </p>
              </div>
              <IconButton icon="edit" size="sm" label={t('settings.security.renamePasskey', { name: pk.name })} onClick={() => setRenaming(pk)} />
              <IconButton icon="trash" size="sm" tone="danger" label={t('settings.security.deletePasskey', { name: pk.name })} onClick={() => setRemoving(pk)} />
            </li>
          ))}
        </ul>
      )}

      {adding && (
        <Dialog title={t('settings.security.addPasskey')} onClose={() => setAdding(false)}>
          <PasskeySetup
            hasPassword={user?.has_password ?? true}
            onBack={() => setAdding(false)}
            onDone={() => {
              setAdding(false)
              toast('settings.security.passkeyAdded', 'success')
              void refresh()
            }}
          />
        </Dialog>
      )}
      {renaming && <RenamePasskeyDialog passkey={renaming} onClose={() => setRenaming(null)} onDone={() => void refresh()} />}
      {removing && (
        <ReauthDialog
          title={t('settings.security.deletePasskey', { name: removing.name })}
          description={t('settings.security.deletePasskeyText')}
          confirmLabel={t('ui.delete')}
          tone="danger"
          onClose={() => setRemoving(null)}
          onConfirm={async (reauth) => {
            await deletePasskey(removing.id, reauth)
            toast('settings.security.passkeyDeleted', 'success')
            await refresh()
          }}
        />
      )}
    </Section>
  )
}

function RenamePasskeyDialog({ passkey, onClose, onDone }: { passkey: Passkey; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const [name, setName] = useState(passkey.name)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await renamePasskey(passkey.id, name.trim())
      onDone()
      onClose()
    } catch (err) {
      setError(apiErrorText(err))
      setBusy(false)
    }
  }
  return (
    <Dialog title={t('settings.security.renamePasskey', { name: passkey.name })} onClose={onClose} size="sm">
      <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        <TextField label={t('settings.security.passkeyName')} value={name} maxLength={64} onChange={(e) => setName(e.target.value)} data-autofocus />
        {error && <Alert>{error}</Alert>}
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" busy={busy} disabled={!name.trim()}>
            {t('ui.save')}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

function IdentitiesSection() {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const config = useAuthConfig()
  const oidc = config.data?.oidc ?? null
  const identities = useQuery({ queryKey: ['identities'], queryFn: listIdentities, enabled: oidc !== null })
  const [linking, setLinking] = useState(false)
  const [unlinking, setUnlinking] = useState<string | null>(null)
  if (!oidc) return null
  return (
    <Section
      title={t('settings.security.identities')}
      description={t('settings.security.identitiesHint', { name: oidc.name })}
      actions={
        <Button variant="secondary" onClick={() => setLinking(true)}>
          {t('settings.security.link', { name: oidc.name })}
        </Button>
      }
    >
      {identities.isLoading && <Loading />}
      {identities.isError && <Alert>{apiErrorText(identities.error)}</Alert>}
      {identities.data && identities.data.length === 0 && <p className="text-sm text-muted">{t('settings.security.noIdentities')}</p>}
      {identities.data && identities.data.length > 0 && (
        <ul className="divide-y divide-border rounded-md border border-border">
          {identities.data.map((id) => (
            <li key={id.id} className="flex items-center gap-3 px-3 py-2">
              <Icon name="globe" size={18} className="text-muted" />
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium">{id.email ?? oidc.name}</p>
                <p className="text-xs text-muted">
                  {t('settings.security.identityUsage', {
                    created: formatDateTime(id.created_at, i18n.language),
                    used: id.last_login_at ? formatDateTime(id.last_login_at, i18n.language) : t('settings.security.never'),
                  })}
                </p>
              </div>
              <Button variant="ghost" className="text-danger" onClick={() => setUnlinking(id.id)}>
                {t('settings.security.unlink')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {linking && (
        <ReauthDialog
          title={t('settings.security.link', { name: oidc.name })}
          description={t('settings.security.linkText', { name: oidc.name })}
          confirmLabel={t('settings.security.continueTo', { name: oidc.name })}
          onClose={() => setLinking(false)}
          onConfirm={async (reauth) => {
            const url = await linkIdentity(reauth)
            await beforeExternalNavigation()
            window.location.assign(url)
          }}
        />
      )}
      {unlinking && (
        <ReauthDialog
          title={t('settings.security.unlink')}
          description={t('settings.security.unlinkText', { name: oidc.name })}
          confirmLabel={t('settings.security.unlink')}
          tone="danger"
          onClose={() => setUnlinking(null)}
          onConfirm={async (reauth) => {
            await unlinkIdentity(unlinking, reauth)
            toast('settings.security.unlinked', 'success')
            await qc.invalidateQueries({ queryKey: ['identities'] })
          }}
        />
      )}
    </Section>
  )
}

function SessionsSection() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const sessions = useQuery({ queryKey: ['sessions'], queryFn: listSessions })
  const [revokeOthers, setRevokeOthers] = useState(false)
  const others = (sessions.data ?? []).filter((s) => !s.current).length
  return (
    <Section
      title={t('settings.security.sessions')}
      description={t('settings.security.sessionsHint')}
      actions={
        others > 0 ? (
          <Button variant="secondary" onClick={() => setRevokeOthers(true)}>
            {t('settings.security.revokeOthers')}
          </Button>
        ) : undefined
      }
    >
      {sessions.isLoading && <Loading />}
      {sessions.isError && <Alert>{apiErrorText(sessions.error)}</Alert>}
      {sessions.data && (
        <ul className="divide-y divide-border rounded-md border border-border">
          {sessions.data.map((s) => (
            <SessionRow key={s.id} session={s} onRevoked={() => void qc.invalidateQueries({ queryKey: ['sessions'] })} />
          ))}
        </ul>
      )}
      {revokeOthers && (
        <ConfirmDialog
          title={t('settings.security.revokeOthers')}
          message={t('settings.security.revokeOthersText', { count: others })}
          confirmLabel={t('settings.security.revokeOthers')}
          onClose={() => setRevokeOthers(false)}
          onConfirm={async () => {
            const res = await revokeOtherSessions()
            toast('settings.security.revokedCount', 'success', { count: res.revoked })
            await qc.invalidateQueries({ queryKey: ['sessions'] })
          }}
        />
      )}
    </Section>
  )
}

function SessionRow({ session, onRevoked }: { session: SessionInfo; onRevoked: () => void }) {
  const { t, i18n } = useTranslation()
  const [busy, setBusy] = useState(false)
  const revoke = async () => {
    setBusy(true)
    try {
      await revokeSession(session.id)
      toast('settings.security.sessionRevoked', 'success')
      onRevoked()
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
      setBusy(false)
    }
  }
  return (
    <li className="flex flex-wrap items-center gap-3 px-3 py-2">
      <Icon name="screen" size={18} className="text-muted" />
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
          {session.device_label || describeUserAgent(session.user_agent)}
          {session.current && <Tag tone="success">{t('settings.security.thisDevice')}</Tag>}
          <Tag>{t(sessionMethodKey(session.auth_method))}</Tag>
        </p>
        <p className="text-xs text-muted">
          {t('settings.security.sessionDetails', {
            ip: session.ip_address ?? '–',
            seen: formatDateTime(session.last_seen_at, i18n.language),
            expires: formatDateTime(session.expires_at, i18n.language),
          })}
        </p>
      </div>
      {!session.current && (
        <Button variant="ghost" busy={busy} onClick={() => void revoke()}>
          {t('settings.security.revoke')}
        </Button>
      )}
    </li>
  )
}

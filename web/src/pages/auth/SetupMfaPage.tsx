import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { passkeysSupported } from '../../api/webauthn'
import { Button } from '../../components/ui'
import { PasskeySetup, RecoveryCodes, TotpSetup } from '../../features/settings/MfaSetup'
import { useSession } from '../../stores/session'
import { AuthLayout } from './AuthLayout'
import { useAuthConfig } from './useAuthConfig'

type Method = 'choose' | 'totp' | 'passkey'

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

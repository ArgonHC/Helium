// Push credentials for the mobile apps: a Firebase service account (Android,
// FCM) and an APNs authentication key (iOS). Secrets are write-only; the
// page shows only their identifiers.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ChangeEvent, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { isApiError } from '../../api/errors'
import { getPushAdmin, sendTestPush, updatePushAdmin, type PushAdminInput, type PushAdminView } from '../../api/nativePush'
import { ConfirmDialog } from '../../components/Dialog'
import { Section, TextArea } from '../../components/form'
import { Alert, Button, Spinner, Tag, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { toast } from '../../stores/toasts'

const PUSH_KEY = ['admin', 'push']
const DEFAULT_BUNDLE_ID = 'io.github.argonhc.helium'
const MAX_FILE_BYTES = 64 * 1024

type FieldError = { field?: string; text: string } | null

/** Reads a small text file chosen in a file input into a text area. */
function useFileText(setText: (text: string) => void) {
  return async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    if (file.size > MAX_FILE_BYTES) {
      toast('admin.push.fileTooLarge', 'error')
      return
    }
    setText((await file.text()).trim())
  }
}

function FilePicker({ label, accept, onChange }: { label: string; accept: string; onChange: (e: ChangeEvent<HTMLInputElement>) => void }) {
  return (
    <label className="inline-flex w-fit cursor-pointer items-center rounded-md border border-border bg-surface-2 px-3 py-1.5 text-sm hover:bg-surface-3 focus-within:outline-2 focus-within:outline-accent">
      {label}
      <input type="file" accept={accept} className="sr-only" onChange={onChange} />
    </label>
  )
}

export function MobilePushSection() {
  const { t } = useTranslation()
  const query = useQuery({ queryKey: PUSH_KEY, queryFn: getPushAdmin })
  const [testing, setTesting] = useState(false)
  const [testErrors, setTestErrors] = useState<string[]>([])

  const test = async () => {
    setTesting(true)
    setTestErrors([])
    try {
      const res = await sendTestPush()
      if (res.devices === 0) toast('admin.push.testNoDevices', 'warning')
      else toast('admin.push.testSent', res.sent === res.devices ? 'success' : 'warning', { sent: res.sent, devices: res.devices })
      setTestErrors(res.errors)
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setTesting(false)
    }
  }

  const data = query.data
  const devices = data ? (data.devices.android ?? 0) + (data.devices.ios ?? 0) : 0
  return (
    <Section
      title={t('admin.push.title')}
      description={t('admin.push.hint')}
      actions={data ? <Tag tone={devices > 0 ? 'accent' : 'muted'}>{t('admin.push.devices', { count: devices })}</Tag> : undefined}
    >
      {query.isPending && <Spinner />}
      {query.isError && <Alert>{apiErrorText(query.error)}</Alert>}
      {data && (
        <>
          <FcmForm view={data} />
          <ApnsForm view={data} />
          <div className="flex flex-col gap-2 border-t border-border pt-4">
            <div className="flex flex-wrap items-center gap-3">
              <Button variant="secondary" onClick={() => void test()} disabled={testing || (!data.fcm && !data.apns)}>
                {t('admin.push.test')}
              </Button>
              <span className="text-xs text-muted">{t('admin.push.testHint')}</span>
            </div>
            {testErrors.length > 0 && (
              <Alert tone="warning">
                <ul className="list-disc pl-4">
                  {testErrors.map((e, i) => (
                    <li key={i}>{e}</li>
                  ))}
                </ul>
              </Alert>
            )}
          </div>
        </>
      )}
    </Section>
  )
}

function useSave() {
  const queryClient = useQueryClient()
  return async (input: PushAdminInput): Promise<PushAdminView> => {
    const view = await updatePushAdmin(input)
    queryClient.setQueryData(PUSH_KEY, view)
    return view
  }
}

function FcmForm({ view }: { view: PushAdminView }) {
  const { t } = useTranslation()
  const save = useSave()
  const [json, setJson] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<FieldError>(null)
  const [removing, setRemoving] = useState(false)
  const onFile = useFileText(setJson)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await save({ fcm_service_account: json })
      setJson('')
      toast('admin.push.saved', 'success')
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h4 className="text-sm font-semibold">{t('admin.push.android')}</h4>
        {view.fcm ? (
          <span className="flex items-center gap-2">
            <Tag tone="success">{t('admin.push.configured')}</Tag>
            <Button variant="ghost" onClick={() => setRemoving(true)}>
              {t('admin.push.remove')}
            </Button>
          </span>
        ) : (
          <Tag>{t('admin.push.notConfigured')}</Tag>
        )}
      </div>
      {view.fcm && <p className="text-sm text-muted">{t('admin.push.fcmCurrent', { project: view.fcm.project_id, email: view.fcm.client_email })}</p>}
      <TextArea
        label={t('admin.push.serviceAccount')}
        hint={t('admin.push.serviceAccountHint')}
        error={error?.field === 'fcm_service_account' ? error.text : null}
        value={json}
        rows={4}
        spellCheck={false}
        autoComplete="off"
        style={{ fontFamily: 'var(--font-mono)' }}
        placeholder='{"type": "service_account", …}'
        onChange={(e) => setJson(e.target.value)}
      />
      {error && error.field !== 'fcm_service_account' && <Alert>{error.text}</Alert>}
      <div className="flex flex-wrap gap-2">
        <FilePicker label={t('admin.push.chooseFile')} accept=".json,application/json" onChange={(e) => void onFile(e)} />
        <Button type="submit" disabled={busy || json.trim() === ''}>
          {view.fcm ? t('admin.push.replace') : t('ui.save')}
        </Button>
      </div>
      {removing && (
        <ConfirmDialog
          title={t('admin.push.removeTitle')}
          message={t('admin.push.removeAndroid')}
          confirmLabel={t('admin.push.remove')}
          onConfirm={async () => {
            await save({ fcm_service_account: '' })
            toast('admin.push.removed', 'success')
          }}
          onClose={() => setRemoving(false)}
        />
      )}
    </form>
  )
}

function ApnsForm({ view }: { view: PushAdminView }) {
  const { t } = useTranslation()
  const save = useSave()
  const [keyId, setKeyId] = useState(view.apns?.key_id ?? '')
  const [teamId, setTeamId] = useState(view.apns?.team_id ?? '')
  const [bundleId, setBundleId] = useState(view.apns?.bundle_id ?? DEFAULT_BUNDLE_ID)
  const [privateKey, setPrivateKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<FieldError>(null)
  const [removing, setRemoving] = useState(false)
  const onFile = useFileText(setPrivateKey)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await save({ apns: { key_id: keyId.trim().toUpperCase(), team_id: teamId.trim().toUpperCase(), bundle_id: bundleId.trim(), private_key: privateKey } })
      setPrivateKey('')
      toast('admin.push.saved', 'success')
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }

  const fieldError = (field: string) => (error?.field === field ? error.text : null)
  const known = ['apns.key_id', 'apns.team_id', 'apns.bundle_id', 'apns.private_key']
  const incomplete = !keyId.trim() || !teamId.trim() || !bundleId.trim() || (!view.apns && !privateKey.trim())
  return (
    <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-3 border-t border-border pt-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h4 className="text-sm font-semibold">{t('admin.push.ios')}</h4>
        {view.apns ? (
          <span className="flex items-center gap-2">
            <Tag tone="success">{t('admin.push.configured')}</Tag>
            <Button variant="ghost" onClick={() => setRemoving(true)}>
              {t('admin.push.remove')}
            </Button>
          </span>
        ) : (
          <Tag>{t('admin.push.notConfigured')}</Tag>
        )}
      </div>
      <div className="grid gap-3 sm:grid-cols-3">
        <TextField
          label={t('admin.push.keyId')}
          value={keyId}
          maxLength={10}
          autoComplete="off"
          error={fieldError('apns.key_id')}
          onChange={(e) => setKeyId(e.target.value)}
        />
        <TextField
          label={t('admin.push.teamId')}
          value={teamId}
          maxLength={10}
          autoComplete="off"
          error={fieldError('apns.team_id')}
          onChange={(e) => setTeamId(e.target.value)}
        />
        <TextField
          label={t('admin.push.bundleId')}
          value={bundleId}
          maxLength={155}
          autoComplete="off"
          error={fieldError('apns.bundle_id')}
          onChange={(e) => setBundleId(e.target.value)}
        />
      </div>
      <TextArea
        label={t('admin.push.privateKey')}
        hint={t(view.apns ? 'admin.push.privateKeyKeep' : 'admin.push.privateKeyHint')}
        error={fieldError('apns.private_key')}
        value={privateKey}
        rows={4}
        spellCheck={false}
        autoComplete="off"
        style={{ fontFamily: 'var(--font-mono)' }}
        placeholder="-----BEGIN PRIVATE KEY-----"
        onChange={(e) => setPrivateKey(e.target.value)}
      />
      {error && !known.includes(error.field ?? '') && <Alert>{error.text}</Alert>}
      <div className="flex flex-wrap gap-2">
        <FilePicker label={t('admin.push.chooseFile')} accept=".p8" onChange={(e) => void onFile(e)} />
        <Button type="submit" disabled={busy || incomplete}>
          {t('ui.save')}
        </Button>
      </div>
      {removing && (
        <ConfirmDialog
          title={t('admin.push.removeTitle')}
          message={t('admin.push.removeIos')}
          confirmLabel={t('admin.push.remove')}
          onConfirm={async () => {
            await save({ remove_apns: true })
            setPrivateKey('')
            toast('admin.push.removed', 'success')
          }}
          onClose={() => setRemoving(false)}
        />
      )}
    </form>
  )
}

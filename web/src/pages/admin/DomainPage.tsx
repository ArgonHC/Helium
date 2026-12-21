// Domain & certificate: the address Helium runs under and its HTTPS
// certificate. The server manages the certificates (Let's Encrypt,
// self-signed or uploaded) and hands them to Caddy. A new domain gets its
// certificate first; switching to it restarts the server.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  deleteCertificate,
  getDomain,
  issueCertificate,
  switchDomain,
  type CertificateInfo,
  type CertificateJob,
  type CertificateProblem,
  type CertificateSource,
  type CertificateWarning,
  type DomainOverview,
  type JobStep,
} from '../../api/domain'
import { isApiError } from '../../api/errors'
import { ConfirmDialog } from '../../components/Dialog'
import { Section, TextArea } from '../../components/form'
import { Icon, type IconName } from '../../components/icons'
import { Alert, Button, Spinner, Tag, TextField } from '../../components/ui'
import i18n, { apiErrorText } from '../../i18n'
import { formatDateTime } from '../../lib/format'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'

const DOMAIN_KEY = ['admin', 'domain']
const DAY = 86_400_000

const SOURCES: { value: CertificateSource; icon: IconName }[] = [
  { value: 'letsencrypt', icon: 'shieldCheck' },
  { value: 'self_signed', icon: 'key' },
  { value: 'custom', icon: 'upload' },
]

const STEPS: JobStep[] = ['dns', 'proxy', 'account', 'challenge', 'finalize']

function daysLeft(iso: string): number {
  return Math.floor((new Date(iso).getTime() - Date.now()) / DAY)
}

function SourceTag({ source }: { source: CertificateSource }) {
  const { t } = useTranslation()
  return <Tag tone={source === 'letsencrypt' ? 'accent' : 'muted'}>{t(`admin.domain.source.${source}`)}</Tag>
}

function TrustTag({ cert }: { cert: CertificateInfo }) {
  const { t } = useTranslation()
  const left = daysLeft(cert.not_after)
  if (left < 0) return <Tag tone="danger">{t('admin.domain.expired')}</Tag>
  return cert.trusted ? <Tag tone="success">{t('admin.domain.trusted')}</Tag> : <Tag tone="warning">{t('admin.domain.untrusted')}</Tag>
}

function Detail({ label, children, wide = false }: { label: string; children: ReactNode; wide?: boolean }) {
  return (
    <div className={`flex min-w-0 flex-col gap-1 ${wide ? 'sm:col-span-2' : ''}`}>
      <dt className="text-xs font-semibold tracking-wide text-muted uppercase">{label}</dt>
      <dd className="min-w-0 text-sm break-words">{children}</dd>
    </div>
  )
}

function downloadCertificate(cert: CertificateInfo) {
  const url = URL.createObjectURL(new Blob([cert.certificate_pem], { type: 'application/x-x509-ca-cert' }))
  const a = document.createElement('a')
  a.href = url
  a.download = `${cert.domain}.crt`
  document.body.append(a)
  a.click()
  a.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}

function CertificateDetails({ cert }: { cert: CertificateInfo }) {
  const { t } = useTranslation()
  const left = daysLeft(cert.not_after)
  return (
    <dl className="grid gap-4 sm:grid-cols-2">
      <Detail label={t('admin.domain.certificate')}>
        <span className="flex flex-wrap items-center gap-1.5">
          <SourceTag source={cert.source} />
          <TrustTag cert={cert} />
        </span>
      </Detail>
      <Detail label={t('admin.domain.issuer')}>{cert.issuer}</Detail>
      <Detail label={t('admin.domain.validUntil')}>
        {formatDateTime(cert.not_after)}
        {left >= 0 && <span className="text-muted"> · {t('admin.domain.daysLeft', { count: left })}</span>}
      </Detail>
      <Detail label={t('admin.domain.names')}>{cert.names.join(', ')}</Detail>
      <Detail label={t('admin.domain.fingerprint')} wide>
        <span className="font-mono text-xs break-all text-muted">{cert.fingerprint_sha256.replace(/(..)(?!$)/g, '$1:')}</span>
      </Detail>
    </dl>
  )
}

function problemText(p: CertificateProblem): string {
  const key = `admin.domain.problems.${p.code}`
  const text = i18n.exists(key) ? i18n.t(key) : i18n.t('admin.domain.problems.acme_failed')
  return p.detail ? `${text} ${i18n.t('admin.domain.caSays', { detail: p.detail })}` : text
}

function WarningList({ warnings, ip }: { warnings: CertificateWarning[]; ip: string }) {
  const { t } = useTranslation()
  if (!warnings.length) return null
  return (
    <ul className="flex list-disc flex-col gap-1 pl-5">
      {warnings.map((w, i) => (
        <li key={i}>
          {t(`admin.domain.warnings.${w.code}`, { values: (w.values ?? []).join(', '), ip, date: w.values?.[0] ? formatDateTime(w.values[0]) : '' })}
        </li>
      ))}
    </ul>
  )
}

/** Progress and result of a certificate request. */
function JobPanel({ job, ip, onSwitch }: { job: CertificateJob; ip: string; onSwitch?: () => void }) {
  const { t } = useTranslation()
  if (job.state === 'running') {
    const current = STEPS.indexOf(job.step ?? 'dns')
    return (
      <div className="flex flex-col gap-3 rounded-md border border-border bg-surface-2 p-3" role="status" aria-live="polite">
        <p className="text-sm font-medium">{t('admin.domain.running', { domain: job.domain })}</p>
        <ol className="flex flex-col gap-1.5">
          {STEPS.map((s, i) => (
            <li key={s} className={`flex items-center gap-2 text-sm ${i > current ? 'text-faint' : i === current ? 'text-text' : 'text-muted'}`}>
              {i < current ? (
                <Icon name="check" size={16} className="text-success" />
              ) : i === current ? (
                <Spinner small />
              ) : (
                <span className="inline-block h-4 w-4 rounded-full border border-border" aria-hidden="true" />
              )}
              {t(`admin.domain.steps.${s}`)}
            </li>
          ))}
        </ol>
      </div>
    )
  }
  if (job.state === 'failed' && job.error) {
    return (
      <Alert>
        <p className="font-medium">{t('admin.domain.failed', { domain: job.domain })}</p>
        <p className="mt-1">{problemText(job.error)}</p>
      </Alert>
    )
  }
  return (
    <Alert tone="success">
      <div className="flex flex-col gap-2">
        <p className="font-medium">{t(job.source === 'custom' ? 'admin.domain.imported' : 'admin.domain.issued', { domain: job.domain })}</p>
        {job.certificate?.role === 'current' && <p>{t('admin.domain.activeNow')}</p>}
        <WarningList warnings={job.warnings ?? []} ip={ip} />
        {onSwitch && job.certificate?.role === 'prepared' && (
          <div>
            <Button onClick={onSwitch}>
              <Icon name="refresh" size={16} />
              {t('admin.domain.switchTo', { domain: job.domain })}
            </Button>
          </div>
        )}
      </div>
    </Alert>
  )
}

/** Reads a PEM file into a text area. */
function PemField({
  label,
  hint,
  value,
  onChange,
  error,
  accept,
}: {
  label: string
  hint: string
  value: string
  onChange: (v: string) => void
  error?: string | null
  accept: string
}) {
  const { t } = useTranslation()
  const input = useRef<HTMLInputElement>(null)
  return (
    <div className="flex h-full flex-col gap-1.5">
      <TextArea
        label={label}
        hint={hint}
        error={error}
        rows={5}
        value={value}
        spellCheck={false}
        autoComplete="off"
        className="[&_textarea]:font-mono [&_textarea]:text-xs"
        placeholder="-----BEGIN …-----"
        onChange={(e) => onChange(e.target.value)}
      />
      <div className="mt-auto">
        <Button variant="secondary" onClick={() => input.current?.click()}>
          <Icon name="upload" size={16} />
          {t('admin.domain.loadFile')}
        </Button>
        <input
          ref={input}
          type="file"
          accept={accept}
          className="hidden"
          onChange={async (e) => {
            const file = e.target.files?.[0]
            e.target.value = ''
            if (file && file.size < 256 * 1024) onChange(await file.text())
          }}
        />
      </div>
    </div>
  )
}

type FieldError = { field?: string; text: string } | null

function IssueSection({
  overview,
  onJob,
  jobId,
  onSwitch,
}: {
  overview: DomainOverview
  onJob: (job: CertificateJob) => void
  jobId: string | null
  onSwitch: (domain: string) => void
}) {
  const { t } = useTranslation()
  const st = overview.status
  const [domain, setDomain] = useState(st.domain)
  const [source, setSource] = useState<CertificateSource>(st.mode)
  const [certificate, setCertificate] = useState('')
  const [privateKey, setPrivateKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<FieldError>(null)
  const job = st.job && (st.job.id === jobId || st.job.state === 'running') ? st.job : null
  const running = st.job?.state === 'running'
  const sourceName = useId()

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (busy || running) return
    setBusy(true)
    setError(null)
    try {
      const body = source === 'custom' ? { domain: domain.trim(), source, certificate, private_key: privateKey } : { domain: domain.trim(), source }
      onJob(await issueCertificate(body))
    } catch (err) {
      const field = isApiError(err) ? err.field : undefined
      const code = isApiError(err) ? err.code : ''
      setError({
        field:
          field ?? (code === 'tls_key_invalid' || code === 'tls_key_mismatch' ? 'private_key' : code === 'tls_certificate_invalid' ? 'certificate' : undefined),
        text: apiErrorText(err),
      })
    } finally {
      setBusy(false)
    }
  }
  const fieldError = (f: string) => (error?.field === f ? error.text : null)
  const isNew = domain.trim().toLowerCase().replace(/\.$/, '') !== st.domain

  return (
    <Section title={t('admin.domain.issueTitle')} description={t('admin.domain.issueHint')}>
      <form onSubmit={submit} className="flex flex-col gap-4">
        <TextField
          label={t('admin.domain.domain')}
          value={domain}
          onChange={(e) => setDomain(e.target.value)}
          error={fieldError('domain')}
          hint={isNew ? t('admin.domain.newDomainHint', { ip: st.public_ip }) : t('admin.domain.sameDomainHint')}
          autoComplete="off"
          spellCheck={false}
          required
        />
        <fieldset className="flex flex-col gap-2">
          <legend className="mb-1.5 text-xs font-semibold tracking-wide text-muted uppercase">{t('admin.domain.sourceLabel')}</legend>
          <div className="grid gap-2 md:grid-cols-3">
            {SOURCES.map((o) => (
              <label
                key={o.value}
                className={`relative flex cursor-pointer flex-col gap-1 rounded-md border px-3 py-2.5 text-sm has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-accent ${
                  source === o.value ? 'border-accent bg-accent/10' : 'border-border hover:bg-surface-2'
                }`}
              >
                <input type="radio" name={sourceName} value={o.value} checked={source === o.value} onChange={() => setSource(o.value)} className="sr-only" />
                <span className={`flex items-center gap-2 font-medium ${source === o.value ? 'text-text' : 'text-muted'}`}>
                  <Icon name={o.icon} size={16} />
                  {t(`admin.domain.source.${o.value}`)}
                </span>
                <span className="text-xs text-muted">{t(`admin.domain.sourceHint.${o.value}`)}</span>
              </label>
            ))}
          </div>
        </fieldset>
        {source === 'custom' && (
          <div className="grid gap-4 lg:grid-cols-2">
            <PemField
              label={t('admin.domain.certificatePem')}
              hint={t('admin.domain.certificatePemHint')}
              value={certificate}
              onChange={setCertificate}
              error={fieldError('certificate')}
              accept=".pem,.crt,.cer,.txt"
            />
            <PemField
              label={t('admin.domain.privateKeyPem')}
              hint={t('admin.domain.privateKeyPemHint')}
              value={privateKey}
              onChange={setPrivateKey}
              error={fieldError('private_key')}
              accept=".pem,.key,.txt"
            />
          </div>
        )}
        {source === 'letsencrypt' && st.acme_test_ca && <Alert tone="warning">{t('admin.domain.testCA', { url: st.acme_directory })}</Alert>}
        {error && !error.field && <Alert>{error.text}</Alert>}
        <div>
          <Button type="submit" busy={busy} disabled={running || (source === 'custom' && (!certificate.trim() || !privateKey.trim()))}>
            <Icon name={source === 'custom' ? 'upload' : 'shieldCheck'} size={16} />
            {t(source === 'custom' ? 'admin.domain.import' : 'admin.domain.issue')}
          </Button>
        </div>
        {job && <JobPanel job={job} ip={st.public_ip} onSwitch={() => onSwitch(job.domain)} />}
      </form>
    </Section>
  )
}

function CurrentSection({ overview }: { overview: DomainOverview }) {
  const { t } = useTranslation()
  const st = overview.status
  const cert = st.certificates.find((c) => c.role === 'current')
  const previous = st.certificates.find((c) => c.role === 'previous')
  const left = cert ? daysLeft(cert.not_after) : 0
  const pending = st.mode === 'letsencrypt' && cert && cert.source !== 'letsencrypt'
  return (
    <Section
      title={t('admin.domain.currentTitle')}
      description={t('admin.domain.currentHint')}
      actions={
        cert?.source === 'self_signed' && (
          <Button variant="secondary" onClick={() => downloadCertificate(cert)}>
            <Icon name="download" size={16} />
            {t('admin.domain.download')}
          </Button>
        )
      }
    >
      <a href={st.public_url} className="inline-flex w-fit items-center gap-2 text-lg font-semibold break-all hover:underline">
        <Icon name="lock" size={18} className="text-success" />
        {st.public_url}
      </a>
      {cert ? <CertificateDetails cert={cert} /> : <Alert tone="info">{t('admin.domain.noCertificate')}</Alert>}
      {pending && !st.renewal?.last_error && <Alert tone="info">{t('admin.domain.pendingLetsEncrypt')}</Alert>}
      {st.mode === 'letsencrypt' && st.renewal?.last_error && (
        <Alert tone="warning">
          <p className="font-medium">{t('admin.domain.renewalFailed')}</p>
          <p className="mt-1">{problemText(st.renewal.last_error)}</p>
          {st.renewal.next_attempt && <p className="mt-1">{t('admin.domain.nextAttempt', { date: formatDateTime(st.renewal.next_attempt) })}</p>}
        </Alert>
      )}
      {cert && st.mode === 'custom' && left < 30 && <Alert tone="warning">{t('admin.domain.customExpiring', { count: Math.max(left, 0) })}</Alert>}
      <p className="text-sm text-muted">{t(`admin.domain.renewal.${st.mode}`)}</p>
      {cert?.source === 'self_signed' && <p className="text-sm text-muted">{t('admin.domain.selfSignedTrust')}</p>}
      {previous && <p className="text-sm text-muted">{t('admin.domain.previous', { domain: previous.domain, date: formatDateTime(previous.not_after) })}</p>}
      {overview.env_domain !== st.domain && <p className="text-sm text-muted">{t('admin.domain.envDiffers', { domain: overview.env_domain })}</p>}
    </Section>
  )
}

function PreparedSection({ overview, onSwitch, onChanged }: { overview: DomainOverview; onSwitch: (domain: string) => void; onChanged: () => void }) {
  const { t } = useTranslation()
  const [removing, setRemoving] = useState<CertificateInfo | null>(null)
  const prepared = overview.status.certificates.filter((c) => c.role === 'prepared')
  if (!prepared.length) return null
  return (
    <Section title={t('admin.domain.preparedTitle')} description={t('admin.domain.preparedHint')}>
      <ul className="flex flex-col gap-3">
        {prepared.map((c) => (
          <li key={c.domain} className="flex flex-col gap-3 rounded-md border border-border p-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="flex min-w-0 items-center gap-2 font-medium break-all">
                <Icon name="globe" size={16} className="text-muted" />
                {c.domain}
              </span>
              <span className="flex gap-2">
                <Button onClick={() => onSwitch(c.domain)}>
                  <Icon name="refresh" size={16} />
                  {t('admin.domain.switch')}
                </Button>
                <Button variant="ghost" onClick={() => setRemoving(c)}>
                  <Icon name="trash" size={16} />
                  {t('admin.domain.discard')}
                </Button>
              </span>
            </div>
            <CertificateDetails cert={c} />
          </li>
        ))}
      </ul>
      {removing && (
        <ConfirmDialog
          title={t('admin.domain.discardTitle')}
          message={t('admin.domain.discardText', { domain: removing.domain })}
          confirmLabel={t('admin.domain.discard')}
          onClose={() => setRemoving(null)}
          onConfirm={async () => {
            await deleteCertificate(removing.domain)
            toast('admin.domain.discarded', 'success')
            onChanged()
          }}
        />
      )}
    </Section>
  )
}

/** What a domain change affects, shown before it is made. */
function SwitchDialog({
  overview,
  domain,
  onClose,
  onSwitched,
}: {
  overview: DomainOverview
  domain: string
  onClose: () => void
  onSwitched: (url: string) => void
}) {
  const { t } = useTranslation()
  const { impact, status } = overview
  const cert = status.certificates.find((c) => c.domain === domain)
  const url = `https://${domain}${new URL(status.public_url).port ? `:${new URL(status.public_url).port}` : ''}`
  const items: string[] = [t('admin.domain.impact.restart'), t('admin.domain.impact.signIn')]
  if (impact.passkeys > 0) items.push(t('admin.domain.impact.passkeys', { count: impact.passkeys, users: impact.passkey_users }))
  if (impact.federation_peers > 0) items.push(t('admin.domain.impact.federation', { count: impact.federation_peers }))
  if (overview.oidc) items.push(t('admin.domain.impact.oidc', { url: `${url}/api/auth/oidc/callback` }))
  if (impact.webhooks > 0) items.push(t('admin.domain.impact.webhooks', { count: impact.webhooks }))
  if (impact.push_devices > 0) items.push(t('admin.domain.impact.apps'))
  items.push(t('admin.domain.impact.redirect', { domain: status.domain }))
  items.push(t('admin.domain.impact.env'))
  return (
    <ConfirmDialog
      title={t('admin.domain.switchTitle', { domain })}
      message={t('admin.domain.switchText', { from: status.domain, to: domain })}
      confirmLabel={t('admin.domain.switchConfirm')}
      tone="primary"
      onClose={onClose}
      onConfirm={async () => {
        const res = await switchDomain(domain)
        onSwitched(res.public_url)
      }}
    >
      {cert && !cert.trusted && <Alert tone="warning">{t('admin.domain.switchUntrusted')}</Alert>}
      <ul className="flex list-disc flex-col gap-1.5 pl-5 text-sm">
        {items.map((s) => (
          <li key={s}>{s}</li>
        ))}
      </ul>
    </ConfirmDialog>
  )
}

const sleep = (ms: number) => new Promise((r) => window.setTimeout(r, ms))

/** Waits for the restarted server (on this, the old address) and continues at the new one. */
async function continueAt(url: string) {
  await sleep(2500)
  const deadline = Date.now() + 60_000
  while (Date.now() < deadline) {
    try {
      const res = await fetch('/api/health', { cache: 'no-store' })
      if (res.ok) break
    } catch {
      // Still restarting.
    }
    await sleep(1500)
  }
  window.location.href = `${url}/admin/domain`
}

export function DomainPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [jobId, setJobId] = useState<string | null>(null)
  const [switching, setSwitching] = useState<string | null>(null)
  const [restarting, setRestarting] = useState<string | null>(null)
  const overview = useQuery({
    queryKey: DOMAIN_KEY,
    queryFn: getDomain,
    refetchInterval: (q) => (q.state.data?.status.job?.state === 'running' ? 2000 : 30_000),
  })
  const reload = () => void qc.invalidateQueries({ queryKey: DOMAIN_KEY })
  const data = overview.data

  if (restarting) {
    return (
      <SectionGuard section="domain">
        <AdminPage title={t('admin.domain.title')}>
          <div className="flex flex-col items-center gap-3 rounded-lg border border-border bg-surface p-8 text-center" role="status" aria-live="polite">
            <Spinner />
            <p className="font-medium">{t('admin.domain.restarting')}</p>
            <p className="text-sm text-muted">{t('admin.domain.restartingHint', { url: restarting })}</p>
            <a href={`${restarting}/admin/domain`} className="text-sm text-accent hover:underline">
              {restarting}
            </a>
          </div>
        </AdminPage>
      </SectionGuard>
    )
  }

  return (
    <SectionGuard section="domain">
      <AdminPage title={t('admin.domain.title')} description={t('admin.domain.description')}>
        {overview.isError && <Alert>{apiErrorText(overview.error)}</Alert>}
        {overview.isLoading && <Spinner label={t('app.loading')} />}
        {data && (
          <>
            <CurrentSection overview={data} />
            <IssueSection
              overview={data}
              jobId={jobId}
              onJob={(job) => {
                setJobId(job.id)
                reload()
              }}
              onSwitch={setSwitching}
            />
            <PreparedSection overview={data} onSwitch={setSwitching} onChanged={reload} />
            <Alert tone="info">{t('admin.domain.how')}</Alert>
          </>
        )}
      </AdminPage>
      {switching && data && (
        <SwitchDialog
          overview={data}
          domain={switching}
          onClose={() => setSwitching(null)}
          onSwitched={(url) => {
            setRestarting(url)
            void continueAt(url)
          }}
        />
      )}
    </SectionGuard>
  )
}

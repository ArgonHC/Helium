// Federation: trust relationships with other Helium servers. Administrators
// enter the other server's address and compare its fingerprint; once both
// sides added each other the connection is active, and each side decides
// whether the other server's users may sign in (docs/api.md "Federation").

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { isApiError } from '../../api/errors'
import {
  addPeer,
  getFederation,
  previewPeer,
  refreshPeer,
  removePeer,
  updatePeer,
  type FederationPeer,
  type PeerPreview,
  type PeerSettings,
  type RefreshResult,
} from '../../api/federation'
import { hasPermission, Permission } from '../../api/permissions'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Section, SelectField, Switch } from '../../components/form'
import { Icon } from '../../components/icons'
import { DataTable, type Column } from '../../components/Table'
import { Alert, Button, IconButton, Tag, TextField } from '../../components/ui'
import { useAdminRoles } from '../../features/admin/useAdminRoles'
import { CONNECTED_SERVERS_KEY, hostOf } from '../../features/federation/servers'
import { apiErrorText } from '../../i18n'
import { formatDateTime } from '../../lib/format'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'
import { SharedChannelsSection } from './SharedChannelsSection'

const FEDERATION_KEY = ['admin', 'federation']

const DEFAULT_SETTINGS: PeerSettings = { trust_inbound: true, default_role_id: null, require_approval: false }

/** A value with a copy button (address, fingerprint). */
function CopyValue({ label, value, mono = false }: { label: string; value: string; mono?: boolean }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    } catch {
      toast('admin.updates.copyFailed', 'error')
    }
  }
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <dt className="text-xs font-semibold tracking-wide text-muted uppercase">{label}</dt>
      <dd className="flex min-w-0 items-center gap-1">
        <span className={`min-w-0 break-all ${mono ? 'font-mono text-sm' : 'text-sm'}`}>{value}</span>
        <IconButton icon={copied ? 'check' : 'copy'} size="sm" label={copied ? t('ui.copied') : `${t('ui.copy')}: ${label}`} onClick={() => void copy()} />
      </dd>
    </div>
  )
}

/** Roles that may be given to accounts of other servers (never Administrator). */
function useRoleOptions() {
  const { t } = useTranslation()
  const roles = useAdminRoles()
  const options = (roles.data?.roles ?? [])
    .filter((r) => r.system_key !== 'user' && !hasPermission(r.permissions, Permission.Administrator))
    .sort((a, b) => b.position - a.position)
    .map((r) => ({ value: r.id, label: r.name }))
  return [{ value: '', label: t('admin.federation.defaultRoleUser') }, ...options]
}

/** Trust and account settings, shared by the add and edit dialogs. */
function PeerSettingsFields({
  name,
  value,
  onChange,
  error,
}: {
  name: string
  value: PeerSettings
  onChange: (v: PeerSettings) => void
  error: (field: string) => string | null
}) {
  const { t } = useTranslation()
  const roleOptions = useRoleOptions()
  return (
    <div className="flex flex-col gap-4">
      <Switch
        label={t('admin.federation.trustInbound', { name })}
        description={t('admin.federation.trustInboundHint')}
        checked={value.trust_inbound}
        onChange={(trust_inbound) => onChange({ ...value, trust_inbound })}
      />
      <SelectField
        label={t('admin.federation.defaultRole')}
        hint={t('admin.federation.defaultRoleHint')}
        value={value.default_role_id ?? ''}
        error={error('default_role_id')}
        disabled={!value.trust_inbound}
        onChange={(e) => onChange({ ...value, default_role_id: e.target.value || null })}
        options={roleOptions}
      />
      <Switch
        label={t('admin.federation.requireApproval')}
        description={t('admin.federation.requireApprovalHint')}
        checked={value.require_approval}
        disabled={!value.trust_inbound}
        onChange={(require_approval) => onChange({ ...value, require_approval })}
      />
    </div>
  )
}

function Fingerprint({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex flex-col gap-1 rounded-md border border-border bg-surface-2 px-3 py-2">
      <span className="text-xs font-semibold tracking-wide text-muted uppercase">{label}</span>
      <span className="font-mono text-sm break-all">{value}</span>
    </div>
  )
}

type FieldError = { field?: string; text: string } | null

function errorFor(err: unknown): FieldError {
  return { field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) }
}

/** Two steps: fetch the other server's identity, then confirm it with its settings. */
function AddPeerDialog({ onClose, onAdded }: { onClose: () => void; onAdded: (peer: FederationPeer) => void }) {
  const { t } = useTranslation()
  const [url, setUrl] = useState('')
  const [preview, setPreview] = useState<PeerPreview | null>(null)
  const [settings, setSettings] = useState<PeerSettings>(DEFAULT_SETTINGS)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<FieldError>(null)
  const fieldError = (f: string) => (error?.field === f ? error.text : null)

  const check = async (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      setPreview(await previewPeer(url.trim()))
    } catch (err) {
      setError(errorFor(err))
    } finally {
      setBusy(false)
    }
  }

  const connect = async (e: FormEvent) => {
    e.preventDefault()
    if (busy || !preview) return
    setBusy(true)
    setError(null)
    try {
      onAdded(await addPeer({ url: preview.url, fingerprint: preview.fingerprint, ...settings }))
    } catch (err) {
      setError(errorFor(err))
      setBusy(false)
    }
  }

  if (!preview) {
    return (
      <Dialog
        title={t('admin.federation.addTitle')}
        description={t('admin.federation.how')}
        onClose={onClose}
        footer={
          <>
            <Button variant="ghost" onClick={onClose}>
              {t('app.cancel')}
            </Button>
            <Button type="submit" form="federation-url-form" busy={busy} disabled={!url.trim()}>
              {t('admin.federation.check')}
            </Button>
          </>
        }
      >
        <form id="federation-url-form" onSubmit={(e) => void check(e)} className="flex flex-col gap-4">
          <TextField
            label={t('admin.federation.url')}
            hint={t('admin.federation.urlHint')}
            value={url}
            maxLength={255}
            inputMode="url"
            autoComplete="off"
            spellCheck={false}
            placeholder="https://"
            error={fieldError('url')}
            onChange={(e) => setUrl(e.target.value)}
            data-autofocus
          />
          {error && !error.field && <Alert>{error.text}</Alert>}
        </form>
      </Dialog>
    )
  }

  return (
    <Dialog
      title={t('admin.federation.addTitle')}
      onClose={onClose}
      footer={
        <>
          <Button
            variant="ghost"
            onClick={() => {
              setPreview(null)
              setError(null)
            }}
          >
            {t('admin.federation.back')}
          </Button>
          <Button type="submit" form="federation-add-form" busy={busy}>
            {t('admin.federation.add')}
          </Button>
        </>
      }
    >
      <form id="federation-add-form" onSubmit={(e) => void connect(e)} className="flex flex-col gap-4">
        <div className="flex items-center gap-3">
          <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-accent/15 text-accent">
            <Icon name="globe" size={20} />
          </span>
          <div className="min-w-0">
            <p className="truncate font-semibold">{preview.name}</p>
            <p className="truncate text-sm text-muted">{preview.url}</p>
          </div>
        </div>
        <Fingerprint label={t('admin.federation.fingerprint')} value={preview.fingerprint} />
        <Alert tone="warning">{t('admin.federation.compare', { name: preview.name })}</Alert>
        <PeerSettingsFields name={preview.name} value={settings} onChange={setSettings} error={fieldError} />
        {error && !error.field && <Alert>{error.text}</Alert>}
      </form>
    </Dialog>
  )
}

function PeerSettingsDialog({ peer, onClose, onSaved }: { peer: FederationPeer; onClose: () => void; onSaved: () => void }) {
  const { t } = useTranslation()
  const [settings, setSettings] = useState<PeerSettings>({
    trust_inbound: peer.trust_inbound,
    default_role_id: peer.default_role_id,
    require_approval: peer.require_approval,
  })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<FieldError>(null)
  const fieldError = (f: string) => (error?.field === f ? error.text : null)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      await updatePeer(peer.id, settings)
      onSaved()
    } catch (err) {
      setError(errorFor(err))
      setBusy(false)
    }
  }

  return (
    <Dialog
      title={t('admin.federation.settingsTitle', { name: peer.name })}
      description={peer.url}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="federation-settings-form" busy={busy}>
            {t('ui.save')}
          </Button>
        </>
      }
    >
      <form id="federation-settings-form" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        <PeerSettingsFields name={peer.name} value={settings} onChange={setSettings} error={fieldError} />
        {error && !error.field && <Alert>{error.text}</Alert>}
      </form>
    </Dialog>
  )
}

function ConnectionCell({ peer }: { peer: FederationPeer }) {
  const { t, i18n } = useTranslation()
  let tag: ReactNode
  if (peer.status === 'pending') tag = <Tag tone="warning">{t('admin.federation.pending')}</Tag>
  else if (!peer.reachable) tag = <Tag tone="danger">{t('admin.federation.unreachable')}</Tag>
  else tag = <Tag tone="success">{t('admin.federation.active')}</Tag>
  return (
    <span className="flex max-w-64 flex-col items-start gap-1">
      {tag}
      {peer.last_error && <span className="text-xs text-muted">{t(`admin.federation.state.${peer.last_error}`)}</span>}
      {peer.last_seen_at && (
        <span className="text-xs text-faint">{t('admin.federation.lastSeen', { time: formatDateTime(peer.last_seen_at, i18n.language) })}</span>
      )}
    </span>
  )
}

function TrustCell({ peer }: { peer: FederationPeer }) {
  const { t } = useTranslation()
  const tone = peer.trust === 'both' ? 'accent' : peer.trust === 'none' ? 'muted' : 'success'
  return (
    <span className="flex max-w-64 flex-col items-start gap-1">
      <Tag tone={tone}>
        {peer.trust !== 'none' && <Icon name={peer.trust === 'both' ? 'refresh' : peer.trust === 'inbound' ? 'arrowDown' : 'arrowUp'} size={12} />}
        {t(`federation.direction.${peer.trust}`)}
      </Tag>
      <span className="text-xs text-muted">{t(`federation.directionHint.${peer.trust}`, { name: peer.name })}</span>
    </span>
  )
}

function UsersCell({ peer }: { peer: FederationPeer }) {
  const { t } = useTranslation()
  return (
    <span className="flex flex-col gap-0.5 text-sm whitespace-nowrap">
      {peer.online_users !== null && <span>{t('admin.federation.onlineThere', { count: peer.online_users })}</span>}
      {peer.accounts > 0 && <span className="text-muted">{t('admin.federation.accounts', { count: peer.accounts })}</span>}
      {peer.here_online > 0 && <span className="text-muted">{t('admin.federation.hereOnline', { count: peer.here_online })}</span>}
      {peer.online_users === null && peer.accounts === 0 && <span className="text-faint">–</span>}
    </span>
  )
}

export function FederationPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const overview = useQuery({ queryKey: FEDERATION_KEY, queryFn: getFederation, refetchInterval: 30_000 })
  const [adding, setAdding] = useState(false)
  const [editing, setEditing] = useState<FederationPeer | null>(null)
  const [keyChange, setKeyChange] = useState<{ peer: FederationPeer; result: RefreshResult } | null>(null)
  const [removing, setRemoving] = useState<FederationPeer | null>(null)
  const [refreshing, setRefreshing] = useState<string | null>(null)
  const [refreshError, setRefreshError] = useState<string | null>(null)

  const reload = async () => {
    await Promise.all([qc.invalidateQueries({ queryKey: FEDERATION_KEY }), qc.invalidateQueries({ queryKey: CONNECTED_SERVERS_KEY })])
  }

  const refresh = async (peer: FederationPeer) => {
    if (refreshing) return
    setRefreshing(peer.id)
    setRefreshError(null)
    try {
      const result = await refreshPeer(peer.id)
      if (result.key_changed) setKeyChange({ peer, result })
      else toast('admin.federation.refreshed', 'success')
      await reload()
    } catch (err) {
      setRefreshError(`${peer.name}: ${apiErrorText(err)}`)
    } finally {
      setRefreshing(null)
    }
  }

  const columns: Column<FederationPeer>[] = [
    {
      key: 'server',
      header: t('admin.federation.server'),
      render: (p) => (
        <span className="flex min-w-0 flex-col">
          <a href={p.url} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 font-medium hover:underline">
            {p.name}
            <Icon name="external" size={12} className="text-faint" />
          </a>
          <span className="text-xs text-muted">{hostOf(p.url)}</span>
          {p.remote_version && <span className="text-xs text-faint">{t('admin.federation.version', { version: p.remote_version })}</span>}
        </span>
      ),
    },
    { key: 'connection', header: t('admin.federation.connection'), render: (p) => <ConnectionCell peer={p} /> },
    { key: 'trust', header: t('admin.federation.trust'), render: (p) => <TrustCell peer={p} /> },
    { key: 'users', header: t('admin.federation.users'), render: (p) => <UsersCell peer={p} /> },
    {
      key: 'actions',
      header: t('admin.users.actions'),
      srOnlyHeader: true,
      className: 'text-right whitespace-nowrap',
      render: (p) => (
        <span className="inline-flex gap-1">
          <IconButton icon="sliders" size="sm" label={t('admin.federation.settingsNamed', { name: p.name })} onClick={() => setEditing(p)} />
          <IconButton
            icon="refresh"
            size="sm"
            label={t('admin.federation.refreshNamed', { name: p.name })}
            disabled={refreshing !== null}
            onClick={() => void refresh(p)}
          />
          <IconButton icon="trash" size="sm" tone="danger" label={t('admin.federation.removeNamed', { name: p.name })} onClick={() => setRemoving(p)} />
        </span>
      ),
    },
  ]

  const server = overview.data?.server
  return (
    <SectionGuard section="federation">
      <AdminPage
        title={t('admin.sections.federation')}
        description={t('admin.federation.description')}
        actions={
          <Button onClick={() => setAdding(true)}>
            <Icon name="plus" size={16} />
            {t('admin.federation.connect')}
          </Button>
        }
      >
        {overview.isError && <Alert>{apiErrorText(overview.error)}</Alert>}
        <Section title={t('admin.federation.thisServer')} description={t('admin.federation.thisServerHint')}>
          {server && (
            <dl className="grid gap-4 sm:grid-cols-2">
              <CopyValue label={t('admin.federation.address')} value={server.url} />
              <CopyValue label={t('admin.federation.serverId')} value={server.server_id} mono />
              <div className="sm:col-span-2">
                <CopyValue label={t('admin.federation.fingerprint')} value={server.fingerprint} mono />
              </div>
            </dl>
          )}
        </Section>
        <Section title={t('admin.federation.servers')} description={t('admin.federation.serversHint')}>
          {refreshError && <Alert>{refreshError}</Alert>}
          <DataTable
            label={t('admin.federation.servers')}
            rows={overview.data?.peers ?? []}
            columns={columns}
            rowKey={(p) => p.id}
            loading={overview.isLoading}
            empty={t('admin.federation.none')}
          />
        </Section>
        {overview.data && (
          <SharedChannelsSection peers={overview.data.peers} shares={overview.data.shares} links={overview.data.links} onChanged={reload} />
        )}
        <Alert tone="info">{t('admin.federation.how')}</Alert>
      </AdminPage>
      {adding && (
        <AddPeerDialog
          onClose={() => setAdding(false)}
          onAdded={(peer) => {
            setAdding(false)
            if (peer.status === 'active') toast('admin.federation.added', 'success')
            else toast('admin.federation.addedPending', 'info', { name: peer.name })
            void reload()
          }}
        />
      )}
      {editing && (
        <PeerSettingsDialog
          peer={editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null)
            toast('admin.federation.saved', 'success')
            void reload()
          }}
        />
      )}
      {keyChange && (
        <ConfirmDialog
          title={t('admin.federation.keyChangedTitle')}
          message={t('admin.federation.keyChangedText', { name: keyChange.peer.name })}
          confirmLabel={t('admin.federation.acceptKey')}
          onClose={() => setKeyChange(null)}
          onConfirm={async () => {
            await refreshPeer(keyChange.peer.id, keyChange.result.fingerprint)
            toast('admin.federation.refreshed', 'success')
            await reload()
          }}
        >
          <Fingerprint label={t('admin.federation.storedFingerprint')} value={keyChange.peer.fingerprint} />
          <Fingerprint label={t('admin.federation.newFingerprint')} value={keyChange.result.fingerprint} />
        </ConfirmDialog>
      )}
      {removing && (
        <ConfirmDialog
          title={t('admin.federation.removeTitle')}
          message={t('admin.federation.removeText', { name: removing.name })}
          confirmLabel={t('admin.federation.remove')}
          onClose={() => setRemoving(null)}
          onConfirm={async () => {
            await removePeer(removing.id)
            toast('admin.federation.removed', 'success')
            await reload()
          }}
        />
      )}
    </SectionGuard>
  )
}

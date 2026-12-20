// Shared channels on the federation page: text channels this server shares
// with connected servers, and channels other servers offer to this one
// (docs/api.md "Shared channels").

import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import {
  acceptChannel,
  leaveChannel,
  shareChannel,
  unshareChannel,
  type ChannelLink,
  type ChannelShare,
  type FederationPeer,
} from '../../api/federation'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Section, SelectField } from '../../components/form'
import { Icon } from '../../components/icons'
import { DataTable, type Column } from '../../components/Table'
import { Alert, Button, IconButton, Tag, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { formatDateTime } from '../../lib/format'
import { useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'

const PEER_STATES = ['not_added', 'remote_removed', 'unreachable', 'invalid_response', 'bad_signature']

function ShareDialog({ peers, shares, onClose, onShared }: { peers: FederationPeer[]; shares: ChannelShare[]; onClose: () => void; onShared: () => void }) {
  const { t } = useTranslation()
  const channels = useRealtime((s) => s.channels)
  const active = peers.filter((p) => p.status === 'active')
  const [peerId, setPeerId] = useState(active[0]?.id ?? '')
  const shared = new Set(shares.filter((s) => s.peer_id === peerId).map((s) => s.channel_id))
  const options = Object.values(channels)
    .filter((c) => c.kind === 'text' && !c.is_temporary && !c.federation?.host && !shared.has(c.id))
    .sort((a, b) => a.name.localeCompare(b.name))
  const [channelId, setChannelId] = useState('')
  const selected = options.find((c) => c.id === channelId) ?? options[0]
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const peer = active.find((p) => p.id === peerId)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (busy || !peer || !selected) return
    setBusy(true)
    setError(null)
    try {
      await shareChannel(peer.id, selected.id)
      onShared()
    } catch (err) {
      setError(apiErrorText(err))
      setBusy(false)
    }
  }

  return (
    <Dialog
      title={t('admin.federation.channels.shareTitle')}
      description={t('admin.federation.channels.shareHint')}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="federation-share-form" busy={busy} disabled={!peer || !selected}>
            {t('admin.federation.channels.share')}
          </Button>
        </>
      }
    >
      <form id="federation-share-form" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        <SelectField
          label={t('admin.federation.server')}
          value={peerId}
          onChange={(e) => {
            setPeerId(e.target.value)
            setChannelId('')
          }}
          options={active.map((p) => ({ value: p.id, label: p.name }))}
        />
        {options.length === 0 ? (
          <Alert tone="info">{t('admin.federation.channels.nothingToShare')}</Alert>
        ) : (
          <SelectField
            label={t('admin.federation.channels.channel')}
            value={selected?.id ?? ''}
            onChange={(e) => setChannelId(e.target.value)}
            options={options.map((c) => ({ value: c.id, label: `#${c.name}` }))}
            data-autofocus
          />
        )}
        {selected?.private && peer && <Alert tone="warning">{t('admin.federation.channels.privateWarning', { name: peer.name })}</Alert>}
        {error && <Alert>{error}</Alert>}
      </form>
    </Dialog>
  )
}

function AcceptDialog({ link, onClose, onAccepted }: { link: ChannelLink; onClose: () => void; onAccepted: (l: ChannelLink) => void }) {
  const { t } = useTranslation()
  const channels = useRealtime((s) => s.channels)
  const categories = Object.values(channels)
    .filter((c) => c.kind === 'category')
    .sort((a, b) => a.position - b.position)
  const [name, setName] = useState(link.remote_name)
  const [parentId, setParentId] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      onAccepted(await acceptChannel(link.id, { name: name.trim(), parent_id: parentId || null }))
    } catch (err) {
      setError(apiErrorText(err))
      setBusy(false)
    }
  }

  return (
    <Dialog
      title={t('admin.federation.channels.acceptTitle', { name: link.remote_name })}
      description={t('admin.federation.channels.acceptHint', { name: link.server_name })}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="federation-accept-form" busy={busy} disabled={!name.trim()}>
            {t('admin.federation.channels.accept')}
          </Button>
        </>
      }
    >
      <form id="federation-accept-form" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        {link.remote_topic && <p className="text-sm text-muted">{link.remote_topic}</p>}
        <TextField
          label={t('admin.federation.channels.localName')}
          hint={t('admin.federation.channels.localNameHint')}
          value={name}
          maxLength={100}
          onChange={(e) => setName(e.target.value)}
          data-autofocus
        />
        <SelectField
          label={t('admin.federation.channels.category')}
          value={parentId}
          onChange={(e) => setParentId(e.target.value)}
          options={[{ value: '', label: t('admin.federation.channels.noCategory') }, ...categories.map((c) => ({ value: c.id, label: c.name }))]}
        />
        {error && <Alert>{error}</Alert>}
      </form>
    </Dialog>
  )
}

function ShareState({ share }: { share: ChannelShare }) {
  const { t, i18n } = useTranslation()
  if (!share.subscribed) return <Tag tone="warning">{t('admin.federation.channels.waiting')}</Tag>
  return (
    <span className="flex max-w-64 flex-col items-start gap-1">
      {share.last_error ? <Tag tone="danger">{t('admin.federation.channels.failing')}</Tag> : <Tag tone="success">{t('admin.federation.active')}</Tag>}
      {share.last_error && (
        <span className="text-xs text-muted">
          {PEER_STATES.includes(share.last_error)
            ? t(`admin.federation.state.${share.last_error}`)
            : t('admin.federation.channels.failedCode', { code: share.last_error })}
        </span>
      )}
      {share.last_delivered_at && (
        <span className="text-xs text-faint">{t('admin.federation.channels.lastDelivery', { time: formatDateTime(share.last_delivered_at, i18n.language) })}</span>
      )}
    </span>
  )
}

function LinkState({ link }: { link: ChannelLink }) {
  const { t } = useTranslation()
  const local = useRealtime((s) => (link.channel_id ? s.channels[link.channel_id] : undefined))
  if (!link.channel_id) return <Tag tone="accent">{t('admin.federation.channels.offered')}</Tag>
  return (
    <span className="flex max-w-64 flex-col items-start gap-1">
      {link.offered ? <Tag tone="success">{t('admin.federation.active')}</Tag> : <Tag tone="warning">{t('admin.federation.channels.withdrawn')}</Tag>}
      {local && (
        <Link to={`/channels/${local.id}`} className="text-xs text-muted hover:underline">
          {t('admin.federation.channels.copy', { name: local.name })}
        </Link>
      )}
    </span>
  )
}

export function SharedChannelsSection({ peers, shares, links, onChanged }: { peers: FederationPeer[]; shares: ChannelShare[]; links: ChannelLink[]; onChanged: () => Promise<void> }) {
  const { t } = useTranslation()
  const [sharing, setSharing] = useState(false)
  const [accepting, setAccepting] = useState<ChannelLink | null>(null)
  const [unsharing, setUnsharing] = useState<ChannelShare | null>(null)
  const [leaving, setLeaving] = useState<ChannelLink | null>(null)
  const peerName = (id: string) => peers.find((p) => p.id === id)?.name ?? '?'
  const hasActive = peers.some((p) => p.status === 'active')

  const shareColumns: Column<ChannelShare>[] = [
    { key: 'channel', header: t('admin.federation.channels.channel'), render: (s) => <span className="font-medium">#{s.channel_name}</span> },
    { key: 'server', header: t('admin.federation.server'), render: (s) => peerName(s.peer_id) },
    { key: 'state', header: t('admin.federation.channels.state'), render: (s) => <ShareState share={s} /> },
    {
      key: 'actions',
      header: t('admin.users.actions'),
      srOnlyHeader: true,
      className: 'text-right whitespace-nowrap',
      render: (s) => (
        <IconButton
          icon="trash"
          size="sm"
          tone="danger"
          label={t('admin.federation.channels.unshareNamed', { name: s.channel_name, server: peerName(s.peer_id) })}
          onClick={() => setUnsharing(s)}
        />
      ),
    },
  ]

  const linkColumns: Column<ChannelLink>[] = [
    {
      key: 'channel',
      header: t('admin.federation.channels.channel'),
      render: (l) => (
        <span className="flex min-w-0 flex-col">
          <span className="font-medium">#{l.remote_name}</span>
          {l.remote_topic && <span className="max-w-72 truncate text-xs text-muted">{l.remote_topic}</span>}
        </span>
      ),
    },
    { key: 'server', header: t('admin.federation.server'), render: (l) => l.server_name },
    { key: 'state', header: t('admin.federation.channels.state'), render: (l) => <LinkState link={l} /> },
    {
      key: 'actions',
      header: t('admin.users.actions'),
      srOnlyHeader: true,
      className: 'text-right whitespace-nowrap',
      render: (l) =>
        l.channel_id ? (
          <IconButton icon="trash" size="sm" tone="danger" label={t('admin.federation.channels.leaveNamed', { name: l.remote_name })} onClick={() => setLeaving(l)} />
        ) : (
          <Button variant="secondary" onClick={() => setAccepting(l)}>
            {t('admin.federation.channels.accept')}
          </Button>
        ),
    },
  ]

  return (
    <>
      <Section
        title={t('admin.federation.channels.title')}
        description={t('admin.federation.channels.description')}
        actions={
          <Button variant="secondary" disabled={!hasActive} onClick={() => setSharing(true)}>
            <Icon name="globe" size={16} />
            {t('admin.federation.channels.shareTitle')}
          </Button>
        }
      >
        <div className="flex flex-col gap-2">
          <h4 className="text-sm font-semibold text-muted">{t('admin.federation.channels.sharedHere')}</h4>
          <DataTable
            label={t('admin.federation.channels.sharedHere')}
            rows={shares}
            columns={shareColumns}
            rowKey={(s) => s.id}
            empty={hasActive ? t('admin.federation.channels.noShares') : t('admin.federation.channels.needsConnection')}
          />
        </div>
        <div className="flex flex-col gap-2">
          <h4 className="text-sm font-semibold text-muted">{t('admin.federation.channels.offeredHere')}</h4>
          <DataTable label={t('admin.federation.channels.offeredHere')} rows={links} columns={linkColumns} rowKey={(l) => l.id} empty={t('admin.federation.channels.noOffers')} />
        </div>
      </Section>
      {sharing && (
        <ShareDialog
          peers={peers}
          shares={shares}
          onClose={() => setSharing(false)}
          onShared={() => {
            setSharing(false)
            toast('admin.federation.channels.shared', 'success')
            void onChanged()
          }}
        />
      )}
      {accepting && (
        <AcceptDialog
          link={accepting}
          onClose={() => setAccepting(null)}
          onAccepted={() => {
            setAccepting(null)
            toast('admin.federation.channels.accepted', 'success')
            void onChanged()
          }}
        />
      )}
      {unsharing && (
        <ConfirmDialog
          title={t('admin.federation.channels.unshareTitle')}
          message={t('admin.federation.channels.unshareText', { name: unsharing.channel_name, server: peerName(unsharing.peer_id) })}
          confirmLabel={t('admin.federation.channels.unshare')}
          onClose={() => setUnsharing(null)}
          onConfirm={async () => {
            await unshareChannel(unsharing.id)
            toast('admin.federation.channels.unshared', 'success')
            await onChanged()
          }}
        />
      )}
      {leaving && (
        <ConfirmDialog
          title={t('admin.federation.channels.leaveTitle')}
          message={t(leaving.offered ? 'admin.federation.channels.leaveText' : 'admin.federation.channels.leaveWithdrawnText', {
            name: leaving.remote_name,
            server: leaving.server_name,
          })}
          confirmLabel={t('admin.federation.channels.leave')}
          onClose={() => setLeaving(null)}
          onConfirm={async () => {
            await leaveChannel(leaving.id)
            toast('admin.federation.channels.left', 'success')
            await onChanged()
          }}
        />
      )}
    </>
  )
}

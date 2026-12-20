// Integrations: incoming webhooks (other services post into a channel by
// URL), bot accounts (scripts use the REST API with a token) and push
// credentials for the mobile apps. URLs and tokens are shown once, when
// created or reset.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { isApiError } from '../../api/errors'
import {
  createBot,
  createWebhook,
  deleteWebhook,
  listBots,
  listWebhooks,
  resetBotToken,
  resetWebhookToken,
  revokeBotToken,
  updateWebhook,
  type Bot,
  type Webhook,
} from '../../api/integrations'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Section, SelectField } from '../../components/form'
import { Icon } from '../../components/icons'
import { DataTable, type Column } from '../../components/Table'
import { Alert, Button, IconButton, Tag, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { formatDateTime } from '../../lib/format'
import { displayName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'
import { MobilePushSection } from './MobilePushSection'

const WEBHOOKS_KEY = ['admin', 'webhooks']
const BOTS_KEY = ['admin', 'bots']

/** A secret shown once, with a copy button and a usage example. */
function SecretDialog({
  title,
  text,
  label,
  value,
  example,
  onClose,
}: {
  title: string
  text: string
  label: string
  value: string
  example: string
  onClose: () => void
}) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value)
      setCopied(true)
    } catch {
      toast('admin.updates.copyFailed', 'error')
    }
  }
  return (
    <Dialog title={title} description={text} onClose={onClose} footer={<Button onClick={onClose}>{t('ui.close')}</Button>}>
      <div className="flex flex-col gap-3">
        <div className="flex items-stretch overflow-hidden rounded-md border border-border bg-surface-2">
          <input
            readOnly
            value={value}
            aria-label={label}
            className="min-w-0 flex-1 bg-transparent px-3 py-2 font-mono text-sm"
            onFocus={(e) => e.target.select()}
            data-autofocus
          />
          <button
            type="button"
            onClick={() => void copy()}
            className="flex items-center gap-1.5 border-l border-border px-3 text-sm text-muted hover:bg-surface-3 hover:text-text"
          >
            <Icon name={copied ? 'check' : 'copy'} size={16} />
            {copied ? t('ui.copied') : t('ui.copy')}
          </button>
        </div>
        <div className="flex flex-col gap-1">
          <span className="text-xs font-semibold tracking-wide text-muted uppercase">{t('admin.integrations.example')}</span>
          <pre className="overflow-x-auto rounded-md bg-surface-2 p-3 font-mono text-xs whitespace-pre-wrap break-all">{example}</pre>
        </div>
      </div>
    </Dialog>
  )
}

function useTextChannels() {
  const channels = useRealtime((s) => s.channels)
  return Object.values(channels)
    .filter((c) => c.kind === 'text')
    .sort((a, b) => a.name.localeCompare(b.name))
}

function WebhookDialog({ webhook, onClose, onSaved }: { webhook: Webhook | null; onClose: () => void; onSaved: (url: string | null) => void }) {
  const { t } = useTranslation()
  const channels = useTextChannels()
  const [name, setName] = useState(webhook?.name ?? '')
  const [channelId, setChannelId] = useState(webhook?.channel_id ?? channels[0]?.id ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      const input = { name: name.trim(), channel_id: channelId }
      if (webhook) {
        await updateWebhook(webhook.id, input)
        onSaved(null)
      } else {
        const created = await createWebhook(input)
        onSaved(created.url)
      }
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
      setBusy(false)
    }
  }
  const fieldError = (f: string) => (error?.field === f ? error.text : null)
  const title = webhook ? t('admin.integrations.editWebhook') : t('admin.integrations.createWebhook')
  return (
    <Dialog
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="webhook-form" busy={busy}>
            {webhook ? t('ui.save') : t('admin.integrations.create')}
          </Button>
        </>
      }
    >
      <form id="webhook-form" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        <TextField
          label={t('admin.integrations.name')}
          value={name}
          maxLength={32}
          hint={t('admin.integrations.webhookNameHint')}
          error={fieldError('name')}
          onChange={(e) => setName(e.target.value)}
          data-autofocus
        />
        <SelectField
          label={t('admin.integrations.channel')}
          value={channelId}
          error={fieldError('channel_id')}
          onChange={(e) => setChannelId(e.target.value)}
          options={channels.map((c) => ({ value: c.id, label: `# ${c.name}` }))}
        />
        {error && !error.field && <Alert>{error.text}</Alert>}
      </form>
    </Dialog>
  )
}

function WebhooksSection() {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const webhooks = useQuery({ queryKey: WEBHOOKS_KEY, queryFn: listWebhooks })
  const channels = useRealtime((s) => s.channels)
  const users = useRealtime((s) => s.users)
  const [editing, setEditing] = useState<Webhook | 'new' | null>(null)
  const [resetting, setResetting] = useState<Webhook | null>(null)
  const [deleting, setDeleting] = useState<Webhook | null>(null)
  const [secret, setSecret] = useState<string | null>(null)
  const refresh = () => qc.invalidateQueries({ queryKey: WEBHOOKS_KEY })

  const columns: Column<Webhook>[] = [
    { key: 'name', header: t('admin.integrations.name'), render: (w) => <span className="font-medium">{w.name}</span> },
    { key: 'channel', header: t('admin.integrations.channel'), render: (w) => `# ${channels[w.channel_id]?.name ?? '–'}` },
    {
      key: 'used',
      header: t('admin.integrations.lastUsed'),
      className: 'whitespace-nowrap',
      render: (w) => (w.last_used_at ? formatDateTime(w.last_used_at, i18n.language) : t('admin.integrations.never')),
    },
    {
      key: 'creator',
      header: t('admin.integrations.createdBy'),
      render: (w) => (
        <span className="flex flex-col">
          <span>{w.created_by ? displayName(users[w.created_by]) : '–'}</span>
          <span className="text-xs text-muted">{formatDateTime(w.created_at, i18n.language)}</span>
        </span>
      ),
    },
    {
      key: 'actions',
      header: t('admin.users.actions'),
      srOnlyHeader: true,
      className: 'text-right whitespace-nowrap',
      render: (w) => (
        <span className="inline-flex gap-1">
          <IconButton icon="edit" size="sm" label={t('admin.integrations.editNamed', { name: w.name })} onClick={() => setEditing(w)} />
          <IconButton icon="refresh" size="sm" label={t('admin.integrations.resetUrlNamed', { name: w.name })} onClick={() => setResetting(w)} />
          <IconButton icon="trash" size="sm" tone="danger" label={t('admin.integrations.deleteNamed', { name: w.name })} onClick={() => setDeleting(w)} />
        </span>
      ),
    },
  ]

  return (
    <Section
      title={t('admin.integrations.webhooks')}
      description={t('admin.integrations.webhooksHint')}
      actions={
        <Button variant="secondary" onClick={() => setEditing('new')}>
          <Icon name="plus" size={16} />
          {t('admin.integrations.createWebhook')}
        </Button>
      }
    >
      {webhooks.isError && <Alert>{apiErrorText(webhooks.error)}</Alert>}
      <DataTable
        label={t('admin.integrations.webhooks')}
        rows={webhooks.data ?? []}
        columns={columns}
        rowKey={(w) => w.id}
        loading={webhooks.isLoading}
        empty={t('admin.integrations.noWebhooks')}
      />
      {editing && (
        <WebhookDialog
          webhook={editing === 'new' ? null : editing}
          onClose={() => setEditing(null)}
          onSaved={(url) => {
            setEditing(null)
            if (url) setSecret(url)
            else toast('admin.integrations.saved', 'success')
            void refresh()
          }}
        />
      )}
      {resetting && (
        <ConfirmDialog
          title={t('admin.integrations.resetUrlTitle')}
          message={t('admin.integrations.resetUrlText', { name: resetting.name })}
          confirmLabel={t('admin.integrations.resetUrl')}
          onClose={() => setResetting(null)}
          onConfirm={async () => {
            const res = await resetWebhookToken(resetting.id)
            setSecret(res.url)
          }}
        />
      )}
      {deleting && (
        <ConfirmDialog
          title={t('admin.integrations.deleteWebhookTitle')}
          message={t('admin.integrations.deleteWebhookText', { name: deleting.name })}
          confirmLabel={t('admin.integrations.delete')}
          onClose={() => setDeleting(null)}
          onConfirm={async () => {
            await deleteWebhook(deleting.id)
            toast('admin.integrations.deleted', 'success')
            await refresh()
          }}
        />
      )}
      {secret && (
        <SecretDialog
          title={t('admin.integrations.webhookUrlTitle')}
          text={t('admin.integrations.webhookUrlText')}
          label={t('admin.integrations.webhookUrl')}
          value={secret}
          example={`curl -X POST -H 'Content-Type: application/json' \\\n  -d '{"content": "Hello from a webhook"}' \\\n  '${secret}'`}
          onClose={() => setSecret(null)}
        />
      )}
    </Section>
  )
}

function CreateBotDialog({ onClose, onCreated }: { onClose: () => void; onCreated: (token: string) => void }) {
  const { t } = useTranslation()
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      const res = await createBot({ username: username.trim(), display_name: displayName.trim() || undefined })
      onCreated(res.token)
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
      setBusy(false)
    }
  }
  const fieldError = (f: string) => (error?.field === f ? error.text : null)
  return (
    <Dialog
      title={t('admin.integrations.createBot')}
      description={t('admin.integrations.createBotHint')}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="bot-form" busy={busy}>
            {t('admin.integrations.create')}
          </Button>
        </>
      }
    >
      <form id="bot-form" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        <TextField
          label={t('admin.integrations.username')}
          value={username}
          maxLength={32}
          hint={t('admin.integrations.usernameHint')}
          error={fieldError('username')}
          onChange={(e) => setUsername(e.target.value)}
          autoComplete="off"
          data-autofocus
        />
        <TextField
          label={t('admin.integrations.displayName')}
          value={displayName}
          maxLength={64}
          error={fieldError('display_name')}
          onChange={(e) => setDisplayName(e.target.value)}
          autoComplete="off"
        />
        {error && !error.field && <Alert>{error.text}</Alert>}
      </form>
    </Dialog>
  )
}

function BotsSection() {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const bots = useQuery({ queryKey: BOTS_KEY, queryFn: listBots })
  const [creating, setCreating] = useState(false)
  const [resetting, setResetting] = useState<Bot | null>(null)
  const [revoking, setRevoking] = useState<Bot | null>(null)
  const [secret, setSecret] = useState<string | null>(null)
  const refresh = () => qc.invalidateQueries({ queryKey: BOTS_KEY })
  const name = (b: Bot) => b.display_name || b.username

  const columns: Column<Bot>[] = [
    {
      key: 'bot',
      header: t('admin.integrations.bot'),
      render: (b) => (
        <span className="flex flex-col">
          <span className="font-medium">{name(b)}</span>
          <span className="text-xs text-muted">@{b.username}</span>
        </span>
      ),
    },
    {
      key: 'state',
      header: t('admin.integrations.state'),
      render: (b) =>
        b.account_status !== 'active' ? (
          <Tag tone="danger">{t('admin.integrations.disabled')}</Tag>
        ) : b.has_token ? (
          <Tag tone="success">{t('admin.integrations.active')}</Tag>
        ) : (
          <Tag>{t('admin.integrations.noToken')}</Tag>
        ),
    },
    {
      key: 'used',
      header: t('admin.integrations.lastUsed'),
      className: 'whitespace-nowrap',
      render: (b) => (b.last_used_at ? formatDateTime(b.last_used_at, i18n.language) : t('admin.integrations.never')),
    },
    {
      key: 'actions',
      header: t('admin.users.actions'),
      srOnlyHeader: true,
      className: 'text-right whitespace-nowrap',
      render: (b) => (
        <span className="inline-flex gap-1">
          <IconButton icon="key" size="sm" label={t('admin.integrations.newTokenNamed', { name: name(b) })} onClick={() => setResetting(b)} />
          {b.has_token && (
            <IconButton icon="ban" size="sm" tone="danger" label={t('admin.integrations.revokeNamed', { name: name(b) })} onClick={() => setRevoking(b)} />
          )}
        </span>
      ),
    },
  ]

  const origin = window.location.origin
  return (
    <Section
      title={t('admin.integrations.bots')}
      description={t('admin.integrations.botsHint')}
      actions={
        <Button variant="secondary" onClick={() => setCreating(true)}>
          <Icon name="plus" size={16} />
          {t('admin.integrations.createBot')}
        </Button>
      }
    >
      {bots.isError && <Alert>{apiErrorText(bots.error)}</Alert>}
      <DataTable
        label={t('admin.integrations.bots')}
        rows={bots.data ?? []}
        columns={columns}
        rowKey={(b) => b.user_id}
        loading={bots.isLoading}
        empty={t('admin.integrations.noBots')}
      />
      {creating && (
        <CreateBotDialog
          onClose={() => setCreating(false)}
          onCreated={(token) => {
            setCreating(false)
            setSecret(token)
            void refresh()
          }}
        />
      )}
      {resetting && (
        <ConfirmDialog
          title={t('admin.integrations.newTokenTitle')}
          message={t('admin.integrations.newTokenText', { name: name(resetting) })}
          confirmLabel={t('admin.integrations.newToken')}
          tone="primary"
          onClose={() => setResetting(null)}
          onConfirm={async () => {
            const res = await resetBotToken(resetting.user_id)
            setSecret(res.token)
            await refresh()
          }}
        />
      )}
      {revoking && (
        <ConfirmDialog
          title={t('admin.integrations.revokeTitle')}
          message={t('admin.integrations.revokeText', { name: name(revoking) })}
          confirmLabel={t('admin.integrations.revoke')}
          onClose={() => setRevoking(null)}
          onConfirm={async () => {
            await revokeBotToken(revoking.user_id)
            toast('admin.integrations.revoked', 'success')
            await refresh()
          }}
        />
      )}
      {secret && (
        <SecretDialog
          title={t('admin.integrations.botTokenTitle')}
          text={t('admin.integrations.botTokenText')}
          label={t('admin.integrations.botToken')}
          value={secret}
          example={`curl -X POST -H 'Authorization: Bot ${secret}' -H 'Content-Type: application/json' \\\n  -d '{"content": "Hello from a bot"}' \\\n  '${origin}/api/channels/<channel id>/messages'`}
          onClose={() => setSecret(null)}
        />
      )}
    </Section>
  )
}

export function IntegrationsPage() {
  const { t } = useTranslation()
  return (
    <SectionGuard section="integrations">
      <AdminPage title={t('admin.sections.integrations')} description={t('admin.integrations.description')}>
        <WebhooksSection />
        <BotsSection />
        <MobilePushSection />
      </AdminPage>
    </SectionGuard>
  )
}

// Create and edit channels and categories: general settings with the
// "private" switch, voice options (bitrate, stereo, music mode, video, E2EE,
// push-to-talk, limit, password) and permission rules for everyone, roles
// and members (OverwritesEditor).

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import {
  createChannel,
  deleteChannel,
  getOverwrites,
  putOverwrites,
  updateChannel,
  type ChannelInput,
  type ChannelOverwrites,
  type Overwrite,
} from '../../api/chat'
import { Permission, hasPermission } from '../../api/permissions'
import type { ChannelKind, ChannelView } from '../../api/types'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Checkbox, SelectField, Slider, Switch } from '../../components/form'
import { Icon } from '../../components/icons'
import { Tabs } from '../../components/Tabs'
import { Alert, Button, Spinner, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { useAdminRoles } from '../admin/useAdminRoles'
import { ALL_PERMISSIONS, canView, channelPermissions, compact, isPrivateList } from './access'
import { OverwritesEditor } from './OverwritesEditor'
import { PrivateAccess } from './PrivateAccess'


const SLOWMODE = [0, 5, 10, 30, 60, 120, 300, 900, 3600, 21600]

interface Draft {
  kind: ChannelKind
  name: string
  topic: string
  parentId: string
  slowmode: number
  retention: string
  bitrateKbps: number
  stereo: boolean
  musicMode: boolean
  video: boolean
  e2ee: boolean
  forcePtt: boolean
  afk: boolean
  maxParticipants: string
  password: string
  removePassword: boolean
  temporary: boolean
}

function draftFrom(c: ChannelView | undefined, parentId: string | null, kind: ChannelKind, temporary: boolean): Draft {
  return {
    kind: c?.kind ?? kind,
    name: c?.name ?? '',
    topic: c?.topic ?? '',
    parentId: c ? (c.parent_id ?? '') : (parentId ?? ''),
    slowmode: c?.slowmode_seconds ?? 0,
    retention: c?.retention_days ? String(c.retention_days) : '',
    bitrateKbps: c ? Math.round(c.audio_bitrate / 1000) : 64,
    stereo: c?.audio_stereo ?? false,
    musicMode: c?.audio_music_mode ?? false,
    video: c?.video_enabled ?? true,
    e2ee: c?.e2ee_enabled ?? false,
    forcePtt: c?.force_push_to_talk ?? false,
    afk: c?.is_afk ?? false,
    maxParticipants: c?.max_participants ? String(c.max_participants) : '',
    password: '',
    removePassword: false,
    temporary: c?.is_temporary ?? temporary,
  }
}

function positiveInt(value: string): number | null {
  if (!/^\d+$/.test(value.trim())) return null
  const n = Number(value)
  return n > 0 ? n : null
}

export type ChannelDialogTab = 'general' | 'voice' | 'permissions'
type Tab = ChannelDialogTab

export interface ChannelDialogProps {
  channelId?: string
  parentId?: string | null
  kind?: ChannelKind
  temporary?: boolean
  /** Tab to open first (editing only). */
  tab?: ChannelDialogTab
  onClose: () => void
}

const NO_OVERWRITES: ChannelOverwrites = { overwrites: [], inherited: [] }

export function ChannelDialog({ channelId, parentId = null, kind = 'text', temporary = false, tab: initialTab = 'general', onClose }: ChannelDialogProps) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const channel = useRealtime((s) => (channelId ? s.channels[channelId] : undefined))
  const channels = useRealtime((s) => s.channels)
  const basePerms = useRealtime((s) => s.permissions)
  const selfId = useRealtime((s) => s.selfId)
  const self = useRealtime((s) => s.users[s.selfId ?? ''])
  const editing = !!channelId
  const [draft, setDraft] = useState<Draft>(() => draftFrom(channel, parentId, kind, temporary))
  const [tab, setTab] = useState<Tab>(editing ? initialTab : 'general')
  const [overwrites, setOverwrites] = useState<Overwrite[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const manages = (perms: number) => hasPermission(perms, Permission.ManageChannels)
  // Creating needs MANAGE_CHANNELS where the channel goes: in the category it
  // is created in, or server-wide at the top level.
  const manager = editing
    ? manages(channel?.permissions ?? 0)
    : parentId
      ? manages(channels[parentId]?.permissions ?? 0)
      : manages(basePerms)
  const admin = hasPermission(basePerms, Permission.Administrator)
  const owner = !!channel && channel.is_temporary && channel.owner_id === selfId
  const tempOnly = !editing && !manager
  const canEditOverwrites = manager && !tempOnly && hasPermission(basePerms, Permission.ManageRoles)
  const parentOf = draft.kind === 'category' ? '' : draft.parentId
  const overwritesQuery = useQuery({
    queryKey: ['overwrites', channelId ?? `new:${parentOf}`],
    queryFn: async (): Promise<ChannelOverwrites> => {
      if (channelId) return getOverwrites(channelId)
      // A new channel inherits the rules of its category.
      const parent = await getOverwrites(parentOf)
      const p = channels[parentOf]
      return { overwrites: [], inherited: [...parent.inherited, { channel_id: parentOf, name: p?.name ?? '', kind: p?.kind ?? 'category', overwrites: parent.overwrites }] }
    },
    enabled: canEditOverwrites && (editing || !!parentOf),
  })
  const rolesQuery = useAdminRoles(canEditOverwrites)

  if (editing && !channel) return null

  const set = <K extends keyof Draft>(key: K, value: Draft[K]) => setDraft((d) => ({ ...d, [key]: value }))
  const isVoice = draft.kind === 'voice'
  const categories = Object.values(channels)
    .filter((c) => c.kind === 'category' && (manages(c.permissions) || c.id === draft.parentId))
    .sort((a, b) => a.position - b.position || a.name.localeCompare(b.name))
  const data = editing || parentOf ? overwritesQuery.data : NO_OVERWRITES
  const current = overwrites ?? data?.overwrites ?? []
  const parents = data?.inherited ?? []
  const rolePerms = rolesQuery.data ? Object.fromEntries(rolesQuery.data.roles.map((r) => [r.id, r.permissions])) : undefined
  // Only bits the editor holds where the rules apply can be changed.
  const ownPerms = admin ? ALL_PERMISSIONS : editing ? (channel?.permissions ?? 0) : parentOf ? (channels[parentOf]?.permissions ?? 0) : basePerms
  const parentChannel = parentOf ? channels[parentOf] : undefined

  /** Returns an error text when saving would take the editor's own access away. */
  const lockout = (): string | null => {
    if (admin || !overwrites || !rolePerms || !self || !selfId) return null
    const subject = { userId: selfId, roleIds: self.role_ids }
    const levels = [...parents.map((p) => p.overwrites), compact(overwrites)]
    const ok = canView(subject, rolePerms, levels) && manages(channelPermissions(subject, rolePerms, levels))
    return ok ? null : t('channels.errors.lockout')
  }

  const build = (): ChannelInput | string => {
    const name = draft.name.trim()
    if (!name) return t('channels.errors.name')
    const input: ChannelInput = {}
    const maxP = draft.maxParticipants.trim() ? positiveInt(draft.maxParticipants) : null
    if (draft.maxParticipants.trim() && maxP === null) return t('channels.errors.maxParticipants')
    const retention = draft.retention.trim() ? positiveInt(draft.retention) : null
    if (draft.retention.trim() && retention === null) return t('channels.errors.retention')
    const changed = <K extends keyof ChannelView>(key: K, value: ChannelView[K]) => !channel || channel[key] !== value

    if (!editing) input.kind = draft.kind
    if (changed('name', name)) input.name = name
    if (draft.kind !== 'category') {
      const topic = draft.topic.trim()
      if (changed('topic', topic || null)) input.topic = topic
      if (manager) {
        if (draft.parentId && changed('parent_id', draft.parentId)) input.parent_id = draft.parentId
        else if (!draft.parentId && editing && channel?.parent_id) input.clear_parent = true
      }
    }
    if (draft.kind === 'text' && manager) {
      if (changed('slowmode_seconds', draft.slowmode)) input.slowmode_seconds = draft.slowmode
    }
    if (draft.kind !== 'category' && manager) {
      if (retention !== null && changed('retention_days', retention)) input.retention_days = retention
      else if (retention === null && editing && channel?.retention_days) input.clear_retention_days = true
    }
    if (isVoice) {
      const bitrate = draft.bitrateKbps * 1000
      if (changed('audio_bitrate', bitrate)) input.audio_bitrate = bitrate
      if (changed('audio_stereo', draft.stereo)) input.audio_stereo = draft.stereo
      if (changed('audio_music_mode', draft.musicMode)) input.audio_music_mode = draft.musicMode
      if (changed('video_enabled', draft.video)) input.video_enabled = draft.video
      if (changed('e2ee_enabled', draft.e2ee)) input.e2ee_enabled = draft.e2ee
      if (changed('force_push_to_talk', draft.forcePtt)) input.force_push_to_talk = draft.forcePtt
      if (manages(basePerms) && changed('is_afk', draft.afk)) input.is_afk = draft.afk
      if (maxP !== null && changed('max_participants', maxP)) input.max_participants = maxP
      else if (maxP === null && editing && channel?.max_participants) input.clear_max_participants = true
      if (draft.password) input.password = draft.password
      else if (draft.removePassword && channel?.has_password) input.password = ''
      if (!editing && (draft.temporary || tempOnly)) input.temporary = true
    }
    return input
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const input = build()
    if (typeof input === 'string') {
      setError(input)
      setTab('general')
      return
    }
    const locked = lockout()
    if (locked) {
      setError(locked)
      return
    }
    setBusy(true)
    setError(null)
    try {
      if (editing && channel) {
        if (Object.keys(input).length > 0) await updateChannel(channel.id, input)
        if (overwrites) {
          await putOverwrites(channel.id, compact(overwrites))
          void queryClient.invalidateQueries({ queryKey: ['overwrites'] })
        }
        toast('channels.saved', 'success')
        onClose()
      } else {
        const created = await createChannel({ ...input, kind: draft.kind, name: draft.name.trim() })
        const rules = overwrites ? compact(overwrites) : []
        if (rules.length > 0) {
          try {
            await putOverwrites(created.id, rules)
          } catch (err) {
            // The channel exists already; say so instead of creating it twice.
            toast('channels.permissionsNotSaved', 'error', { reason: apiErrorText(err) })
          }
        }
        onClose()
        if (created.kind !== 'category') navigate(`/channels/${created.id}`)
      }
    } catch (err) {
      setError(apiErrorText(err))
      setBusy(false)
    }
  }

  const tabs = [
    { id: 'general' as const, label: t('channels.tabs.general') },
    { id: 'voice' as const, label: t('channels.tabs.voice'), hidden: !isVoice },
    { id: 'permissions' as const, label: t('channels.tabs.permissions'), hidden: !canEditOverwrites },
  ]

  return (
    <Dialog
      title={editing ? t('channels.editTitle', { name: channel?.name ?? '' }) : t('channels.createTitle')}
      onClose={onClose}
      size="lg"
      flush
    >
      <form onSubmit={submit} className="flex h-full min-h-[24rem] flex-col">
        <Tabs label={t('channels.tabs.label')} tabs={tabs} value={tab} onChange={setTab} className="flex-1 px-5">
          <div className="flex flex-col gap-4 py-4">
            {tab === 'general' && (
              <>
                {!editing && !tempOnly && (
                  <fieldset className="flex flex-col gap-2">
                    <legend className="mb-1 text-xs font-semibold tracking-wide text-muted uppercase">{t('channels.kind')}</legend>
                    <div className="grid grid-cols-3 gap-2">
                      {(['text', 'voice', 'category'] as const)
                        .filter((k) => k !== 'category' || manages(basePerms))
                        .map((k) => (
                          <label
                            key={k}
                            className={`flex cursor-pointer items-center gap-2 rounded-md border px-3 py-2 text-sm ${draft.kind === k ? 'border-accent bg-accent/10' : 'border-border hover:bg-surface-2'}`}
                          >
                            <input type="radio" name="kind" value={k} checked={draft.kind === k} onChange={() => set('kind', k)} className="accent-accent" />
                            <Icon name={k === 'text' ? 'hash' : k === 'voice' ? 'volume' : 'list'} size={16} />
                            {t(`channels.kinds.${k}`)}
                          </label>
                        ))}
                    </div>
                  </fieldset>
                )}
                {tempOnly && <Alert tone="info">{t('channels.temporaryInfo')}</Alert>}
                <TextField label={t('channels.name')} value={draft.name} maxLength={100} onChange={(e) => set('name', e.target.value)} required data-autofocus />
                {draft.kind !== 'category' && (
                  <TextField label={t('channels.topic')} value={draft.topic} maxLength={1024} onChange={(e) => set('topic', e.target.value)} />
                )}
                {draft.kind !== 'category' && manager && (
                  <SelectField
                    label={t('channels.category')}
                    value={draft.parentId}
                    onChange={(e) => {
                      set('parentId', e.target.value)
                      // The rules shown below belong to the old category.
                      if (!editing) setOverwrites(null)
                    }}
                    options={[
                      ...(manages(basePerms) || !draft.parentId ? [{ value: '', label: t('channels.noCategory') }] : []),
                      ...categories.map((c) => ({ value: c.id, label: c.name })),
                      ...(draft.parentId && channels[draft.parentId]?.kind !== 'category'
                        ? [{ value: draft.parentId, label: channels[draft.parentId]?.name ?? '' }]
                        : []),
                    ]}
                  />
                )}
                {canEditOverwrites && data && (
                  <PrivateAccess kind={draft.kind} value={current} onChange={setOverwrites} adminRoles={rolesQuery.data?.roles} />
                )}
                {canEditOverwrites && !data && overwritesQuery.isPending && <Spinner label={t('app.loading')} />}
                {!canEditOverwrites && channel?.private && <Alert tone="info">{t('channels.private.readOnly')}</Alert>}
                {parentChannel?.private && !isPrivateList(current) && (
                  <Alert tone="info">{t('channels.private.inherited', { name: parentChannel.name })}</Alert>
                )}
                {draft.kind === 'text' && manager && (
                  <SelectField
                    label={t('channels.slowmode')}
                    value={String(draft.slowmode)}
                    onChange={(e) => set('slowmode', Number(e.target.value))}
                    options={(SLOWMODE.includes(draft.slowmode) ? SLOWMODE : [...SLOWMODE, draft.slowmode].sort((a, b) => a - b)).map((s) => ({
                      value: String(s),
                      label: s === 0 ? t('channels.slowmodeOff') : t('channels.seconds', { count: s }),
                    }))}
                  />
                )}
                {draft.kind !== 'category' && manager && (
                  <TextField
                    label={t('channels.retention')}
                    hint={t('channels.retentionHint')}
                    inputMode="numeric"
                    value={draft.retention}
                    onChange={(e) => set('retention', e.target.value)}
                  />
                )}
                {!editing && isVoice && manager && hasPermission(basePerms, Permission.CreateTempChannels) && (
                  <Switch label={t('channels.temporary')} description={t('channels.temporaryHint')} checked={draft.temporary} onChange={(v) => set('temporary', v)} />
                )}
              </>
            )}
            {tab === 'voice' && isVoice && (
              <>
                <Slider
                  label={t('channels.bitrate')}
                  min={16}
                  max={320}
                  step={8}
                  value={draft.bitrateKbps}
                  display={`${draft.bitrateKbps} kbit/s`}
                  hint={t('channels.bitrateHint')}
                  onChange={(v) => set('bitrateKbps', v)}
                />
                <Switch label={t('channels.stereo')} description={t('channels.stereoHint')} checked={draft.stereo} onChange={(v) => set('stereo', v)} />
                <Switch label={t('channels.musicMode')} description={t('channels.musicModeHint')} checked={draft.musicMode} onChange={(v) => set('musicMode', v)} />
                <Switch label={t('channels.video')} description={t('channels.videoHint')} checked={draft.video} onChange={(v) => set('video', v)} />
                <Switch label={t('channels.e2ee')} description={t('channels.e2eeHint')} checked={draft.e2ee} onChange={(v) => set('e2ee', v)} />
                <Switch label={t('channels.forcePtt')} description={t('channels.forcePttHint')} checked={draft.forcePtt} onChange={(v) => set('forcePtt', v)} />
                {manages(basePerms) && (owner || !draft.temporary) && (
                  <Switch label={t('channels.afk')} description={t('channels.afkHint')} checked={draft.afk} onChange={(v) => set('afk', v)} />
                )}
                <TextField
                  label={t('channels.maxParticipants')}
                  hint={t('channels.maxParticipantsHint')}
                  inputMode="numeric"
                  value={draft.maxParticipants}
                  onChange={(e) => set('maxParticipants', e.target.value)}
                />
                <TextField
                  label={channel?.has_password ? t('channels.newPassword') : t('channels.password')}
                  hint={t('channels.passwordHint')}
                  type="password"
                  autoComplete="new-password"
                  value={draft.password}
                  maxLength={128}
                  onChange={(e) => set('password', e.target.value)}
                />
                {channel?.has_password && (
                  <Checkbox label={t('channels.removePassword')} checked={draft.removePassword} onChange={(v) => set('removePassword', v)} disabled={!!draft.password} />
                )}
              </>
            )}
            {tab === 'permissions' && canEditOverwrites && (
              <>
                {overwritesQuery.isPending && (editing || !!parentOf) && <Spinner label={t('app.loading')} />}
                {overwritesQuery.isError && <Alert>{apiErrorText(overwritesQuery.error)}</Alert>}
                {data && (
                  <OverwritesEditor kind={draft.kind} value={current} onChange={setOverwrites} parents={parents} ownPerms={ownPerms} rolePerms={rolePerms} />
                )}
              </>
            )}
          </div>
        </Tabs>
        {error && (
          <div className="px-5 pb-3">
            <Alert>{error}</Alert>
          </div>
        )}
        <footer className="flex justify-end gap-2 border-t border-border bg-surface-2 px-5 py-3">
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" busy={busy}>
            {editing ? t('ui.save') : t('channels.create')}
          </Button>
        </footer>
      </form>
    </Dialog>
  )
}

/** Confirms and deletes a channel (sub-channels and messages are removed too). */
export function DeleteChannelDialog({ channelId, onClose }: { channelId: string; onClose: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const channel = useRealtime((s) => s.channels[channelId])
  if (!channel) return null
  return (
    <ConfirmDialog
      title={t('channels.deleteTitle', { name: channel.name })}
      message={t(channel.kind === 'category' ? 'channels.deleteCategoryText' : 'channels.deleteText')}
      confirmLabel={t('channels.delete')}
      onClose={onClose}
      onConfirm={async () => {
        await deleteChannel(channel.id)
        if (window.location.pathname === `/channels/${channel.id}`) navigate('/')
      }}
    />
  )
}

// Create and edit channels: general settings, voice options (bitrate,
// stereo, music mode, video, E2EE, push-to-talk, limit, password) and
// permission overwrites for roles and users.

import { useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { createChannel, deleteChannel, getOverwrites, putOverwrites, updateChannel, type ChannelInput, type Overwrite } from '../../api/chat'
import { CHANNEL_OVERWRITE_BITS, PERMISSION_NAMES, Permission, bitValue, hasPermission } from '../../api/permissions'
import type { ChannelKind, ChannelView } from '../../api/types'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Checkbox, SelectField, Slider, Switch } from '../../components/form'
import { Icon } from '../../components/icons'
import { Tabs } from '../../components/Tabs'
import { Alert, Button, IconButton, Spinner, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { roleColor } from '../../lib/format'
import { displayName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'

type Tab = 'general' | 'voice' | 'permissions'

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

export interface ChannelDialogProps {
  channelId?: string
  parentId?: string | null
  kind?: ChannelKind
  temporary?: boolean
  onClose: () => void
}

export function ChannelDialog({ channelId, parentId = null, kind = 'text', temporary = false, onClose }: ChannelDialogProps) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const channel = useRealtime((s) => (channelId ? s.channels[channelId] : undefined))
  const channels = useRealtime((s) => s.channels)
  const basePerms = useRealtime((s) => s.permissions)
  const selfId = useRealtime((s) => s.selfId)
  const editing = !!channelId
  const [draft, setDraft] = useState<Draft>(() => draftFrom(channel, parentId, kind, temporary))
  const [tab, setTab] = useState<Tab>('general')
  const [overwrites, setOverwrites] = useState<Overwrite[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const manager = editing ? hasPermission(channel?.permissions ?? 0, Permission.ManageChannels) : hasPermission(basePerms, Permission.ManageChannels)
  const owner = !!channel && channel.is_temporary && channel.owner_id === selfId
  const canEditOverwrites = editing && manager && hasPermission(basePerms, Permission.ManageRoles) && channel?.kind !== undefined
  const tempOnly = !editing && !manager
  const overwritesQuery = useQuery({
    queryKey: ['overwrites', channelId],
    queryFn: () => getOverwrites(channelId ?? ''),
    enabled: canEditOverwrites,
  })

  if (editing && !channel) return null

  const set = <K extends keyof Draft>(key: K, value: Draft[K]) => setDraft((d) => ({ ...d, [key]: value }))
  const isVoice = draft.kind === 'voice'
  const categories = Object.values(channels)
    .filter((c) => c.kind === 'category')
    .sort((a, b) => a.position - b.position || a.name.localeCompare(b.name))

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
      if (manager && changed('is_afk', draft.afk)) input.is_afk = draft.afk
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
    setBusy(true)
    setError(null)
    try {
      if (editing && channel) {
        if (Object.keys(input).length > 0) await updateChannel(channel.id, input)
        if (overwrites) await putOverwrites(channel.id, overwrites)
        toast('channels.saved', 'success')
        onClose()
      } else {
        const created = await createChannel({ ...input, kind: draft.kind, name: draft.name.trim() })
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
                      {(['text', 'voice', 'category'] as const).map((k) => (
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
                    onChange={(e) => set('parentId', e.target.value)}
                    options={[
                      { value: '', label: t('channels.noCategory') },
                      ...categories.map((c) => ({ value: c.id, label: c.name })),
                      ...(draft.parentId && channels[draft.parentId]?.kind !== 'category'
                        ? [{ value: draft.parentId, label: channels[draft.parentId]?.name ?? '' }]
                        : []),
                    ]}
                  />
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
                {manager && (owner || !draft.temporary) && (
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
                {overwritesQuery.isPending && <Spinner label={t('app.loading')} />}
                {overwritesQuery.isError && <Alert>{apiErrorText(overwritesQuery.error)}</Alert>}
                {overwritesQuery.data && (
                  <OverwritesEditor value={overwrites ?? overwritesQuery.data} onChange={setOverwrites} basePerms={basePerms} />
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

type Choice = 'allow' | 'inherit' | 'deny'

function choiceOf(o: Overwrite, bit: number): Choice {
  const v = bitValue(bit)
  if (o.allow & v) return 'allow'
  if (o.deny & v) return 'deny'
  return 'inherit'
}

function withChoice(o: Overwrite, bit: number, choice: Choice): Overwrite {
  const v = bitValue(bit)
  const allow = choice === 'allow' ? o.allow | v : o.allow & ~v
  const deny = choice === 'deny' ? o.deny | v : o.deny & ~v
  return { ...o, allow, deny }
}

function targetKey(o: Overwrite): string {
  return o.role_id ? `r:${o.role_id}` : `u:${o.user_id}`
}

/** Per-channel permission overwrites for roles and users. */
function OverwritesEditor({ value, onChange, basePerms }: { value: Overwrite[]; onChange: (v: Overwrite[]) => void; basePerms: number }) {
  const { t } = useTranslation()
  const roles = useRealtime((s) => s.roles)
  const users = useRealtime((s) => s.users)
  const [selected, setSelected] = useState<string | null>(value[0] ? targetKey(value[0]) : null)
  const [adding, setAdding] = useState('')
  const admin = hasPermission(basePerms, Permission.Administrator)
  const current = value.find((o) => targetKey(o) === selected) ?? null

  const label = (o: Overwrite) => (o.role_id ? (roles[o.role_id]?.name ?? t('channels.unknownRole')) : displayName(users[o.user_id ?? '']))
  const used = new Set(value.map(targetKey))
  const roleOptions = Object.values(roles)
    .sort((a, b) => b.position - a.position)
    .filter((r) => !used.has(`r:${r.id}`))
    .map((r) => ({ value: `r:${r.id}`, label: t('channels.roleOption', { name: r.name }) }))
  const userOptions = Object.values(users)
    .sort((a, b) => displayName(a).localeCompare(displayName(b)))
    .filter((u) => !used.has(`u:${u.id}`))
    .slice(0, 200)
    .map((u) => ({ value: `u:${u.id}`, label: t('channels.userOption', { name: displayName(u) }) }))

  const add = () => {
    if (!adding) return
    const [kind, id] = adding.split(':', 2)
    const o: Overwrite = kind === 'r' ? { role_id: id, allow: 0, deny: 0 } : { user_id: id, allow: 0, deny: 0 }
    onChange([...value, o])
    setSelected(adding)
    setAdding('')
  }

  const update = (next: Overwrite) => onChange(value.map((o) => (targetKey(o) === targetKey(next) ? next : o)))
  const remove = (key: string) => {
    onChange(value.filter((o) => targetKey(o) !== key))
    if (selected === key) setSelected(null)
  }

  return (
    <div className="flex flex-col gap-4 md:flex-row">
      <div className="flex flex-col gap-2 md:w-56">
        <ul className="flex flex-col gap-0.5" aria-label={t('channels.overwriteTargets')}>
          {value.map((o) => {
            const key = targetKey(o)
            const role = o.role_id ? roles[o.role_id] : undefined
            return (
              <li key={key} className="flex items-center gap-1">
                <button
                  type="button"
                  aria-pressed={selected === key}
                  onClick={() => setSelected(key)}
                  className={`flex flex-1 items-center gap-2 truncate rounded-md px-2 py-1.5 text-left text-sm ${selected === key ? 'bg-surface-3' : 'hover:bg-surface-2'}`}
                >
                  <Icon name={o.role_id ? 'users' : 'user'} size={14} className="text-faint" />
                  <span className="truncate" style={{ color: roleColor(role?.color) ?? undefined }}>
                    {label(o)}
                  </span>
                </button>
                <IconButton icon="trash" size="sm" label={t('channels.removeOverwrite', { name: label(o) })} onClick={() => remove(key)} />
              </li>
            )
          })}
          {value.length === 0 && <li className="px-2 py-2 text-sm text-muted">{t('channels.noOverwrites')}</li>}
        </ul>
        <SelectField
          label={t('channels.addOverwrite')}
          value={adding}
          onChange={(e) => setAdding(e.target.value)}
          options={[{ value: '', label: t('channels.choose') }, ...roleOptions, ...userOptions]}
        />
        <Button variant="secondary" onClick={add} disabled={!adding}>
          <Icon name="plus" size={16} />
          {t('channels.add')}
        </Button>
      </div>
      <div className="min-w-0 flex-1">
        {current ? (
          <table className="w-full text-sm" aria-label={t('channels.permissionsFor', { name: label(current) })}>
            <thead>
              <tr className="text-xs text-muted">
                <th scope="col" className="py-1 text-left font-semibold">
                  {t('channels.permission')}
                </th>
                <th scope="col" className="w-36 py-1 text-right font-semibold">
                  <span className="sr-only">{t('channels.setting')}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {CHANNEL_OVERWRITE_BITS.map((bit) => {
                const name = PERMISSION_NAMES[bit]
                const choice = choiceOf(current, bit)
                const canAllow = admin || hasPermission(basePerms, bitValue(bit))
                return (
                  <tr key={bit} className="border-t border-border">
                    <td className="py-1.5 pr-2">
                      <p>{t(`permissions.names.${name}`)}</p>
                    </td>
                    <td className="py-1.5">
                      <div role="radiogroup" aria-label={t(`permissions.names.${name}`)} className="flex justify-end gap-1">
                        {(['deny', 'inherit', 'allow'] as const).map((c) => (
                          <label
                            key={c}
                            title={t(`channels.choice.${c}`)}
                            className={`flex h-7 w-9 cursor-pointer items-center justify-center rounded border text-xs ${
                              choice === c
                                ? c === 'allow'
                                  ? 'border-success bg-success/20 text-success'
                                  : c === 'deny'
                                    ? 'border-danger bg-danger/20 text-danger'
                                    : 'border-accent bg-surface-3'
                                : 'border-border text-muted hover:bg-surface-2'
                            } ${c === 'allow' && !canAllow ? 'cursor-not-allowed opacity-40' : ''}`}
                          >
                            <input
                              type="radio"
                              className="sr-only"
                              name={`ow-${bit}`}
                              checked={choice === c}
                              disabled={c === 'allow' && !canAllow}
                              onChange={() => update(withChoice(current, bit, c))}
                              aria-label={t(`channels.choice.${c}`)}
                            />
                            <Icon name={c === 'allow' ? 'check' : c === 'deny' ? 'close' : 'minus'} size={14} />
                          </label>
                        ))}
                      </div>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        ) : (
          <p className="py-8 text-center text-sm text-muted">{t('channels.pickOverwrite')}</p>
        )}
      </div>
    </div>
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

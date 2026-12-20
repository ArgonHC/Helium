// Dialogs about users: profile, timeout, kick, ban, move to another voice
// channel and starting a direct message.

import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { banUser, kickUser, moveUser, timeoutUser } from '../../api/moderation'
import { Permission, hasPermission } from '../../api/permissions'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { SelectField, TextArea } from '../../components/form'
import { Icon } from '../../components/icons'
import { Alert, Button, Tag, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { formatDateTime, roleColor } from '../../lib/format'
import { useCalls } from '../../stores/calls'
import { displayName, memberList, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { HomeServerTag } from '../federation/HomeServerTag'
import { openDirectMessage } from './actions'
import { SocialLinksList } from './SocialLinksList'
import { useWoW } from '../apps/wow/store'
import { WoWProfileSection } from '../apps/wow/WoW'
import { UserAvatar } from './UserAvatar'

export function ProfileDialog({ userId, onClose }: { userId: string; onClose: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const user = useRealtime((s) => s.users[userId])
  const roles = useRealtime((s) => s.roles)
  const voice = useRealtime((s) => s.voice[userId])
  const channel = useRealtime((s) => (voice ? s.channels[voice.channel_id] : undefined))
  const selfId = useRealtime((s) => s.selfId)
  const permissions = useRealtime((s) => s.permissions)
  const inCall = useCalls((s) => s.call !== null)
  // Room for WoW characters (every member with characters has a main).
  const wide = useWoW((s) => !!s.mains[userId])
  const [error, setError] = useState<string | null>(null)
  if (!user) return null
  const self = userId === selfId
  const userRoles = user.role_ids
    .map((id) => roles[id])
    .filter((r) => r !== undefined)
    .sort((a, b) => b.position - a.position)
  const name = displayName(user)
  const canMessage = !self && !user.is_remote && hasPermission(permissions, Permission.DirectMessages)
  const canCall = !self && !user.is_remote && hasPermission(permissions, Permission.P2PCalls) && user.presence !== 'offline' && !inCall

  const message = () => {
    openDirectMessage(userId)
      .then((id) => {
        onClose()
        navigate(`/dms/${id}`)
      })
      .catch((err: unknown) => setError(apiErrorText(err)))
  }

  return (
    <Dialog title={name} onClose={onClose} size={wide ? 'md' : 'sm'} hideTitle>
      <div className="flex flex-col items-center gap-3 text-center">
        <UserAvatar name={name} url={user.avatar_url} size={88} presence={user.presence} />
        <div>
          <p className="text-xl font-semibold">{name}</p>
          <p className="text-sm text-muted">@{user.username}</p>
        </div>
        {user.status_text && <p className="text-sm">{user.status_text}</p>}
        <p className="text-xs text-muted">{user.is_remote ? t('federation.remoteUser') : t(`presence.state.${user.presence}`)}</p>
        {user.home_server_id && <HomeServerTag serverId={user.home_server_id} />}
        {(userRoles.length > 0 || user.is_guest) && (
          <div className="flex flex-wrap justify-center gap-1" aria-label={t('users.roles')}>
            {user.is_guest && <Tag tone="warning">{t('users.guest')}</Tag>}
            {userRoles.map((r) => (
              <Tag key={r.id} color={roleColor(r.color)}>
                {r.name}
              </Tag>
            ))}
          </div>
        )}
        {channel && (
          <p className="flex items-center gap-1.5 text-sm text-muted">
            <Icon name="volume" size={14} />
            {t('users.inVoice', { channel: channel.name })}
          </p>
        )}
        <SocialLinksList links={user.social_links} />
        <WoWProfileSection userId={userId} />
        {error && <Alert>{error}</Alert>}
        {(canMessage || canCall) && (
          <div className="flex flex-wrap justify-center gap-2">
            {canMessage && (
              <Button onClick={message}>
                <Icon name="message" size={16} />
                {t('users.message')}
              </Button>
            )}
            {canCall && (
              <Button
                variant="secondary"
                onClick={() => {
                  onClose()
                  void useCalls.getState().startCall(userId, false)
                }}
              >
                <Icon name="phone" size={16} />
                {t('call.start')}
              </Button>
            )}
          </div>
        )}
      </div>
    </Dialog>
  )
}

export function KickDialog({ userId, onClose }: { userId: string; onClose: () => void }) {
  const { t } = useTranslation()
  const name = displayName(useRealtime((s) => s.users[userId]))
  const [reason, setReason] = useState('')
  return (
    <ConfirmDialog
      title={t('moderation.kickTitle', { name })}
      message={t('moderation.kickText')}
      confirmLabel={t('moderation.kick')}
      onClose={onClose}
      onConfirm={async () => {
        await kickUser(userId, reason.trim() || undefined)
        toast('moderation.kicked', 'success', { name })
      }}
    >
      <TextArea label={t('moderation.reason')} value={reason} maxLength={512} onChange={(e) => setReason(e.target.value)} rows={2} />
    </ConfirmDialog>
  )
}

/** Timeout lengths in seconds. */
const TIMEOUT_DURATIONS = ['60', '300', '600', '3600', '86400', '604800'] as const

export function TimeoutDialog({ userId, onClose }: { userId: string; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const name = displayName(useRealtime((s) => s.users[userId]))
  const [reason, setReason] = useState('')
  const [duration, setDuration] = useState<(typeof TIMEOUT_DURATIONS)[number]>('600')
  return (
    <ConfirmDialog
      title={t('moderation.timeoutTitle', { name })}
      message={t('moderation.timeoutText')}
      confirmLabel={t('moderation.timeout')}
      onClose={onClose}
      onConfirm={async () => {
        const res = await timeoutUser(userId, Number(duration), reason.trim() || undefined)
        toast('moderation.timedOut', 'success', { name, until: formatDateTime(res.timeout_until, i18n.language) })
      }}
    >
      <SelectField
        label={t('moderation.duration')}
        value={duration}
        onChange={(e) => setDuration(e.target.value as (typeof TIMEOUT_DURATIONS)[number])}
        options={TIMEOUT_DURATIONS.map((d) => ({ value: d, label: t(`moderation.timeoutDurations.${d}`) }))}
      />
      <TextArea label={t('moderation.reason')} value={reason} maxLength={512} onChange={(e) => setReason(e.target.value)} rows={2} />
    </ConfirmDialog>
  )
}

const BAN_DURATIONS = ['1', '24', '168', '720', 'permanent'] as const

export function BanDialog({ userId, onClose }: { userId: string; onClose: () => void }) {
  const { t } = useTranslation()
  const name = displayName(useRealtime((s) => s.users[userId]))
  const [reason, setReason] = useState('')
  const [duration, setDuration] = useState<(typeof BAN_DURATIONS)[number]>('permanent')
  const [banIp, setBanIp] = useState<'default' | 'yes' | 'no'>('default')
  return (
    <ConfirmDialog
      title={t('moderation.banTitle', { name })}
      message={t('moderation.banText')}
      confirmLabel={t('moderation.ban')}
      onClose={onClose}
      onConfirm={async () => {
        await banUser(userId, {
          reason: reason.trim() || undefined,
          duration_hours: duration === 'permanent' ? undefined : Number(duration),
          ban_ip: banIp === 'default' ? undefined : banIp === 'yes',
        })
        toast('moderation.banned', 'success', { name })
      }}
    >
      <TextArea label={t('moderation.reason')} value={reason} maxLength={512} onChange={(e) => setReason(e.target.value)} rows={2} />
      <SelectField
        label={t('moderation.duration')}
        value={duration}
        onChange={(e) => setDuration(e.target.value as (typeof BAN_DURATIONS)[number])}
        options={BAN_DURATIONS.map((d) => ({ value: d, label: t(`moderation.durations.${d}`) }))}
      />
      <SelectField
        label={t('moderation.banIp')}
        value={banIp}
        onChange={(e) => setBanIp(e.target.value as 'default' | 'yes' | 'no')}
        options={[
          { value: 'default', label: t('moderation.banIpDefault') },
          { value: 'yes', label: t('moderation.banIpYes') },
          { value: 'no', label: t('moderation.banIpNo') },
        ]}
      />
    </ConfirmDialog>
  )
}

export function MoveDialog({ userId, onClose }: { userId: string; onClose: () => void }) {
  const { t } = useTranslation()
  const user = useRealtime((s) => s.users[userId])
  const current = useRealtime((s) => s.voice[userId]?.channel_id)
  const channels = useRealtime((s) => s.channels)
  const targets = useMemo(
    () =>
      Object.values(channels)
        .filter((c) => c.kind === 'voice' && c.id !== current && hasPermission(c.permissions, Permission.MoveMembers))
        .sort((a, b) => a.position - b.position || a.name.localeCompare(b.name)),
    [channels, current],
  )
  const [target, setTarget] = useState(targets[0]?.id ?? '')
  const name = displayName(user)
  return (
    <ConfirmDialog
      title={t('moderation.moveTitle', { name })}
      message={t('moderation.moveText')}
      confirmLabel={t('moderation.move')}
      tone="primary"
      disabled={!target}
      onClose={onClose}
      onConfirm={async () => {
        await moveUser(userId, target)
      }}
    >
      {targets.length === 0 ? (
        <Alert tone="info">{t('moderation.noMoveTargets')}</Alert>
      ) : (
        <SelectField
          label={t('moderation.targetChannel')}
          value={target}
          onChange={(e) => setTarget(e.target.value)}
          options={targets.map((c) => ({ value: c.id, label: c.name }))}
        />
      )}
    </ConfirmDialog>
  )
}

/** Picks a user to start a direct message with. */
export function NewMessageDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const users = useRealtime((s) => s.users)
  const selfId = useRealtime((s) => s.selfId)
  const [query, setQuery] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  const q = query.trim().toLowerCase()
  const list = memberList(users)
    .filter((u) => u.id !== selfId && (!q || u.username.toLowerCase().includes(q) || (u.display_name ?? '').toLowerCase().includes(q)))
    .sort((a, b) => Number(a.presence === 'offline') - Number(b.presence === 'offline') || displayName(a).localeCompare(displayName(b)))
    .slice(0, 50)

  const open = (userId: string) => {
    setBusy(userId)
    setError(null)
    openDirectMessage(userId)
      .then((id) => {
        onClose()
        navigate(`/dms/${id}`)
      })
      .catch((err: unknown) => {
        setError(apiErrorText(err))
        setBusy(null)
      })
  }

  return (
    <Dialog title={t('dms.new')} onClose={onClose} size="sm">
      <div className="flex flex-col gap-3">
        <TextField label={t('dms.search')} value={query} onChange={(e) => setQuery(e.target.value)} autoComplete="off" data-autofocus />
        {error && <Alert>{error}</Alert>}
        <ul className="flex max-h-80 flex-col gap-0.5 overflow-y-auto" aria-label={t('dms.people')}>
          {list.map((u) => (
            <li key={u.id}>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => open(u.id)}
                className="flex w-full items-center gap-3 rounded-md px-2 py-1.5 text-left hover:bg-surface-2 disabled:opacity-60"
              >
                <UserAvatar name={displayName(u)} url={u.avatar_url} size={28} presence={u.presence} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm">{displayName(u)}</span>
                  <span className="block truncate text-xs text-muted">@{u.username}</span>
                </span>
              </button>
            </li>
          ))}
          {list.length === 0 && <li className="px-2 py-4 text-center text-sm text-muted">{t('dms.noMatches')}</li>}
        </ul>
      </div>
    </Dialog>
  )
}

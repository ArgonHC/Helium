import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { NavLink, useNavigate } from 'react-router'
import { isApiError } from '../../api/errors'
import { Permission, hasPermission } from '../../api/permissions'
import type { ChannelView, PresencePreference } from '../../api/types'
import { updateMe } from '../../api/me'
import { LanguageSwitcher } from '../../components/LanguageSwitcher'
import { Avatar, Button, TextField } from '../../components/ui'
import { channelTree, channelVoiceStates, displayName, useRealtime, type ChannelNode } from '../../stores/realtime'
import { useSession } from '../../stores/session'
import { toast } from '../../stores/toasts'
import { useVoice } from '../../stores/voice'

export function Sidebar() {
  const { t } = useTranslation()
  const server = useRealtime((s) => s.server)
  const channels = useRealtime((s) => s.channels)
  const dms = useRealtime((s) => s.dms)
  const users = useRealtime((s) => s.users)
  const readStates = useRealtime((s) => s.readStates)
  const tree = channelTree(channels)
  const dmList = Object.values(dms).sort((a, b) => (b.last_message_at ?? '').localeCompare(a.last_message_at ?? ''))

  return (
    <nav aria-label={t('app.navigation')} className="flex h-full w-64 shrink-0 flex-col border-r border-border bg-surface">
      <header className="flex h-12 items-center border-b border-border px-4 font-semibold">{server?.name ?? 'Helium'}</header>
      <div className="flex-1 overflow-y-auto px-2 py-3">
        <ul className="flex flex-col gap-0.5">
          {tree.map((node) => (
            <ChannelItem key={node.channel.id} node={node} depth={0} />
          ))}
        </ul>
        {dmList.length > 0 && (
          <>
            <h2 className="mt-5 mb-1 px-2 text-xs font-semibold uppercase tracking-wide text-faint">{t('app.directMessages')}</h2>
            <ul className="flex flex-col gap-0.5">
              {dmList.map((dm) => {
                const user = users[dm.user_id]
                const rs = readStates[`d:${dm.id}`]
                return (
                  <li key={dm.id}>
                    <NavLink
                      to={`/dms/${dm.id}`}
                      className={({ isActive }) =>
                        `flex items-center gap-2 rounded-md px-2 py-1.5 text-sm ${isActive ? 'bg-surface-3 text-text' : 'text-muted hover:bg-surface-2 hover:text-text'}`
                      }
                    >
                      <Avatar name={displayName(user)} url={user?.avatar_url} size={24} />
                      <span className="flex-1 truncate">{displayName(user)}</span>
                      {rs && rs.mention_count > 0 && <Badge count={rs.mention_count} />}
                    </NavLink>
                  </li>
                )
              })}
            </ul>
          </>
        )}
      </div>
      <VoicePanel />
      <UserPanel />
    </nav>
  )
}

function Badge({ count }: { count: number }) {
  return <span className="rounded-full bg-danger px-1.5 text-[10px] leading-4 font-bold text-white">{count > 99 ? '99+' : count}</span>
}

function ChannelItem({ node, depth }: { node: ChannelNode; depth: number }) {
  const { t } = useTranslation()
  const c = node.channel
  const rs = useRealtime((s) => s.readStates[`c:${c.id}`])
  const unread = !!rs && rs.unread_count > 0
  const indent = { paddingLeft: `${0.5 + depth * 0.75}rem` }
  if (c.kind === 'category') {
    return (
      <li className="mt-3 first:mt-0">
        <h2 className="mb-1 px-2 text-xs font-semibold uppercase tracking-wide text-faint" style={indent}>
          {c.name}
        </h2>
        <ul className="flex flex-col gap-0.5">
          {node.children.map((n) => (
            <ChannelItem key={n.channel.id} node={n} depth={depth} />
          ))}
        </ul>
      </li>
    )
  }
  return (
    <li>
      {c.kind === 'text' ? (
        <NavLink
          to={`/channels/${c.id}`}
          style={indent}
          className={({ isActive }) =>
            `flex items-center gap-2 rounded-md py-1.5 pr-2 text-sm ${isActive ? 'bg-surface-3 text-text' : unread ? 'text-text' : 'text-muted hover:bg-surface-2 hover:text-text'}`
          }
        >
          <span aria-hidden="true" className="text-faint">
            #
          </span>
          <span className={`flex-1 truncate ${unread ? 'font-semibold' : ''}`}>{c.name}</span>
          {rs && rs.mention_count > 0 && <Badge count={rs.mention_count} />}
        </NavLink>
      ) : (
        <VoiceChannelItem channel={c} indent={indent} />
      )}
      {node.children.length > 0 && (
        <ul className="flex flex-col gap-0.5" aria-label={t('app.subChannels', { name: c.name })}>
          {node.children.map((n) => (
            <ChannelItem key={n.channel.id} node={n} depth={depth + 1} />
          ))}
        </ul>
      )}
    </li>
  )
}

function VoiceChannelItem({ channel, indent }: { channel: ChannelView; indent: { paddingLeft: string } }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const voice = useRealtime((s) => s.voice)
  const users = useRealtime((s) => s.users)
  const current = useVoice((s) => s.channelId)
  const levels = useVoice((s) => s.levels)
  const selfSpeaking = useVoice((s) => s.speaking)
  const selfId = useRealtime((s) => s.selfId)
  const [askPassword, setAskPassword] = useState(false)
  const members = channelVoiceStates(voice, channel.id)
  const canConnect = hasPermission(channel.permissions, Permission.Connect)

  const join = async (password?: string) => {
    try {
      await useVoice.getState().joinChannel(channel.id, { password })
      setAskPassword(false)
      navigate(`/channels/${channel.id}`)
    } catch (err) {
      const code = isApiError(err) ? err.code : ((err as { code?: string }).code ?? 'unknown')
      if (code === 'wrong_password' && !askPassword) {
        setAskPassword(true)
        return
      }
      toast(`errors.${code}`, 'error')
      if (code !== 'wrong_password') setAskPassword(false)
    }
  }

  return (
    <div>
      <button
        type="button"
        style={indent}
        disabled={!canConnect}
        onClick={() => (current === channel.id ? navigate(`/channels/${channel.id}`) : channel.has_password ? setAskPassword(true) : void join())}
        className={`flex w-full items-center gap-2 rounded-md py-1.5 pr-2 text-left text-sm disabled:opacity-50 ${current === channel.id ? 'bg-surface-3 text-text' : 'text-muted hover:bg-surface-2 hover:text-text'}`}
        aria-label={t('voice.joinChannel', { name: channel.name })}
      >
        <span aria-hidden="true" className="text-faint">
          ♪
        </span>
        <span className="flex-1 truncate">{channel.name}</span>
        {channel.has_password && <span className="text-xs text-faint">{t('voice.locked')}</span>}
        {channel.e2ee_enabled && <span className="text-xs text-faint">{t('voice.e2eeShort')}</span>}
      </button>
      {askPassword && (
        <PasswordPrompt
          onSubmit={(pw) => join(pw)}
          onCancel={() => setAskPassword(false)}
        />
      )}
      {members.length > 0 && (
        <ul className="mt-0.5 mb-1 flex flex-col gap-0.5" style={{ paddingLeft: `calc(${indent.paddingLeft} + 1.25rem)` }}>
          {members.map((vs) => {
            const user = users[vs.user_id]
            const speaking = vs.user_id === selfId ? selfSpeaking && current === channel.id : (levels[vs.user_id] ?? 0) > 0
            return (
              <li key={vs.user_id} className="flex items-center gap-2 py-0.5 text-sm text-muted" data-speaking={speaking || undefined}>
                <Avatar name={displayName(user)} url={user?.avatar_url} size={20} speaking={speaking} />
                <span className="flex-1 truncate">{displayName(user)}</span>
                {(vs.self_mute || vs.server_mute || vs.suppressed) && (
                  <span className="text-[10px] text-faint" title={t(vs.server_mute ? 'voice.serverMuted' : 'voice.muted')}>
                    {t('voice.mutedShort')}
                  </span>
                )}
                {(vs.self_deaf || vs.server_deaf) && (
                  <span className="text-[10px] text-faint" title={t('voice.deafened')}>
                    {t('voice.deafenedShort')}
                  </span>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

function PasswordPrompt({ onSubmit, onCancel }: { onSubmit: (password: string) => Promise<void>; onCancel: () => void }) {
  const { t } = useTranslation()
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      await onSubmit(password)
    } finally {
      setBusy(false)
    }
  }
  return (
    <form onSubmit={submit} className="mx-2 my-1 flex flex-col gap-2 rounded-md border border-border bg-surface-2 p-2">
      <TextField label={t('voice.password')} type="password" autoComplete="off" value={password} onChange={(e) => setPassword(e.target.value)} autoFocus />
      <div className="flex gap-2">
        <Button type="submit" className="flex-1" busy={busy} disabled={!password}>
          {t('voice.join')}
        </Button>
        <Button variant="ghost" onClick={onCancel}>
          {t('app.cancel')}
        </Button>
      </div>
    </form>
  )
}

function VoicePanel() {
  const { t } = useTranslation()
  const channelId = useVoice((s) => s.channelId)
  const phase = useVoice((s) => s.phase)
  const stats = useVoice((s) => s.stats)
  const join = useVoice((s) => s.join)
  const camera = useVoice((s) => s.localCamera)
  const screen = useVoice((s) => s.localScreen)
  const e2ee = useVoice((s) => s.e2ee)
  const channel = useRealtime((s) => (channelId ? s.channels[channelId] : undefined))
  if (!channelId) return null
  const v = useVoice.getState()
  return (
    <section aria-label={t('voice.panel')} className="border-t border-border bg-surface-2 px-3 py-2 text-sm">
      <div className="flex items-center justify-between gap-2">
        <div className="min-w-0">
          <p className={`font-medium ${phase === 'connected' ? 'text-success' : 'text-warning'}`}>{t(`voice.phase.${phase}`)}</p>
          <p className="truncate text-xs text-muted">{channel?.name ?? ''}</p>
        </div>
        <Button variant="ghost" className="px-2 py-1 text-xs" onClick={() => void v.leave()}>
          {t('voice.leave')}
        </Button>
      </div>
      {stats && (
        <p className="mt-1 text-[11px] text-faint" title={t('voice.statsTitle')}>
          {t('voice.stats', {
            rtt: stats.rttMs ?? '–',
            loss: stats.lossPercent ?? 0,
            jitter: stats.jitterMs ?? '–',
            type: stats.localCandidate ?? '–',
          })}
        </p>
      )}
      {e2ee && (
        <p className="mt-1 text-[11px] text-faint">
          {t(`voice.e2ee.${e2ee.status}`)}
          {e2ee.safetyCode && <span className="block font-mono">{e2ee.safetyCode}</span>}
        </p>
      )}
      <div className="mt-2 flex gap-1">
        {join?.can_video && (
          <Button variant="secondary" className="flex-1 px-2 py-1 text-xs" onClick={() => void (camera ? v.stopCamera() : v.startCamera())}>
            {camera ? t('voice.cameraOff') : t('voice.cameraOn')}
          </Button>
        )}
        {join?.can_screen && typeof navigator.mediaDevices?.getDisplayMedia === 'function' && (
          <Button variant="secondary" className="flex-1 px-2 py-1 text-xs" onClick={() => void (screen ? v.stopScreen() : v.startScreen())}>
            {screen ? t('voice.screenOff') : t('voice.screenOn')}
          </Button>
        )}
      </div>
    </section>
  )
}

const PRESENCES: PresencePreference[] = ['online', 'away', 'dnd', 'invisible']

function UserPanel() {
  const { t } = useTranslation()
  const user = useSession((s) => s.user)
  const selfMute = useVoice((s) => s.selfMute)
  const selfDeaf = useVoice((s) => s.selfDeaf)
  const pttActive = useVoice((s) => s.pttActive)
  if (!user) return null
  const setPresence = (presence: PresencePreference) => {
    updateMe({ presence })
      .then((u) => useSession.getState().setUser(u))
      .catch((err: unknown) => toast(`errors.${isApiError(err) ? err.code : 'unknown'}`, 'error'))
  }
  return (
    <section aria-label={t('app.account')} className="flex flex-col gap-2 border-t border-border px-3 py-2">
      <div className="flex items-center gap-2">
        <Avatar name={displayName(user)} size={32} speaking={pttActive} />
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm font-medium">{displayName(user)}</p>
          <select
            aria-label={t('presence.label')}
            value={user.presence}
            onChange={(e) => setPresence(e.target.value as PresencePreference)}
            className="max-w-full rounded bg-transparent text-xs text-muted"
          >
            {PRESENCES.map((p) => (
              <option key={p} value={p}>
                {t(`presence.${p}`)}
              </option>
            ))}
          </select>
        </div>
      </div>
      <div className="flex gap-1">
        <Button
          variant={selfMute ? 'danger' : 'secondary'}
          className="flex-1 px-2 py-1 text-xs"
          aria-pressed={selfMute}
          onClick={() => useVoice.getState().toggleMute()}
        >
          {selfMute ? t('voice.unmute') : t('voice.mute')}
        </Button>
        <Button
          variant={selfDeaf ? 'danger' : 'secondary'}
          className="flex-1 px-2 py-1 text-xs"
          aria-pressed={selfDeaf}
          onClick={() => useVoice.getState().toggleDeaf()}
        >
          {selfDeaf ? t('voice.undeafen') : t('voice.deafen')}
        </Button>
      </div>
      <div className="flex items-center justify-between text-xs">
        <LanguageSwitcher />
        <button type="button" className="text-muted hover:text-text" onClick={() => void useSession.getState().signOut()}>
          {t('auth.signOut')}
        </button>
      </div>
    </section>
  )
}


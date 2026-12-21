// Channel sidebar: server menu, channel tree with collapsible categories,
// unread and mention badges, private channel marks, drag-and-drop reordering
// (MANAGE_CHANNELS, server-wide or delegated in a category),
// voice channel members (drag a member onto a channel to move them),
// direct messages, the voice connection panel and the account panel.

import { useState, type DragEvent, type FormEvent, type MouseEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { NavLink, useMatch, useNavigate } from 'react-router'
import { create } from 'zustand'
import { ackConversation, reorderChannels } from '../../api/chat'
import { moveUser } from '../../api/moderation'
import { Permission, hasPermission } from '../../api/permissions'
import type { ChannelView } from '../../api/types'
import { Dialog } from '../../components/Dialog'
import { Icon, type IconName } from '../../components/icons'
import { KeyCombo } from '../../components/Kbd'
import { Menu, MenuItem, MenuSeparator } from '../../components/Menu'
import { ServerIcon } from '../../components/ServerIcon'
import { Badge, Button, IconButton, TextField, Alert } from '../../components/ui'
import { useMenu, type MenuAnchor } from '../../components/useMenu'
import { apiErrorText } from '../../i18n'
import { channelTree, channelVoiceStates, displayName, useRealtime, type ChannelNode } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { useUi } from '../../stores/ui'
import { useVoice } from '../../stores/voice'
import { adminAccess } from '../admin/access'
import { useAppAccess } from '../admin/useAppAccess'
import { SharedChannelIcon } from '../federation/SharedChannel'
import { NotificationMenu } from '../notifications/NotificationMenu'
import { UserAvatar } from '../users/UserAvatar'
import { UserMenu } from '../users/UserMenu'
import { NewMessageDialog } from '../users/UserDialogs'
import { UserPanel } from '../users/UserPanel'
import { VoicePanel } from '../voice/VoicePanel'
import { RaidRoleBadge } from '../apps/raid/RaidRoles'
import { RecordingTag } from '../apps/podcaster/Podcaster'
import { useChannelRecording } from '../apps/podcaster/store'
import { SoundboardTag } from '../apps/soundboard/Soundboard'
import { WoWMainTag } from '../apps/wow/WoW'
import { canApplyMove, computeMove, computeStep, dropParent, managesAnyChannel, type DropWhere } from './tree'

const CHANNEL_MIME = 'application/x-helium-channel'
const USER_MIME = 'application/x-helium-user'

interface DndState {
  drag: { type: 'channel' | 'user'; id: string } | null
  hint: { id: string; where: DropWhere } | null
}

// Drag data is not readable during dragover, so the sidebar keeps it here.
const useDnd = create<DndState>(() => ({ drag: null, hint: null }))

function markChannelRead(channelId: string): void {
  const key = `c:${channelId}`
  const rs = useRealtime.getState().readStates[key]
  if (!rs?.last_message_id) return
  useRealtime.getState().markRead(key, rs.last_message_id)
  ackConversation({ kind: 'channel', id: channelId }, rs.last_message_id).catch((err: unknown) => console.warn('ack failed', err))
}

async function applyMove(items: ReturnType<typeof computeMove>): Promise<void> {
  if (!items) return
  try {
    await reorderChannels(items)
  } catch (err) {
    toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
  }
}

export function Sidebar() {
  const { t } = useTranslation()
  const channels = useRealtime((s) => s.channels)
  const tree = channelTree(channels)

  return (
    <nav aria-label={t('app.navigation')} className="flex h-full w-72 shrink-0 flex-col border-r border-border bg-surface md:w-64">
      <ServerHeader />
      <div className="flex shrink-0 flex-col gap-1 border-b border-border px-2 pt-3 pb-2">
        <button
          type="button"
          onClick={() => useUi.getState().openModal({ kind: 'switcher' })}
          className="mb-1 flex w-full items-center gap-2 rounded-md border border-border bg-surface-2 px-2 py-1.5 text-left text-sm text-faint hover:border-accent/60 hover:text-muted"
        >
          <Icon name="search" size={16} />
          <span className="min-w-0 flex-1 truncate">{t('switcher.search')}</span>
          <span className="max-md:hidden">
            <KeyCombo keys={['mod', 'K']} />
          </span>
        </button>
        <NavLink
          to="/"
          end
          onClick={() => useUi.getState().setSidebarOpen(false)}
          className={({ isActive }) =>
            `flex items-center gap-2 rounded-md px-2 py-1.5 text-sm ${isActive ? 'bg-surface-3 text-text' : 'text-muted hover:bg-surface-2 hover:text-text'}`
          }
        >
          <Icon name="home" size={18} className="shrink-0" />
          <span className="flex-1 truncate">{t('app.dashboard')}</span>
        </NavLink>
        <NavLink
          to="/events"
          onClick={() => useUi.getState().setSidebarOpen(false)}
          className={({ isActive }) =>
            `flex items-center gap-2 rounded-md px-2 py-1.5 text-sm ${isActive ? 'bg-surface-3 text-text' : 'text-muted hover:bg-surface-2 hover:text-text'}`
          }
        >
          <Icon name="calendar" size={18} className="shrink-0" />
          <span className="flex-1 truncate">{t('events.title')}</span>
        </NavLink>
      </div>
      <div className="flex-1 overflow-y-auto px-2 py-3" onDragEnd={() => useDnd.setState({ drag: null, hint: null })}>
        <ul className="flex flex-col gap-0.5">
          {tree.map((node) => (
            <ChannelItem key={node.channel.id} node={node} depth={0} />
          ))}
        </ul>
        {tree.length === 0 && <p className="px-2 py-4 text-sm text-muted">{t('channels.none')}</p>}
        <DirectMessages />
      </div>
      <VoicePanel />
      <UserPanel />
    </nav>
  )
}

function ServerHeader() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const server = useRealtime((s) => s.server)
  const perms = useRealtime((s) => s.permissions)
  const limits = useRealtime((s) => s.limits)
  const menu = useMenu()
  const [button, setButton] = useState<HTMLButtonElement | null>(null)
  const manage = hasPermission(perms, Permission.ManageChannels)
  const temp = !manage && hasPermission(perms, Permission.CreateTempChannels) && !!limits?.temp_channels
  const appAccess = useAppAccess()
  const admin = adminAccess(perms, appAccess)
  const openModal = useUi.getState().openModal
  return (
    <header className="flex h-12 shrink-0 items-center border-b border-border">
      <button
        ref={setButton}
        type="button"
        aria-haspopup="menu"
        aria-expanded={!!menu.anchor}
        onClick={(e) => menu.toggleFrom(e.currentTarget)}
        className="flex h-full flex-1 items-center justify-between gap-2 px-4 text-left font-semibold hover:bg-surface-2"
      >
        <span className="flex min-w-0 items-center gap-2">
          <ServerIcon size={20} className="shrink-0" />
          <span className="truncate">{server?.name ?? 'Helium'}</span>
        </span>
        <Icon name="chevronDown" size={16} className="text-muted" />
      </button>
      {menu.anchor && (
        <Menu anchor={menu.anchor} onClose={menu.close} label={t('channels.serverMenu')} ignore={button}>
          {manage && <MenuItem icon="plus" label={t('channels.createChannel')} onSelect={() => openModal({ kind: 'createChannel', parentId: null })} />}
          {manage && (
            <MenuItem icon="list" label={t('channels.createCategory')} onSelect={() => openModal({ kind: 'createChannel', parentId: null, channelKind: 'category' })} />
          )}
          {temp && (
            <MenuItem
              icon="volume"
              label={t('channels.createTemporary')}
              onSelect={() => openModal({ kind: 'createChannel', parentId: null, channelKind: 'voice', temporary: true })}
            />
          )}
          {hasPermission(perms, Permission.ManageInvites) && <MenuItem icon="ticket" label={t('channels.invitePeople')} onSelect={() => navigate('/admin/invites')} />}
          {admin && <MenuItem icon="server" label={t('admin.title')} onSelect={() => navigate('/admin')} />}
          {(manage || temp || admin) && <MenuSeparator />}
          <MenuItem icon="keyboard" label={t('shortcuts.title')} onSelect={() => openModal({ kind: 'shortcuts' })} />
          <MenuItem icon="settings" label={t('settings.title')} onSelect={() => useUi.getState().openSettings()} />
        </Menu>
      )}
    </header>
  )
}

function dropPosition(e: DragEvent<HTMLElement>, allowInside: boolean): DropWhere {
  const rect = e.currentTarget.getBoundingClientRect()
  const y = (e.clientY - rect.top) / rect.height
  if (allowInside && y > 0.25 && y < 0.75) return 'inside'
  return y < 0.5 ? 'before' : 'after'
}

/**
 * Drag-and-drop handlers for a channel row; none without MANAGE_CHANNELS
 * anywhere. Only channels the member manages can be dragged, and only to
 * places the server accepts (see canApplyMove).
 */
function useChannelDnd(channel: ChannelView) {
  const perms = useRealtime((s) => s.permissions)
  const anyManaged = useRealtime((s) => managesAnyChannel(s.channels, s.permissions))
  const hint = useDnd((s) => (s.hint?.id === channel.id ? s.hint.where : null))
  if (!anyManaged) return { hint: null, props: {} }
  const allowInside = channel.kind === 'category' || channel.kind === 'voice'
  const allowed = (channels: Record<string, ChannelView>, dragId: string, where: DropWhere) =>
    dropParent(channels, dragId, channel.id, where) !== undefined && canApplyMove(channels, computeMove(channels, dragId, channel.id, where), perms)
  return {
    hint,
    props: {
      draggable: hasPermission(channel.permissions, Permission.ManageChannels),
      onDragStart: (e: DragEvent<HTMLElement>) => {
        e.stopPropagation()
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData(CHANNEL_MIME, channel.id)
        useDnd.setState({ drag: { type: 'channel', id: channel.id }, hint: null })
      },
      onDragOver: (e: DragEvent<HTMLElement>) => {
        const drag = useDnd.getState().drag
        if (drag?.type !== 'channel') return
        const channels = useRealtime.getState().channels
        let where = dropPosition(e, allowInside)
        if (where === 'inside' && !allowed(channels, drag.id, 'inside')) where = dropPosition(e, false)
        if (!allowed(channels, drag.id, where)) return
        e.preventDefault()
        e.stopPropagation()
        e.dataTransfer.dropEffect = 'move'
        const cur = useDnd.getState().hint
        if (cur?.id !== channel.id || cur.where !== where) useDnd.setState({ hint: { id: channel.id, where } })
      },
      onDragLeave: () => {
        if (useDnd.getState().hint?.id === channel.id) useDnd.setState({ hint: null })
      },
      onDrop: (e: DragEvent<HTMLElement>) => {
        const { drag, hint: h } = useDnd.getState()
        useDnd.setState({ drag: null, hint: null })
        if (drag?.type !== 'channel' || !h || h.id !== channel.id) return
        e.preventDefault()
        e.stopPropagation()
        void applyMove(computeMove(useRealtime.getState().channels, drag.id, channel.id, h.where))
      },
    },
  }
}

/** Hidden from everyone but allowed roles and members. */
function PrivateMark() {
  const { t } = useTranslation()
  return (
    <span title={t('channels.private.badge')} className="flex shrink-0 items-center">
      <Icon name="lock" size={10} />
      <span className="sr-only">{t('channels.private.badge')}</span>
    </span>
  )
}

/** Channel kind icon; private channels get a small lock on it. */
function ChannelIcon({ name, channel }: { name: IconName; channel: ChannelView }) {
  const { t } = useTranslation()
  if (!channel.private) return <Icon name={name} size={16} className="shrink-0 text-faint" />
  return (
    <span className="relative shrink-0 text-faint" title={t('channels.private.badge')}>
      <Icon name={name} size={16} />
      <span className="absolute -right-1 -bottom-1 rounded-sm bg-surface p-px">
        <Icon name="lock" size={9} />
      </span>
      <span className="sr-only">{t('channels.private.badge')}</span>
    </span>
  )
}

function hintClass(hint: DropWhere | null): string {
  if (hint === 'before') return 'shadow-[inset_0_2px_0_0_var(--color-accent)]'
  if (hint === 'after') return 'shadow-[inset_0_-2px_0_0_var(--color-accent)]'
  if (hint === 'inside') return 'ring-2 ring-accent'
  return ''
}

function ChannelItem({ node, depth }: { node: ChannelNode; depth: number }) {
  const { t } = useTranslation()
  const c = node.channel
  const collapsed = useUi((s) => !!s.collapsed[c.id])
  const active = useMatch('/channels/:id')?.params.id
  const voiceChannel = useVoice((s) => s.channelId)
  const indent = { paddingLeft: `${0.5 + depth * 0.75}rem` }

  if (c.kind === 'category') {
    // Collapsed categories still show the open channel and the joined voice channel.
    const visible = collapsed ? node.children.filter((n) => n.channel.id === active || n.channel.id === voiceChannel) : node.children
    return (
      <li className="mt-3 first:mt-0">
        <CategoryRow channel={c} collapsed={collapsed} />
        <ul className="flex flex-col gap-0.5" aria-label={c.name}>
          {visible.map((n) => (
            <ChannelItem key={n.channel.id} node={n} depth={depth} />
          ))}
        </ul>
      </li>
    )
  }
  return (
    <li>
      {c.kind === 'text' ? <TextChannelRow channel={c} indent={indent} /> : <VoiceChannelItem channel={c} indent={indent} />}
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

function CategoryRow({ channel, collapsed }: { channel: ChannelView; collapsed: boolean }) {
  const { t } = useTranslation()
  const menu = useMenu()
  const dnd = useChannelDnd(channel)
  const manage = hasPermission(channel.permissions, Permission.ManageChannels)
  return (
    <div className={`group flex items-center rounded-md ${hintClass(dnd.hint)}`} onContextMenu={menu.openAt} {...dnd.props}>
      <button
        type="button"
        aria-expanded={!collapsed}
        onClick={() => useUi.getState().toggleCollapsed(channel.id)}
        className="flex flex-1 items-center gap-1 px-1 py-1 text-left text-xs font-semibold tracking-wide text-faint uppercase hover:text-text"
      >
        <Icon name={collapsed ? 'chevronRight' : 'chevronDown'} size={12} />
        <span className="truncate">{channel.name}</span>
        {channel.private && <PrivateMark />}
      </button>
      {manage && (
        <IconButton
          icon="plus"
          size="sm"
          label={t('channels.createIn', { name: channel.name })}
          className="opacity-0 group-hover:opacity-100 focus:opacity-100"
          onClick={() => useUi.getState().openModal({ kind: 'createChannel', parentId: channel.id })}
        />
      )}
      {menu.anchor && <ChannelMenu channel={channel} anchor={menu.anchor} onClose={menu.close} />}
    </div>
  )
}

function TextChannelRow({ channel, indent }: { channel: ChannelView; indent: { paddingLeft: string } }) {
  const { t } = useTranslation()
  const rs = useRealtime((s) => s.readStates[`c:${channel.id}`])
  const muted = useRealtime((s) => !!s.notifications[`c:${channel.id}`]?.muted)
  const menu = useMenu()
  const [notifyAnchor, setNotifyAnchor] = useState<MenuAnchor | null>(null)
  const dnd = useChannelDnd(channel)
  // Muted channels only show mentions, not plain unread messages.
  const unread = !muted && !!rs && rs.unread_count > 0
  const mentions = rs?.mention_count ?? 0
  const manage = hasPermission(channel.permissions, Permission.ManageChannels)
  return (
    <div className={`group relative rounded-md ${hintClass(dnd.hint)}`} onContextMenu={menu.openAt} {...dnd.props}>
      <NavLink
        to={`/channels/${channel.id}`}
        style={indent}
        onClick={() => useUi.getState().setSidebarOpen(false)}
        className={({ isActive }) =>
          `flex items-center gap-2 rounded-md py-1.5 pr-2 text-sm ${isActive ? 'bg-surface-3 text-text' : unread ? 'text-text hover:bg-surface-2' : muted ? 'text-faint hover:bg-surface-2 hover:text-muted' : 'text-muted hover:bg-surface-2 hover:text-text'}`
        }
      >
        <ChannelIcon name="hash" channel={channel} />
        <span className={`flex-1 truncate ${unread ? 'font-semibold' : ''}`}>{channel.name}</span>
        <SharedChannelIcon channel={channel} />
        {muted && (
          <>
            <Icon name="bellOff" size={14} className="text-faint" />
            <span className="sr-only">{t('notifications.muted')}</span>
          </>
        )}
        {mentions > 0 && <Badge count={mentions} label={t('channels.mentions', { count: mentions })} />}
        {unread && mentions === 0 && <span className="sr-only">{t('channels.unread')}</span>}
      </NavLink>
      {unread && <span aria-hidden="true" className="absolute top-1/2 -left-2 h-2 w-1 -translate-y-1/2 rounded-r bg-text" />}
      {manage && (
        <IconButton
          icon="settings"
          size="sm"
          label={t('channels.editChannel', { name: channel.name })}
          className="absolute top-1/2 right-1 -translate-y-1/2 opacity-0 group-hover:opacity-100 focus:opacity-100"
          onClick={() => useUi.getState().openModal({ kind: 'editChannel', channelId: channel.id })}
        />
      )}
      {menu.anchor && <ChannelMenu channel={channel} anchor={menu.anchor} onClose={menu.close} onNotifications={() => setNotifyAnchor(menu.anchor)} />}
      {notifyAnchor && (
        <NotificationMenu
          conversation={{ kind: 'channel', id: channel.id }}
          anchor={notifyAnchor}
          onClose={() => setNotifyAnchor(null)}
          label={t('notifications.settings', { name: channel.name })}
        />
      )}
    </div>
  )
}

function ChannelMenu({
  channel,
  anchor,
  onClose,
  onNotifications,
}: {
  channel: ChannelView
  anchor: MenuAnchor
  onClose: () => void
  /** Opens the notification menu (text channels). */
  onNotifications?: () => void
}) {
  const { t } = useTranslation()
  const selfId = useRealtime((s) => s.selfId)
  const perms = useRealtime((s) => s.permissions)
  const rs = useRealtime((s) => s.readStates[`c:${channel.id}`])
  const manage = hasPermission(channel.permissions, Permission.ManageChannels)
  const owner = channel.is_temporary && channel.owner_id === selfId
  const openModal = useUi.getState().openModal
  const channels = useRealtime.getState().channels
  const up = computeStep(channels, channel.id, -1)
  const down = computeStep(channels, channel.id, 1)
  const reorder = manage && (canApplyMove(channels, up, perms) || canApplyMove(channels, down, perms))
  return (
    <Menu anchor={anchor} onClose={onClose} label={t('channels.menu', { name: channel.name })}>
      {channel.kind === 'text' && rs && rs.unread_count > 0 && <MenuItem icon="check" label={t('channels.markRead')} onSelect={() => markChannelRead(channel.id)} />}
      {onNotifications && <MenuItem icon="bell" label={t('notifications.title')} onSelect={onNotifications} />}
      {(manage || owner) && <MenuItem icon="settings" label={t('channels.edit')} onSelect={() => openModal({ kind: 'editChannel', channelId: channel.id })} />}
      {manage && channel.kind === 'category' && (
        <MenuItem icon="plus" label={t('channels.createChannel')} onSelect={() => openModal({ kind: 'createChannel', parentId: channel.id })} />
      )}
      {reorder && (
        <>
          <MenuItem icon="arrowUp" label={t('channels.moveUp')} disabled={!canApplyMove(channels, up, perms)} onSelect={() => void applyMove(up)} />
          <MenuItem icon="arrowDown" label={t('channels.moveDown')} disabled={!canApplyMove(channels, down, perms)} onSelect={() => void applyMove(down)} />
        </>
      )}
      {channel.kind !== 'category' && (
        <MenuItem
          icon="copy"
          label={t('channels.copyLink')}
          onSelect={() => {
            void navigator.clipboard?.writeText(`${window.location.origin}/channels/${channel.id}`).then(() => toast('ui.copied', 'success'))
          }}
        />
      )}
      {(manage || owner) && (
        <>
          <MenuSeparator />
          <MenuItem icon="trash" tone="danger" label={t('channels.delete')} onSelect={() => openModal({ kind: 'deleteChannel', channelId: channel.id })} />
        </>
      )}
    </Menu>
  )
}

function VoiceChannelItem({ channel, indent }: { channel: ChannelView; indent: { paddingLeft: string } }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const voice = useRealtime((s) => s.voice)
  const current = useVoice((s) => s.channelId)
  const recording = !!useChannelRecording(channel.id)
  const [askPassword, setAskPassword] = useState(false)
  const [userHint, setUserHint] = useState(false)
  const menu = useMenu()
  const dnd = useChannelDnd(channel)
  const members = channelVoiceStates(voice, channel.id)
  const canConnect = hasPermission(channel.permissions, Permission.Connect)
  const canMove = hasPermission(channel.permissions, Permission.MoveMembers)
  const manage = hasPermission(channel.permissions, Permission.ManageChannels)
  const full = channel.max_participants !== null && members.length >= channel.max_participants

  const join = async (password?: string) => {
    await useVoice.getState().joinChannel(channel.id, { password })
    setAskPassword(false)
    useUi.getState().setSidebarOpen(false)
    navigate(`/channels/${channel.id}`)
  }

  const onClick = () => {
    if (current === channel.id) {
      navigate(`/channels/${channel.id}`)
      useUi.getState().setSidebarOpen(false)
      return
    }
    if (channel.has_password) {
      setAskPassword(true)
      return
    }
    join().catch((err: unknown) => {
      if (isWrongPassword(err)) setAskPassword(true)
      else toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    })
  }

  // Members can be dragged onto another voice channel (MOVE_MEMBERS).
  const userDrop = canMove
    ? {
        onDragOver: (e: DragEvent<HTMLDivElement>) => {
          const drag = useDnd.getState().drag
          if (drag?.type !== 'user' || useRealtime.getState().voice[drag.id]?.channel_id === channel.id) return
          e.preventDefault()
          e.stopPropagation()
          e.dataTransfer.dropEffect = 'move'
          setUserHint(true)
        },
        onDragLeave: () => setUserHint(false),
        onDrop: (e: DragEvent<HTMLDivElement>) => {
          const drag = useDnd.getState().drag
          setUserHint(false)
          if (drag?.type !== 'user') return
          e.preventDefault()
          e.stopPropagation()
          useDnd.setState({ drag: null, hint: null })
          moveUser(drag.id, channel.id).catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))
        },
      }
    : {}

  return (
    <div className={`group relative rounded-md ${hintClass(dnd.hint)} ${userHint ? 'ring-2 ring-success' : ''}`} onContextMenu={menu.openAt} {...dnd.props} {...userDrop}>
      <button
        type="button"
        style={indent}
        disabled={!canConnect}
        onClick={onClick}
        className={`flex w-full items-center gap-2 rounded-md py-1.5 pr-8 text-left text-sm disabled:opacity-50 ${current === channel.id ? 'bg-surface-3 text-text' : 'text-muted hover:bg-surface-2 hover:text-text'}`}
        aria-label={recording ? t('apps.podcaster.joinRecorded', { name: channel.name }) : t('voice.joinChannel', { name: channel.name })}
      >
        <ChannelIcon name="volume" channel={channel} />
        <span className="flex-1 truncate">{channel.name}</span>
        <RecordingTag channelId={channel.id} />
        {channel.has_password && <Icon name="lock" size={12} className="text-faint" />}
        {channel.e2ee_enabled && <Icon name="shieldCheck" size={12} className="text-faint" />}
        {channel.max_participants !== null && (
          <span className={`text-[10px] tabular-nums ${full ? 'text-warning' : 'text-faint'}`}>
            {members.length}/{channel.max_participants}
          </span>
        )}
      </button>
      {manage && (
        <IconButton
          icon="settings"
          size="sm"
          label={t('channels.editChannel', { name: channel.name })}
          className="absolute top-0.5 right-1 opacity-0 group-hover:opacity-100 focus:opacity-100"
          onClick={() => useUi.getState().openModal({ kind: 'editChannel', channelId: channel.id })}
        />
      )}
      {members.length > 0 && (
        <ul className="mt-0.5 mb-1 flex flex-col gap-0.5" style={{ paddingLeft: `calc(${indent.paddingLeft} + 1.25rem)` }} aria-label={t('voice.membersOf', { name: channel.name })}>
          {members.map((vs) => (
            <VoiceMember key={vs.user_id} userId={vs.user_id} channelId={channel.id} draggable={canMove} />
          ))}
        </ul>
      )}
      {askPassword && <PasswordDialog channel={channel} onSubmit={join} onClose={() => setAskPassword(false)} />}
      {menu.anchor && <ChannelMenu channel={channel} anchor={menu.anchor} onClose={menu.close} />}
    </div>
  )
}

function isWrongPassword(err: unknown): boolean {
  return !!err && typeof err === 'object' && 'code' in err && err.code === 'wrong_password'
}

function VoiceMember({ userId, channelId, draggable }: { userId: string; channelId: string; draggable: boolean }) {
  const { t } = useTranslation()
  const user = useRealtime((s) => s.users[userId])
  const vs = useRealtime((s) => s.voice[userId])
  const selfId = useRealtime((s) => s.selfId)
  const current = useVoice((s) => s.channelId)
  const selfSpeaking = useVoice((s) => s.speaking)
  const level = useVoice((s) => s.levels[userId] ?? 0)
  const priority = useVoice((s) => !!s.priority[userId])
  const menu = useMenu()
  const [row, setRow] = useState<HTMLLIElement | null>(null)
  if (!vs) return null
  const speaking = userId === selfId ? selfSpeaking && current === channelId : level > 0
  const muted = vs.self_mute || vs.server_mute || vs.suppressed
  const deafened = vs.self_deaf || vs.server_deaf
  const name = displayName(user)
  return (
    <li
      ref={setRow}
      data-speaking={speaking || undefined}
      draggable={draggable && userId !== selfId}
      onDragStart={(e) => {
        e.stopPropagation()
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData(USER_MIME, userId)
        useDnd.setState({ drag: { type: 'user', id: userId }, hint: null })
      }}
      onContextMenu={menu.openAt}
      className="flex items-center gap-2 rounded px-1 py-0.5 text-sm text-muted hover:bg-surface-2"
    >
      <button
        type="button"
        onClick={(e) => menu.openFrom(e.currentTarget)}
        className="flex min-w-0 flex-1 items-center gap-2 text-left"
        aria-label={t('users.actionsFor', { name })}
        aria-haspopup="menu"
      >
        <UserAvatar name={name} url={user?.avatar_url} size={20} speaking={speaking} />
        <span className={`flex min-w-0 flex-1 items-center gap-1 ${speaking ? 'text-text' : ''}`}>
          <span className="truncate">{name}</span>
          <WoWMainTag userId={userId} size={14} />
        </span>
      </button>
      <RaidRoleBadge channelId={channelId} userId={userId} size={12} />
      <SoundboardTag userId={userId} compact />
      {priority && <Icon name="star" size={12} className="text-warning" />}
      {vs.video && <Icon name="camera" size={12} className="text-faint" />}
      {vs.screen && <span className="rounded bg-danger px-1 text-[9px] leading-3 font-bold text-white">{t('voice.live')}</span>}
      {muted && (
        <span title={t(vs.server_mute ? 'voice.serverMuted' : 'voice.muted')} className={vs.server_mute ? 'text-danger' : 'text-faint'}>
          <Icon name="micOff" size={12} />
          <span className="sr-only">{t(vs.server_mute ? 'voice.serverMuted' : 'voice.muted')}</span>
        </span>
      )}
      {deafened && (
        <span title={t('voice.deafened')} className={vs.server_deaf ? 'text-danger' : 'text-faint'}>
          <Icon name="headphonesOff" size={12} />
          <span className="sr-only">{t('voice.deafened')}</span>
        </span>
      )}
      {menu.anchor && <UserMenu userId={userId} anchor={menu.anchor} onClose={menu.close} ignore={row} />}
    </li>
  )
}

function PasswordDialog({ channel, onSubmit, onClose }: { channel: ChannelView; onSubmit: (password: string) => Promise<void>; onClose: () => void }) {
  const { t } = useTranslation()
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await onSubmit(password)
    } catch (err) {
      setError(apiErrorText(err))
      setBusy(false)
    }
  }
  return (
    <Dialog title={t('voice.passwordTitle', { name: channel.name })} onClose={onClose} size="sm">
      <form onSubmit={submit} className="flex flex-col gap-3">
        <TextField label={t('voice.password')} type="password" autoComplete="off" value={password} onChange={(e) => setPassword(e.target.value)} data-autofocus />
        {error && <Alert>{error}</Alert>}
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" busy={busy} disabled={!password}>
            {t('voice.join')}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

function DirectMessages() {
  const { t } = useTranslation()
  const dms = useRealtime((s) => s.dms)
  const users = useRealtime((s) => s.users)
  const readStates = useRealtime((s) => s.readStates)
  const notifications = useRealtime((s) => s.notifications)
  const perms = useRealtime((s) => s.permissions)
  const [creating, setCreating] = useState(false)
  const [menuFor, setMenuFor] = useState<{ id: string; anchor: MenuAnchor } | null>(null)
  const openMenu = (id: string, e: MouseEvent<HTMLElement>) => {
    e.preventDefault()
    // Keyboard-triggered context menus (Shift+F10, menu key) report 0/0.
    const keyboard = e.clientX === 0 && e.clientY === 0
    setMenuFor({ id, anchor: keyboard ? { rect: e.currentTarget.getBoundingClientRect() } : { x: e.clientX, y: e.clientY } })
  }
  const list = Object.values(dms).sort((a, b) => (b.last_message_at ?? '').localeCompare(a.last_message_at ?? ''))
  const canStart = hasPermission(perms, Permission.DirectMessages)
  if (list.length === 0 && !canStart) return null
  return (
    <section aria-labelledby="dm-heading" className="mt-5">
      <div className="mb-1 flex items-center justify-between px-2">
        <h2 id="dm-heading" className="text-xs font-semibold tracking-wide text-faint uppercase">
          {t('app.directMessages')}
        </h2>
        {canStart && <IconButton icon="plus" size="sm" label={t('dms.new')} onClick={() => setCreating(true)} />}
      </div>
      <ul className="flex flex-col gap-0.5">
        {list.map((dm) => {
          const user = users[dm.user_id]
          const rs = readStates[`d:${dm.id}`]
          const muted = !!notifications[`d:${dm.id}`]?.muted
          const unread = !muted && !!rs && rs.unread_count > 0
          return (
            <li key={dm.id} onContextMenu={(e) => openMenu(dm.id, e)}>
              <NavLink
                to={`/dms/${dm.id}`}
                onClick={() => useUi.getState().setSidebarOpen(false)}
                className={({ isActive }) =>
                  `flex items-center gap-2 rounded-md px-2 py-1.5 text-sm ${isActive ? 'bg-surface-3 text-text' : unread ? 'text-text hover:bg-surface-2' : muted ? 'text-faint hover:bg-surface-2 hover:text-muted' : 'text-muted hover:bg-surface-2 hover:text-text'}`
                }
              >
                <UserAvatar name={displayName(user)} url={user?.avatar_url} size={24} presence={user?.presence} />
                <span className={`flex-1 truncate ${unread ? 'font-semibold' : ''}`}>{displayName(user)}</span>
                {muted && (
                  <>
                    <Icon name="bellOff" size={14} className="text-faint" />
                    <span className="sr-only">{t('notifications.muted')}</span>
                  </>
                )}
                {rs && rs.mention_count > 0 && <Badge count={rs.mention_count} label={t('channels.mentions', { count: rs.mention_count })} />}
              </NavLink>
            </li>
          )
        })}
      </ul>
      {menuFor && (
        <NotificationMenu
          conversation={{ kind: 'dm', id: menuFor.id }}
          anchor={menuFor.anchor}
          onClose={() => setMenuFor(null)}
          label={t('notifications.settings', { name: displayName(users[dms[menuFor.id]?.user_id ?? '']) })}
        />
      )}
      {creating && <NewMessageDialog onClose={() => setCreating(false)} />}
    </section>
  )
}

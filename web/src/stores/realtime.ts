// Live server state from the WebSocket: channels, users, roles, presence,
// voice states, read states, DMs and typing indicators. `ready` replaces
// everything (also after a reconnect); events update it incrementally.

import { create } from 'zustand'
import type {
  AppView,
  ChannelView,
  CustomEmoji,
  DMView,
  Limits,
  MessageView,
  NotificationOverride,
  QuietHours,
  ReadState,
  ReadyPayload,
  RoleView,
  ServerEvents,
  ServerInfo,
  UserView,
  VoiceState,
} from '../api/types'
import type { SocketStatus } from '../api/ws'
import { mentionsUser } from '../lib/mentions'

export const TYPING_TTL_MS = 8000

export interface UpdateNotice {
  current: string
  latest: string
  url: string
  published_at: string
}

export interface RealtimeData {
  status: SocketStatus
  ready: boolean
  selfId: string | null
  sessionId: string | null
  permissions: number
  server: ServerInfo | null
  limits: Limits | null
  channels: Record<string, ChannelView>
  roles: Record<string, RoleView>
  users: Record<string, UserView>
  voice: Record<string, VoiceState>
  readStates: Record<string, ReadState>
  dms: Record<string, DMView>
  /** Custom server emojis by id. */
  emojis: Record<string, CustomEmoji>
  /** Notification settings by conversation key ("c:<id>" or "d:<id>"). */
  notifications: Record<string, NotificationOverride>
  quietHours: QuietHours | null
  /** Enabled apps by id. */
  apps: Record<string, AppView>
  /** conversation key → user id → expiry (ms since epoch) */
  typing: Record<string, Record<string, number>>
  updateNotice: UpdateNotice | null
}

export const initialRealtime: RealtimeData = {
  status: 'idle',
  ready: false,
  selfId: null,
  sessionId: null,
  permissions: 0,
  server: null,
  limits: null,
  channels: {},
  roles: {},
  users: {},
  voice: {},
  readStates: {},
  dms: {},
  emojis: {},
  notifications: {},
  quietHours: null,
  apps: {},
  typing: {},
  updateNotice: null,
}

function byId<T extends { id: string }>(list: T[]): Record<string, T> {
  const out: Record<string, T> = {}
  for (const item of list) out[item.id] = item
  return out
}

export function readStateKey(rs: { channel_id?: string; dm_id?: string }): string | null {
  if (rs.channel_id) return `c:${rs.channel_id}`
  if (rs.dm_id) return `d:${rs.dm_id}`
  return null
}

function without<T>(record: Record<string, T>, key: string): Record<string, T> {
  if (!(key in record)) return record
  const next = { ...record }
  delete next[key]
  return next
}

function withOverride(record: Record<string, NotificationOverride>, o: NotificationOverride): Record<string, NotificationOverride> {
  const key = readStateKey(o)
  if (!key) return record
  // The default setting has no row on the server.
  if (o.level === 'default' && !o.muted) return without(record, key)
  return { ...record, [key]: o }
}

export function applyReady(d: ReadyPayload): Partial<RealtimeData> {
  const readStates: Record<string, ReadState> = {}
  for (const rs of d.read_states) {
    const key = readStateKey(rs)
    if (key) readStates[key] = rs
  }
  const voice: Record<string, VoiceState> = {}
  for (const vs of d.voice_states) voice[vs.user_id] = vs
  return {
    ready: true,
    selfId: d.user_id,
    sessionId: d.session_id,
    permissions: d.permissions,
    server: d.server,
    limits: d.limits,
    channels: byId(d.channels),
    roles: byId(d.roles),
    users: byId(d.users),
    voice,
    readStates,
    dms: byId(d.dms),
    emojis: byId(d.emojis ?? []),
    notifications: (d.notifications?.overrides ?? []).reduce(withOverride, {}),
    quietHours: d.notifications?.quiet_hours ?? null,
    apps: byId(d.apps ?? []),
    typing: {},
  }
}

/** Updates read states for a new message (unread and mention counters). */
export function readStateForMessage(state: RealtimeData, msg: MessageView): Record<string, ReadState> | null {
  const key = readStateKey(msg)
  if (!key) return null
  const prev = state.readStates[key]
  const own = msg.author_id !== null && msg.author_id === state.selfId
  const roleIds = state.selfId ? state.users[state.selfId]?.role_ids : undefined
  const mentioned = !own && (msg.mentions_everyone || mentionsUser(msg, state.selfId, roleIds))
  const next: ReadState = {
    channel_id: msg.channel_id,
    dm_id: msg.dm_id,
    last_read_message_id: own ? msg.id : (prev?.last_read_message_id ?? null),
    last_message_id: msg.id,
    unread_count: own ? 0 : Math.min(100, (prev?.unread_count ?? 0) + 1),
    mention_count: own ? 0 : (prev?.mention_count ?? 0) + (mentioned || msg.dm_id ? 1 : 0),
  }
  return { ...state.readStates, [key]: next }
}

type EventPayload<K extends keyof ServerEvents> = ServerEvents[K]

/** Pure reducer for server events; returns the changed fields or null. */
export function reduceEvent(state: RealtimeData, type: string, payload: unknown): Partial<RealtimeData> | null {
  switch (type) {
    case 'ready':
      return applyReady(payload as ReadyPayload)
    case 'presence.update': {
      const d = payload as EventPayload<'presence.update'>
      const user = state.users[d.user_id]
      if (!user || user.presence === d.presence) return null
      return { users: { ...state.users, [d.user_id]: { ...user, presence: d.presence } } }
    }
    case 'user.updated': {
      const u = payload as UserView
      return { users: { ...state.users, [u.id]: u } }
    }
    case 'user.deleted': {
      const d = payload as EventPayload<'user.deleted'>
      return { users: without(state.users, d.id), voice: without(state.voice, d.id) }
    }
    case 'channels.update': {
      const d = payload as EventPayload<'channels.update'>
      const channels = byId(d.channels)
      // Drop voice states of channels that are no longer visible.
      const voice: Record<string, VoiceState> = {}
      for (const [uid, vs] of Object.entries(state.voice)) if (channels[vs.channel_id]) voice[uid] = vs
      return { channels, permissions: d.permissions, voice }
    }
    case 'roles.update': {
      const d = payload as EventPayload<'roles.update'>
      return { roles: byId(d.roles) }
    }
    case 'emojis.update': {
      const d = payload as EventPayload<'emojis.update'>
      return { emojis: byId(d.emojis) }
    }
    case 'server.update':
      return { server: payload as EventPayload<'server.update'> }
    case 'notifications.updated': {
      const d = payload as EventPayload<'notifications.updated'>
      if (d.override) return { notifications: withOverride(state.notifications, d.override) }
      if (d.quiet_hours) return { quietHours: d.quiet_hours }
      return null
    }
    case 'voice.state': {
      const vs = payload as VoiceState
      return { voice: { ...state.voice, [vs.user_id]: vs } }
    }
    case 'voice.left': {
      const d = payload as EventPayload<'voice.left'>
      const cur = state.voice[d.user_id]
      if (!cur || cur.channel_id !== d.channel_id) return null
      return { voice: without(state.voice, d.user_id) }
    }
    case 'typing.start': {
      const d = payload as EventPayload<'typing.start'>
      const key = readStateKey(d)
      if (!key || d.user_id === state.selfId) return null
      return {
        typing: { ...state.typing, [key]: { ...(state.typing[key] ?? {}), [d.user_id]: Date.now() + TYPING_TTL_MS } },
      }
    }
    case 'message.created': {
      const msg = payload as MessageView
      const changes: Partial<RealtimeData> = {}
      const readStates = readStateForMessage(state, msg)
      if (readStates) changes.readStates = readStates
      const key = readStateKey(msg)
      if (key && msg.author_id && state.typing[key]?.[msg.author_id]) {
        changes.typing = { ...state.typing, [key]: without(state.typing[key], msg.author_id) }
      }
      if (msg.dm_id && state.dms[msg.dm_id]) {
        changes.dms = { ...state.dms, [msg.dm_id]: { ...state.dms[msg.dm_id], last_message_at: msg.created_at } }
      }
      return changes
    }
    case 'read_state.updated': {
      const d = payload as EventPayload<'read_state.updated'>
      const key = readStateKey(d)
      if (!key) return null
      const prev = state.readStates[key]
      return {
        readStates: {
          ...state.readStates,
          [key]: {
            channel_id: d.channel_id,
            dm_id: d.dm_id,
            last_read_message_id: d.last_read_message_id,
            last_message_id: prev?.last_message_id ?? d.last_read_message_id,
            unread_count: prev && prev.last_message_id && prev.last_message_id > d.last_read_message_id ? prev.unread_count : 0,
            mention_count: d.mention_count,
          },
        },
      }
    }
    case 'dm.created': {
      const dm = payload as DMView
      return { dms: { ...state.dms, [dm.id]: dm } }
    }
    case 'dm.read': {
      const d = payload as EventPayload<'dm.read'>
      const dm = state.dms[d.dm_id]
      // Acks can arrive out of order: keep the furthest position.
      if (!dm || d.user_id !== dm.user_id || (dm.peer_last_read_message_id && dm.peer_last_read_message_id >= d.last_read_message_id)) return null
      return { dms: { ...state.dms, [d.dm_id]: { ...dm, peer_last_read_message_id: d.last_read_message_id } } }
    }
    case 'apps.update': {
      const d = payload as EventPayload<'apps.update'>
      return { apps: byId(d.apps) }
    }
    case 'admin.update_available':
      return { updateNotice: payload as UpdateNotice }
    default:
      return null
  }
}

/** Ends timed mutes that ran out; returns null when nothing changed. */
export function pruneMutes(notifications: Record<string, NotificationOverride>, now: number): Record<string, NotificationOverride> | null {
  let next: Record<string, NotificationOverride> | null = null
  for (const [key, o] of Object.entries(notifications)) {
    if (!o.muted || !o.muted_until || Date.parse(o.muted_until) > now) continue
    next ??= { ...notifications }
    if (o.level === 'default') delete next[key]
    else next[key] = { ...o, muted: false, muted_until: null }
  }
  return next
}

/** Removes expired typing entries; returns null when nothing changed. */
export function pruneTyping(typing: RealtimeData['typing'], now: number): RealtimeData['typing'] | null {
  let changed = false
  const next: RealtimeData['typing'] = {}
  for (const [key, users] of Object.entries(typing)) {
    const kept: Record<string, number> = {}
    for (const [uid, exp] of Object.entries(users)) {
      if (exp > now) kept[uid] = exp
      else changed = true
    }
    if (Object.keys(kept).length > 0) next[key] = kept
    else if (Object.keys(users).length > 0) changed = true
  }
  return changed ? next : null
}

interface RealtimeActions {
  setStatus: (s: SocketStatus) => void
  apply: (type: string, payload: unknown) => void
  markRead: (key: string, messageId: string) => void
  /** Drops expired typing indicators and ends timed mutes that ran out. */
  tick: () => void
  dismissUpdate: () => void
  /** Replaces the DM list (after GET /api/dms). */
  setDMs: (dms: DMView[]) => void
  /** Replaces the custom emojis (after GET /api/emojis, renews their URLs). */
  setEmojis: (emojis: CustomEmoji[]) => void
  reset: () => void
}

export const useRealtime = create<RealtimeData & RealtimeActions>((set, get) => ({
  ...initialRealtime,
  setStatus: (status) => set({ status }),
  apply(type, payload) {
    const changes = reduceEvent(get(), type, payload)
    if (changes) set(changes)
  },
  markRead(key, messageId) {
    const prev = get().readStates[key]
    const [kind, id] = key.split(':', 2)
    set({
      readStates: {
        ...get().readStates,
        [key]: {
          channel_id: kind === 'c' ? id : undefined,
          dm_id: kind === 'd' ? id : undefined,
          last_read_message_id: messageId,
          last_message_id: prev?.last_message_id && prev.last_message_id > messageId ? prev.last_message_id : messageId,
          unread_count: 0,
          mention_count: 0,
        },
      },
    })
  },
  tick() {
    const now = Date.now()
    const typing = pruneTyping(get().typing, now)
    const notifications = pruneMutes(get().notifications, now)
    if (typing || notifications) set({ ...(typing && { typing }), ...(notifications && { notifications }) })
  },
  dismissUpdate: () => set({ updateNotice: null }),
  setDMs: (dms) => set({ dms: byId(dms) }),
  setEmojis: (emojis) => set({ emojis: byId(emojis) }),
  reset: () => set({ ...initialRealtime }),
}))

// ---------------------------------------------------------------------------
// Selectors and helpers
// ---------------------------------------------------------------------------

/** The end of an active timeout, or null. */
export function timeoutEnd(user: Pick<UserView, 'timeout_until'> | null | undefined, now = Date.now()): Date | null {
  if (!user?.timeout_until) return null
  const end = new Date(user.timeout_until)
  return end.getTime() > now ? end : null
}

/**
 * Members of this server. Authors from shared channels of other servers are
 * known here too, but they are no members (no member list, no DMs).
 */
export function memberList(users: Record<string, UserView>): UserView[] {
  return Object.values(users).filter((u) => !u.is_remote)
}

export function displayName(user: Pick<UserView, 'username' | 'display_name'> | null | undefined): string {
  if (!user) return '?'
  return user.display_name?.trim() || user.username
}

/** The name of a mentioned role ("?" for deleted roles and roles of other servers). */
export function roleName(role: Pick<RoleView, 'name'> | null | undefined): string {
  return role?.name ?? '?'
}

/** The name shown for a message: the webhook's name or the author's. */
export function authorName(m: Pick<MessageView, 'author_id' | 'author_name'>, users: Record<string, UserView>): string {
  return m.author_name || displayName(m.author_id ? users[m.author_id] : undefined)
}

export interface ChannelNode {
  channel: ChannelView
  children: ChannelNode[]
}

/** Builds the sorted channel tree (categories first, then by position and name). */
export function channelTree(channels: Record<string, ChannelView>): ChannelNode[] {
  const nodes = new Map<string, ChannelNode>()
  for (const c of Object.values(channels)) nodes.set(c.id, { channel: c, children: [] })
  const roots: ChannelNode[] = []
  for (const node of nodes.values()) {
    const parent = node.channel.parent_id ? nodes.get(node.channel.parent_id) : undefined
    if (parent) parent.children.push(node)
    else roots.push(node)
  }
  const sort = (list: ChannelNode[]) => {
    list.sort(
      (a, b) =>
        a.channel.position - b.channel.position ||
        a.channel.name.localeCompare(b.channel.name) ||
        a.channel.id.localeCompare(b.channel.id),
    )
    for (const n of list) sort(n.children)
  }
  sort(roots)
  return roots
}

/** Voice states of one channel, ordered by join time. */
export function channelVoiceStates(voice: Record<string, VoiceState>, channelId: string): VoiceState[] {
  return Object.values(voice)
    .filter((vs) => vs.channel_id === channelId)
    .sort((a, b) => a.joined_at.localeCompare(b.joined_at) || a.user_id.localeCompare(b.user_id))
}

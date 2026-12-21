// Message history per conversation (channel or DM), with optimistic sends
// that are reconciled through the client nonce.

import { create } from 'zustand'
import {
  ackConversation,
  addReaction,
  conversationKey,
  deleteMessage,
  editMessage,
  listMessages,
  parseConversationKey,
  removeReaction,
  sendMessage,
  type Conversation,
} from '../api/chat'
import { isApiError } from '../api/errors'
import type { AttachmentView, MessageView, ReactionEvent, ReactionView } from '../api/types'
import { randomId } from '../lib/id'
import { useRealtime } from './realtime'

export const PAGE_SIZE = 50
/** Messages kept in memory per conversation (older ones are reloaded on demand). */
export const MAX_KEPT = 500

export type SendState = 'sending' | 'failed'

export interface LocalMessage extends MessageView {
  /** Set while an optimistic message is not confirmed by the server. */
  sendState?: SendState
  sendError?: string
}

export interface Thread {
  /** Oldest first. */
  items: LocalMessage[]
  loading: boolean
  loaded: boolean
  hasMore: boolean
  /** After jumping to an old message: newer messages are not loaded yet. */
  hasNewer: boolean
  error: string | null
}

const EMPTY_THREAD: Thread = { items: [], loading: false, loaded: false, hasMore: true, hasNewer: false, error: null }

/** Message ids are UUIDv7, so string order is chronological order. */
export function compareMessages(a: MessageView, b: MessageView): number {
  if (a.id.startsWith('local:') !== b.id.startsWith('local:')) return a.id.startsWith('local:') ? 1 : -1
  return a.created_at === b.created_at ? a.id.localeCompare(b.id) : a.created_at.localeCompare(b.created_at)
}

/** Inserts or replaces a message (matching id, or nonce for optimistic ones). */
export function upsertMessage(items: LocalMessage[], msg: MessageView): LocalMessage[] {
  const idx = items.findIndex((m) => m.id === msg.id || (msg.nonce && m.nonce === msg.nonce && m.sendState))
  let next: LocalMessage[]
  if (idx >= 0) {
    next = items.slice()
    next[idx] = { ...msg }
  } else {
    next = [...items, { ...msg }]
  }
  next.sort(compareMessages)
  return next
}

/** Merges a history page (any order) into the list. */
export function mergePage(items: LocalMessage[], page: MessageView[]): LocalMessage[] {
  const map = new Map(items.map((m) => [m.id, m]))
  for (const m of page) map.set(m.id, { ...m })
  return [...map.values()].sort(compareMessages)
}

/** Adds or removes one user's reaction; set semantics, so events may repeat. */
export function applyReaction(reactions: ReactionView[], emoji: string, userId: string, added: boolean): ReactionView[] {
  const idx = reactions.findIndex((r) => r.emoji === emoji)
  if (added) {
    if (idx < 0) return [...reactions, { emoji, user_ids: [userId] }]
    if (reactions[idx].user_ids.includes(userId)) return reactions
    const next = reactions.slice()
    next[idx] = { emoji, user_ids: [...reactions[idx].user_ids, userId] }
    return next
  }
  if (idx < 0 || !reactions[idx].user_ids.includes(userId)) return reactions
  const users = reactions[idx].user_ids.filter((id) => id !== userId)
  return users.length > 0 ? reactions.map((r, i) => (i === idx ? { emoji, user_ids: users } : r)) : reactions.filter((_, i) => i !== idx)
}

interface MessagesState {
  threads: Record<string, Thread>
  /** The conversation the user is looking at (acks new messages). */
  focused: string | null
  load: (c: Conversation) => Promise<void>
  loadOlder: (c: Conversation) => Promise<void>
  /** Loads the next page after the newest loaded message (after a jump). */
  loadNewer: (c: Conversation) => Promise<void>
  /** Replaces the loaded history with the messages around `messageId`. */
  jumpTo: (c: Conversation, messageId: string) => Promise<void>
  /** Leaves a jumped-to position and shows the latest messages again. */
  jumpToPresent: (c: Conversation) => Promise<void>
  send: (c: Conversation, content: string, opts?: { replyTo?: string; attachments?: AttachmentView[] }) => Promise<void>
  retry: (c: Conversation, localId: string) => Promise<void>
  discard: (c: Conversation, localId: string) => void
  edit: (id: string, content: string) => Promise<void>
  remove: (id: string) => Promise<void>
  setFocused: (c: Conversation | null) => void
  ack: (c: Conversation) => void
  applyCreated: (msg: MessageView) => void
  applyUpdated: (msg: MessageView) => void
  applyDeleted: (d: { id: string; channel_id?: string; dm_id?: string }) => void
  applyReaction: (ev: ReactionEvent, added: boolean) => void
  /** Adds or removes the own reaction, shown at once and undone if the request fails. */
  toggleReaction: (message: MessageView, emoji: string) => Promise<void>
  /** After a reconnect: loaded threads may have missed events. */
  invalidate: () => void
  reset: () => void
}

function keyOf(msg: { channel_id?: string; dm_id?: string }): string | null {
  if (msg.channel_id) return `c:${msg.channel_id}`
  if (msg.dm_id) return `d:${msg.dm_id}`
  return null
}

const ackTimers = new Map<string, ReturnType<typeof setTimeout>>()

export const useMessages = create<MessagesState>((set, get) => {
  const patch = (key: string, fn: (t: Thread) => Partial<Thread>) => {
    const cur = get().threads[key] ?? EMPTY_THREAD
    set({ threads: { ...get().threads, [key]: { ...cur, ...fn(cur) } } })
  }

  const trim = (items: LocalMessage[]): { items: LocalMessage[]; trimmed: boolean } =>
    items.length > MAX_KEPT ? { items: items.slice(items.length - MAX_KEPT), trimmed: true } : { items, trimmed: false }

  const submit = async (c: Conversation, local: LocalMessage) => {
    const key = conversationKey(c)
    try {
      const msg = await sendMessage(c, {
        content: local.content,
        reply_to_id: local.reply_to_id ?? undefined,
        attachment_ids: local.attachments.map((a) => a.id),
        nonce: local.nonce,
      })
      patch(key, (t) => ({ items: upsertMessage(t.items, { ...msg, nonce: local.nonce }) }))
      useRealtime.getState().markRead(key, msg.id)
    } catch (err) {
      const code = isApiError(err) ? err.code : 'network_error'
      patch(key, (t) => ({
        items: t.items.map((m) => (m.id === local.id ? { ...m, sendState: 'failed', sendError: code } : m)),
      }))
    }
  }

  return {
    threads: {},
    focused: null,

    async load(c) {
      const key = conversationKey(c)
      const cur = get().threads[key]
      if (cur?.loading || cur?.loaded) return
      patch(key, () => ({ loading: true, error: null }))
      try {
        const page = await listMessages(c, { limit: PAGE_SIZE })
        patch(key, (t) => ({
          items: mergePage(t.items, page),
          loading: false,
          loaded: true,
          hasMore: page.length === PAGE_SIZE,
        }))
      } catch (err) {
        patch(key, () => ({ loading: false, error: isApiError(err) ? err.code : 'network_error' }))
      }
    },

    async loadOlder(c) {
      const key = conversationKey(c)
      const cur = get().threads[key]
      if (!cur || cur.loading || !cur.hasMore) return
      const oldest = cur.items.find((m) => !m.sendState)
      patch(key, () => ({ loading: true }))
      try {
        const page = await listMessages(c, { limit: PAGE_SIZE, before: oldest?.id })
        patch(key, (t) => ({ items: mergePage(t.items, page), loading: false, hasMore: page.length === PAGE_SIZE }))
      } catch (err) {
        patch(key, () => ({ loading: false, error: isApiError(err) ? err.code : 'network_error' }))
      }
    },

    async loadNewer(c) {
      const key = conversationKey(c)
      const cur = get().threads[key]
      if (!cur || cur.loading || !cur.hasNewer) return
      const newest = [...cur.items].reverse().find((m) => !m.sendState)
      if (!newest) return
      patch(key, () => ({ loading: true }))
      try {
        const page = await listMessages(c, { limit: PAGE_SIZE, after: newest.id })
        patch(key, (t) => {
          const merged = mergePage(t.items, page)
          const trimmed = merged.length > MAX_KEPT
          return {
            items: trimmed ? merged.slice(merged.length - MAX_KEPT) : merged,
            loading: false,
            hasNewer: page.length === PAGE_SIZE,
            hasMore: t.hasMore || trimmed,
          }
        })
      } catch (err) {
        patch(key, () => ({ loading: false, error: isApiError(err) ? err.code : 'network_error' }))
      }
    },

    async jumpTo(c, messageId) {
      const key = conversationKey(c)
      const cur = get().threads[key]
      if (cur?.items.some((m) => m.id === messageId)) return
      patch(key, () => ({ loading: true, error: null }))
      try {
        const page = await listMessages(c, { limit: PAGE_SIZE, around: messageId })
        const latest = useRealtime.getState().readStates[key]?.last_message_id ?? null
        const newest = page.reduce<string | null>((acc, m) => (acc === null || m.id > acc ? m.id : acc), null)
        patch(key, (t) => ({
          items: mergePage(
            t.items.filter((m) => m.sendState),
            page,
          ),
          loading: false,
          loaded: true,
          hasMore: true,
          hasNewer: latest !== null && newest !== null && newest < latest,
        }))
      } catch (err) {
        patch(key, () => ({ loading: false, error: isApiError(err) ? err.code : 'network_error' }))
        throw err
      }
    },

    async jumpToPresent(c) {
      const key = conversationKey(c)
      const cur = get().threads[key]
      if (!cur?.hasNewer) return
      set({ threads: { ...get().threads, [key]: { ...EMPTY_THREAD, items: cur.items.filter((m) => m.sendState) } } })
      await get().load(c)
    },

    async send(c, content, opts = {}) {
      const key = conversationKey(c)
      if (get().threads[key]?.hasNewer) await get().jumpToPresent(c)
      const nonce = randomId(16)
      const selfId = useRealtime.getState().selfId
      const local: LocalMessage = {
        id: `local:${nonce}`,
        channel_id: c.kind === 'channel' ? c.id : undefined,
        dm_id: c.kind === 'dm' ? c.id : undefined,
        author_id: selfId,
        kind: 'default',
        content,
        reply_to_id: opts.replyTo ?? null,
        mentions_everyone: false,
        mention_roles: [],
        mentions: [],
        attachments: opts.attachments ?? [],
        embeds: [],
        reactions: [],
        reply_count: 0,
        pinned_at: null,
        pinned_by: null,
        created_at: new Date().toISOString(),
        edited_at: null,
        nonce,
        sendState: 'sending',
      }
      patch(key, (t) => ({ items: [...t.items, local] }))
      await submit(c, local)
    },

    async retry(c, localId) {
      const key = conversationKey(c)
      const local = get().threads[key]?.items.find((m) => m.id === localId)
      if (!local || local.sendState !== 'failed') return
      patch(key, (t) => ({ items: t.items.map((m) => (m.id === localId ? { ...m, sendState: 'sending', sendError: undefined } : m)) }))
      await submit(c, { ...local, sendState: 'sending' })
    },

    discard(c, localId) {
      patch(conversationKey(c), (t) => ({ items: t.items.filter((m) => m.id !== localId) }))
    },

    async edit(id, content) {
      const msg = await editMessage(id, content)
      get().applyUpdated(msg)
    },

    async remove(id) {
      await deleteMessage(id)
      for (const [key, t] of Object.entries(get().threads)) {
        if (t.items.some((m) => m.id === id)) patch(key, (cur) => ({ items: cur.items.filter((m) => m.id !== id) }))
      }
    },

    setFocused(c) {
      const key = c ? conversationKey(c) : null
      set({ focused: key })
      if (c) get().ack(c)
    },

    ack(c) {
      const key = conversationKey(c)
      const rs = useRealtime.getState().readStates[key]
      const thread = get().threads[key]
      const latest = thread?.hasNewer
        ? (rs?.last_message_id ?? null)
        : ([...(thread?.items ?? [])].reverse().find((m) => !m.sendState)?.id ?? rs?.last_message_id ?? null)
      if (!latest) return
      if (rs && rs.last_read_message_id === latest && rs.unread_count === 0 && rs.mention_count === 0) return
      useRealtime.getState().markRead(key, latest)
      clearTimeout(ackTimers.get(key))
      ackTimers.set(
        key,
        setTimeout(() => {
          ackTimers.delete(key)
          ackConversation(c, latest).catch((err: unknown) => console.warn('ack failed', err))
        }, 400),
      )
    },

    applyCreated(msg) {
      const key = keyOf(msg)
      if (!key) return
      const thread = get().threads[key]
      // While an older part of the history is shown, new messages arrive
      // with the next "load newer" request instead.
      if (thread?.loaded && !thread.hasNewer) {
        const { items, trimmed } = trim(upsertMessage(thread.items, msg))
        patch(key, (t) => ({ items, hasMore: t.hasMore || trimmed }))
      }
      if (get().focused === key && typeof document !== 'undefined' && document.visibilityState === 'visible') {
        const c = parseConversationKey(key)
        if (c) get().ack(c)
      }
    },

    applyUpdated(msg) {
      const key = keyOf(msg)
      if (!key) return
      const thread = get().threads[key]
      if (!thread?.items.some((m) => m.id === msg.id)) return
      patch(key, (t) => ({ items: t.items.map((m) => (m.id === msg.id ? { ...msg } : m)) }))
    },

    applyDeleted(d) {
      const key = keyOf(d)
      if (!key) return
      const thread = get().threads[key]
      if (!thread) return
      patch(key, (t) => ({ items: t.items.filter((m) => m.id !== d.id) }))
    },

    applyReaction(ev, added) {
      const key = keyOf(ev)
      if (!key) return
      const thread = get().threads[key]
      if (!thread?.items.some((m) => m.id === ev.message_id)) return
      patch(key, (t) => ({
        items: t.items.map((m) => (m.id === ev.message_id ? { ...m, reactions: applyReaction(m.reactions, ev.emoji, ev.user_id, added) } : m)),
      }))
    },

    async toggleReaction(message, emoji) {
      const selfId = useRealtime.getState().selfId
      if (!selfId) return
      const ev: ReactionEvent = { message_id: message.id, channel_id: message.channel_id, dm_id: message.dm_id, user_id: selfId, emoji }
      const key = keyOf(message)
      const current = key ? get().threads[key]?.items.find((m) => m.id === message.id) : undefined
      const had = (current ?? message).reactions.some((r) => r.emoji === emoji && r.user_ids.includes(selfId))
      get().applyReaction(ev, !had)
      try {
        await (had ? removeReaction(message.id, emoji) : addReaction(message.id, emoji))
      } catch (err) {
        get().applyReaction(ev, had)
        throw err
      }
    },

    invalidate() {
      const threads: Record<string, Thread> = {}
      for (const [key, t] of Object.entries(get().threads)) {
        // Keep unsent messages; history is reloaded when the thread is shown.
        threads[key] = { ...EMPTY_THREAD, items: t.items.filter((m) => m.sendState) }
      }
      set({ threads })
      const focused = get().focused
      const c = focused ? parseConversationKey(focused) : null
      if (c) void get().load(c)
    },

    reset() {
      for (const t of ackTimers.values()) clearTimeout(t)
      ackTimers.clear()
      set({ threads: {}, focused: null })
    },
  }
})

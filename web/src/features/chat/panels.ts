// Shared helpers of the conversation side panels.

import type { MessageView, ReactionEvent } from '../../api/types'
import { applyReaction } from '../../stores/messages'

/** The side panel beside a conversation. */
export type PanelState = { kind: 'search' } | { kind: 'pins' } | { kind: 'media' } | { kind: 'table' } | { kind: 'thread'; id: string }

/** Store key ("c:<id>" or "d:<id>") of the conversation a message belongs to. */
export function messageConversationKey(m: { channel_id?: string; dm_id?: string }): string | null {
  if (m.channel_id) return `c:${m.channel_id}`
  if (m.dm_id) return `d:${m.dm_id}`
  return null
}

/** Applies a message update to the pin list (latest pin first). */
export function applyPinUpdate(list: MessageView[], m: MessageView): MessageView[] {
  const rest = list.filter((x) => x.id !== m.id)
  if (!m.pinned_at) return rest.length === list.length ? list : rest
  return [...rest, m].sort((a, b) => (b.pinned_at ?? '').localeCompare(a.pinned_at ?? ''))
}

/** A thread as shown in the thread panel. */
export interface ThreadData {
  message: MessageView
  /** Oldest first. */
  replies: MessageView[]
  /** More replies exist after the loaded ones. */
  hasMore: boolean
  /** The thread's message was deleted. */
  deleted: boolean
}

/** Applies a realtime event to a loaded thread; returns the same object when nothing changed. */
export function applyThreadEvent(
  d: ThreadData,
  ev:
    | { type: 'created'; message: MessageView }
    | { type: 'updated'; message: MessageView }
    | { type: 'deleted'; id: string }
    | { type: 'reaction'; event: ReactionEvent; added: boolean },
): ThreadData {
  switch (ev.type) {
    case 'created': {
      const m = ev.message
      // While older replies are still unloaded, new ones arrive with "load more".
      if (m.reply_to_id !== d.message.id || d.hasMore || d.replies.some((r) => r.id === m.id)) return d
      return { ...d, replies: [...d.replies, m].sort((a, b) => a.id.localeCompare(b.id)) }
    }
    case 'updated': {
      const m = ev.message
      if (m.id === d.message.id) return { ...d, message: m }
      if (!d.replies.some((r) => r.id === m.id)) return d
      return { ...d, replies: d.replies.map((r) => (r.id === m.id ? m : r)) }
    }
    case 'deleted':
      if (ev.id === d.message.id) return { ...d, deleted: true }
      if (!d.replies.some((r) => r.id === ev.id)) return d
      return { ...d, replies: d.replies.filter((r) => r.id !== ev.id) }
    case 'reaction': {
      const { event: e, added } = ev
      const apply = (m: MessageView) => (m.id === e.message_id ? { ...m, reactions: applyReaction(m.reactions, e.emoji, e.user_id, added) } : m)
      if (e.message_id === d.message.id) return { ...d, message: apply(d.message) }
      if (!d.replies.some((r) => r.id === e.message_id)) return d
      return { ...d, replies: d.replies.map(apply) }
    }
  }
}

/** Number of distinct messages in a media page (pages are counted in messages). */
export function mediaPageMessages(items: { message_id: string }[]): number {
  return new Set(items.map((i) => i.message_id)).size
}

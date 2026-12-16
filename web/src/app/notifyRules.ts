// Rules for announcing new messages (pure, see notify.ts for the effects).

import type { MessageView, PresencePreference } from '../api/types'

export interface NotifyContext {
  selfId: string | null
  presence: PresencePreference | undefined
  /** Conversation key the user is looking at ("c:<id>" or "d:<id>"). */
  focused: string | null
  /** The page is visible and the window has focus. */
  attentive: boolean
}

export interface NotifyDecision {
  sound: 'message' | 'mention' | null
  notify: boolean
}

const NONE: NotifyDecision = { sound: null, notify: false }

export function conversationOf(msg: Pick<MessageView, 'channel_id' | 'dm_id'>): string | null {
  if (msg.channel_id) return `c:${msg.channel_id}`
  if (msg.dm_id) return `d:${msg.dm_id}`
  return null
}

/**
 * Decides how a new message is announced. Mentions and direct messages get
 * the mention cue and a desktop notification unless the user is already
 * reading that conversation; other messages only chime in the conversation
 * the user has open while the window is in the background. Do not disturb
 * silences everything.
 */
export function decideNotification(
  msg: Pick<MessageView, 'author_id' | 'kind' | 'channel_id' | 'dm_id' | 'mentions' | 'mentions_everyone'>,
  ctx: NotifyContext,
): NotifyDecision {
  if (msg.kind !== 'default' || !msg.author_id || msg.author_id === ctx.selfId) return NONE
  if (ctx.presence === 'dnd') return NONE
  const key = conversationOf(msg)
  if (!key) return NONE
  const reading = ctx.attentive && ctx.focused === key
  if (reading) return NONE
  const direct = !!msg.dm_id || msg.mentions_everyone || (ctx.selfId !== null && msg.mentions.includes(ctx.selfId))
  if (direct) return { sound: 'mention', notify: !ctx.attentive }
  if (ctx.focused === key) return { sound: 'message', notify: false }
  return NONE
}

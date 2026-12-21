// Rules for announcing new messages (pure, see notify.ts for the effects).

import type { MessageView, NotificationLevel, NotificationOverride, PresencePreference, QuietHours } from '../api/types'
import { mentionsUser } from '../lib/mentions'

export interface NotifyContext {
  selfId: string | null
  /** Roles of the user: mentions of these roles count as mentions. */
  roleIds?: readonly string[]
  presence: PresencePreference | undefined
  /** Conversation key the user is looking at ("c:<id>" or "d:<id>"). */
  focused: string | null
  /** The page is visible and the window has focus. */
  attentive: boolean
  /** Notification level of the message's conversation (default: "default"). */
  level?: NotificationLevel
  /** The conversation is muted. */
  muted?: boolean
  /** The user's quiet hours are active. */
  quiet?: boolean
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
 * the user has open while the window is in the background, or anywhere for
 * channels with the level "all". Role mentions count like mentions of the
 * user; the level "mentions" ignores @everyone.
 * Do not disturb, quiet hours, a mute and the level "none" silence
 * everything.
 */
export function decideNotification(
  msg: Pick<MessageView, 'author_id' | 'webhook_id' | 'kind' | 'channel_id' | 'dm_id' | 'mentions' | 'mention_roles' | 'mentions_everyone'>,
  ctx: NotifyContext,
): NotifyDecision {
  if (msg.kind !== 'default' || (!msg.author_id && !msg.webhook_id) || msg.author_id === ctx.selfId) return NONE
  if (ctx.presence === 'dnd' || ctx.quiet || ctx.muted) return NONE
  const level = ctx.level ?? 'default'
  if (level === 'none') return NONE
  const key = conversationOf(msg)
  if (!key) return NONE
  const reading = ctx.attentive && ctx.focused === key
  if (reading) return NONE
  const mentioned = mentionsUser(msg, ctx.selfId, ctx.roleIds)
  const direct = !!msg.dm_id || mentioned || (msg.mentions_everyone && level !== 'mentions')
  if (direct) return { sound: 'mention', notify: !ctx.attentive }
  if (level === 'all') return { sound: 'message', notify: !ctx.attentive }
  if (ctx.focused === key) return { sound: 'message', notify: false }
  return NONE
}

/** Whether a conversation setting mutes it at `now` (ms since epoch). */
export function isMuted(o: Pick<NotificationOverride, 'muted' | 'muted_until'> | null | undefined, now: number): boolean {
  if (!o?.muted) return false
  return !o.muted_until || Date.parse(o.muted_until) > now
}

const WEEKDAYS: Record<string, number> = { Mon: 0, Tue: 1, Wed: 2, Thu: 3, Fri: 4, Sat: 5, Sun: 6 }
const clocks = new Map<string, Intl.DateTimeFormat>()

function clockFormat(timeZone: string): Intl.DateTimeFormat {
  let f = clocks.get(timeZone)
  if (!f) {
    try {
      f = new Intl.DateTimeFormat('en-US', { timeZone, hourCycle: 'h23', weekday: 'short', hour: '2-digit', minute: '2-digit' })
    } catch {
      f = clockFormat('UTC')
    }
    clocks.set(timeZone, f)
  }
  return f
}

/** Minutes after midnight and weekday (0 = Monday) of an instant in a time zone (unknown zones use UTC). */
export function zonedClock(now: number, timeZone: string): { minute: number; day: number } {
  let hour = 0
  let minute = 0
  let day = 0
  for (const p of clockFormat(timeZone).formatToParts(now)) {
    if (p.type === 'hour') hour = Number(p.value)
    else if (p.type === 'minute') minute = Number(p.value)
    else if (p.type === 'weekday') day = WEEKDAYS[p.value] ?? 0
  }
  return { minute: hour * 60 + minute, day }
}

/**
 * Whether the quiet hours cover `now` (same rules as the server): a window
 * that passes midnight belongs to the weekday it starts on.
 */
export function inQuietHours(q: QuietHours | null | undefined, now: number): boolean {
  if (!q?.enabled || q.start === q.end) return false
  const { minute, day } = zonedClock(now, q.timezone)
  const on = (d: number) => (q.days & (1 << d)) !== 0
  if (q.start < q.end) return minute >= q.start && minute < q.end && on(day)
  if (minute >= q.start) return on(day)
  if (minute < q.end) return on((day + 6) % 7)
  return false
}

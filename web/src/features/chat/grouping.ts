// Turns a message list into display rows: day dividers, an "new messages"
// divider and grouping of consecutive messages by the same author.

import { dayKey } from '../../lib/format'
import type { LocalMessage } from '../../stores/messages'

/** Consecutive messages within this gap are shown as one group. */
export const GROUP_GAP_MS = 7 * 60 * 1000

export type Row =
  | { type: 'day'; key: string; date: string }
  | { type: 'unread'; key: string }
  | { type: 'message'; key: string; message: LocalMessage; head: boolean }

/**
 * `lastReadId` is the last message the user had read when the conversation
 * was opened; the divider goes before the first newer message by someone else.
 */
export function buildRows(items: LocalMessage[], lastReadId: string | null, selfId: string | null): Row[] {
  const rows: Row[] = []
  let prev: LocalMessage | null = null
  let unreadPlaced = lastReadId === null
  for (const m of items) {
    const day = dayKey(m.created_at)
    const newDay = !prev || dayKey(prev.created_at) !== day
    if (newDay) rows.push({ type: 'day', key: `day:${day}`, date: m.created_at })
    let divider = false
    if (!unreadPlaced && lastReadId !== null && !m.sendState && m.id > lastReadId && m.author_id !== selfId) {
      rows.push({ type: 'unread', key: 'unread' })
      unreadPlaced = true
      divider = true
    }
    const head =
      newDay ||
      divider ||
      !prev ||
      prev.author_id !== m.author_id ||
      prev.kind !== 'default' ||
      m.kind !== 'default' ||
      m.reply_to_id !== null ||
      new Date(m.created_at).getTime() - new Date(prev.created_at).getTime() > GROUP_GAP_MS
    rows.push({ type: 'message', key: m.nonce ? `n:${m.nonce}` : m.id, message: m, head })
    prev = m
  }
  return rows
}

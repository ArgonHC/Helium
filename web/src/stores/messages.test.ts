import { describe, expect, it } from 'vitest'
import type { MessageView } from '../api/types'
import { compareMessages, mergePage, upsertMessage, type LocalMessage } from './messages'

function msg(id: string, created: string, over: Partial<LocalMessage> = {}): LocalMessage {
  return {
    id,
    channel_id: 'c1',
    author_id: 'u1',
    kind: 'default',
    content: id,
    reply_to_id: null,
    mentions_everyone: false,
    mention_roles: [],
    mentions: [],
    attachments: [],
    embeds: [],
    reactions: [],
    reply_count: 0,
    pinned_at: null,
    pinned_by: null,
    created_at: created,
    edited_at: null,
    ...over,
  }
}

describe('compareMessages', () => {
  it('orders by time, then id, with pending messages last', () => {
    const list = [
      msg('local:x', '2026-01-01T00:00:00Z', { sendState: 'sending' }),
      msg('b', '2026-01-01T00:00:02Z'),
      msg('a2', '2026-01-01T00:00:01Z'),
      msg('a1', '2026-01-01T00:00:01Z'),
    ]
    expect(list.sort(compareMessages).map((m) => m.id)).toEqual(['a1', 'a2', 'b', 'local:x'])
  })
})

describe('upsertMessage', () => {
  it('replaces the optimistic copy by nonce', () => {
    const pending = msg('local:n1', '2026-01-01T00:00:05Z', { nonce: 'n1', sendState: 'sending' })
    const items = [msg('a', '2026-01-01T00:00:00Z'), pending]
    const confirmed: MessageView = msg('m1', '2026-01-01T00:00:03Z', { nonce: 'n1' })
    const next = upsertMessage(items, confirmed)
    expect(next.map((m) => m.id)).toEqual(['a', 'm1'])
    expect(next[1].sendState).toBeUndefined()
  })

  it('does not merge confirmed messages that share a nonce', () => {
    const items = [msg('m1', '2026-01-01T00:00:00Z', { nonce: 'n' })]
    const next = upsertMessage(items, msg('m2', '2026-01-01T00:00:01Z', { nonce: 'n' }))
    expect(next.map((m) => m.id)).toEqual(['m1', 'm2'])
  })

  it('updates an existing message in place', () => {
    const items = [msg('m1', '2026-01-01T00:00:00Z')]
    const next = upsertMessage(items, msg('m1', '2026-01-01T00:00:00Z', { content: 'edited', edited_at: '2026-01-01T00:01:00Z' }))
    expect(next).toHaveLength(1)
    expect(next[0].content).toBe('edited')
    expect(items[0].content).toBe('m1')
  })
})

describe('mergePage', () => {
  it('deduplicates and sorts a page in any order', () => {
    const items = [msg('m3', '2026-01-01T00:00:03Z'), msg('m4', '2026-01-01T00:00:04Z')]
    const page = [msg('m3', '2026-01-01T00:00:03Z', { content: 'fresh' }), msg('m1', '2026-01-01T00:00:01Z'), msg('m2', '2026-01-01T00:00:02Z')]
    const next = mergePage(items, page)
    expect(next.map((m) => m.id)).toEqual(['m1', 'm2', 'm3', 'm4'])
    expect(next[2].content).toBe('fresh')
  })
})

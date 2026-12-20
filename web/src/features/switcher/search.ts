// Entries and ranking of the quick switcher (Ctrl+K). A leading "#" limits
// the search to channels, a leading "@" to people and direct messages.

import type { ChannelKind } from '../../api/types'
import { channelTree, displayName, type ChannelNode, type RealtimeData } from '../../stores/realtime'
import { topRole } from '../users/members'

export interface SwitcherItem {
  key: string
  kind: 'channel' | 'dm' | 'user'
  /** Channel, direct message or user id. */
  id: string
  /** For direct messages and users. */
  userId?: string
  channelKind?: ChannelKind
  label: string
  /** Category of a channel, rank of a user. */
  detail: string | null
  /** Lower-case texts the query is matched against. */
  terms: string[]
  unread: boolean
  mentions: number
}

type Source = Pick<RealtimeData, 'channels' | 'dms' | 'users' | 'roles' | 'readStates' | 'selfId'>

/** All destinations: channels in sidebar order, direct messages (most recent first), then other people. */
export function switcherItems(s: Source): SwitcherItem[] {
  const items: SwitcherItem[] = []
  const walk = (nodes: ChannelNode[], category: string | null) => {
    for (const n of nodes) {
      const c = n.channel
      if (c.kind === 'category') {
        walk(n.children, c.name)
        continue
      }
      const rs = s.readStates[`c:${c.id}`]
      items.push({
        key: `c:${c.id}`,
        kind: 'channel',
        id: c.id,
        channelKind: c.kind,
        label: c.name,
        detail: category,
        terms: [c.name.toLowerCase()],
        unread: !!rs && rs.unread_count > 0,
        mentions: rs?.mention_count ?? 0,
      })
      walk(n.children, category)
    }
  }
  walk(channelTree(s.channels), null)

  const withDm = new Set<string>()
  const dms = Object.values(s.dms).sort((a, b) => (b.last_message_at ?? '').localeCompare(a.last_message_at ?? ''))
  for (const dm of dms) {
    const user = s.users[dm.user_id]
    if (!user) continue
    withDm.add(user.id)
    const rs = s.readStates[`d:${dm.id}`]
    items.push({
      key: `d:${dm.id}`,
      kind: 'dm',
      id: dm.id,
      userId: user.id,
      label: displayName(user),
      detail: null,
      terms: [displayName(user).toLowerCase(), user.username.toLowerCase()],
      unread: !!rs && rs.unread_count > 0,
      mentions: rs?.mention_count ?? 0,
    })
  }

  const people = Object.values(s.users)
    .filter((u) => u.id !== s.selfId && !u.is_remote && !withDm.has(u.id))
    .sort((a, b) => displayName(a).localeCompare(displayName(b)))
  for (const u of people) {
    items.push({
      key: `u:${u.id}`,
      kind: 'user',
      id: u.id,
      userId: u.id,
      label: displayName(u),
      detail: topRole(u, s.roles)?.name ?? null,
      terms: [displayName(u).toLowerCase(), u.username.toLowerCase()],
      unread: false,
      mentions: 0,
    })
  }
  return items
}

/** 0 exact, 1 prefix, 2 word prefix, 3 substring, null no match. */
function score(term: string, q: string): number | null {
  if (term === q) return 0
  if (term.startsWith(q)) return 1
  const idx = term.indexOf(q)
  if (idx < 0) return null
  return /[\s\-_.]/.test(term[idx - 1]) ? 2 : 3
}

const KIND_ORDER = { channel: 0, dm: 1, user: 2 }

/** Matches and orders the items for a query; an empty query lists unread conversations first. */
export function rankItems(items: SwitcherItem[], query: string, limit = 50): SwitcherItem[] {
  let q = query.trim().toLowerCase()
  let pool = items
  if (q.startsWith('#')) {
    pool = items.filter((i) => i.kind === 'channel')
    q = q.slice(1).trim()
  } else if (q.startsWith('@')) {
    pool = items.filter((i) => i.kind !== 'channel')
    q = q.slice(1).trim()
  }
  if (!q) {
    const conversations = pool.filter((i) => i.kind !== 'user' || query.trim().startsWith('@'))
    return [...conversations.filter((i) => i.unread || i.mentions > 0), ...conversations.filter((i) => !i.unread && i.mentions === 0)].slice(0, limit)
  }
  const scored: { item: SwitcherItem; score: number }[] = []
  for (const item of pool) {
    let best: number | null = null
    for (const term of item.terms) {
      const s = score(term, q)
      if (s !== null && (best === null || s < best)) best = s
    }
    if (best !== null) scored.push({ item, score: best })
  }
  scored.sort(
    (a, b) =>
      a.score - b.score ||
      Number(b.item.mentions > 0 || b.item.unread) - Number(a.item.mentions > 0 || a.item.unread) ||
      KIND_ORDER[a.item.kind] - KIND_ORDER[b.item.kind] ||
      a.item.label.localeCompare(b.item.label),
  )
  return scored.slice(0, limit).map((s) => s.item)
}

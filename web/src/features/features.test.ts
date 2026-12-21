import { describe, expect, it } from 'vitest'
import type { ChannelView, MessageView, RoleView, UserView } from '../api/types'
import { decideNotification, inQuietHours, isMuted, zonedClock, type NotifyContext } from '../app/notifyRules'
import { fromDateTimeLocal, parseColor, roleColor, toDateTimeLocal } from '../lib/format'
import { parseList, SETTING_GROUPS, settingId, settingsDiff } from './admin/serverSettings'
import { computeMove, computeStep, dropParent } from './channels/tree'
import { bannerTarget, validBannerLink, wrapIndex } from './home/banners'
import { buildRows, GROUP_GAP_MS, seenMessageId } from './chat/grouping'
import { applyPinUpdate, applyThreadEvent, mediaPageMessages, type ThreadData } from './chat/panels'
import { rankItems, switcherItems } from './switcher/search'
import { colorRole, filterMembers, groupMembers, topRole } from './users/members'
import { profileLinks } from './users/social'

function channel(id: string, kind: ChannelView['kind'], parent: string | null, position: number): ChannelView {
  return {
    id,
    parent_id: parent,
    kind,
    name: id,
    topic: null,
    position,
    is_temporary: false,
    owner_id: null,
    is_afk: false,
    max_participants: null,
    has_password: false,
    audio_bitrate: 64000,
    audio_stereo: false,
    audio_music_mode: false,
    video_enabled: true,
    e2ee_enabled: false,
    force_push_to_talk: false,
    slowmode_seconds: 0,
    retention_days: null,
    permissions: 0,
  }
}

const tree: Record<string, ChannelView> = {
  catA: channel('catA', 'category', null, 0),
  catB: channel('catB', 'category', null, 1),
  general: channel('general', 'text', 'catA', 0),
  random: channel('random', 'text', 'catA', 1),
  lounge: channel('lounge', 'voice', 'catB', 0),
  sub: channel('sub', 'voice', 'lounge', 0),
}

describe('channel tree moves', () => {
  it('reorders siblings', () => {
    expect(computeMove(tree, 'random', 'general', 'before')).toEqual([
      { id: 'random', parent_id: 'catA', position: 0 },
      { id: 'general', parent_id: 'catA', position: 1 },
    ])
    expect(computeStep(tree, 'general', 1)).toEqual([
      { id: 'random', parent_id: 'catA', position: 0 },
      { id: 'general', parent_id: 'catA', position: 1 },
    ])
    expect(computeStep(tree, 'general', -1)).toBeNull()
  })

  it('moves channels into other categories', () => {
    expect(computeMove(tree, 'general', 'catB', 'inside')).toEqual([{ id: 'general', parent_id: 'catB', position: 1 }])
  })

  it('rejects invalid drops', () => {
    expect(dropParent(tree, 'catA', 'catB', 'inside')).toBeUndefined()
    expect(dropParent(tree, 'lounge', 'sub', 'inside')).toBeUndefined()
    expect(dropParent(tree, 'random', 'general', 'inside')).toBeUndefined()
    expect(dropParent(tree, 'general', 'general', 'before')).toBeUndefined()
    expect(computeMove(tree, 'general', 'random', 'before')).toBeNull()
  })
})

function message(id: string, author: string | null, at: string, extra: Partial<MessageView> = {}): MessageView {
  return {
    id,
    channel_id: 'c1',
    author_id: author,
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
    created_at: at,
    edited_at: null,
    ...extra,
  }
}

describe('buildRows', () => {
  it('groups consecutive messages and inserts day and unread dividers', () => {
    const t0 = Date.parse('2026-12-15T10:00:00Z')
    const iso = (ms: number) => new Date(ms).toISOString()
    const items = [
      message('01', 'alice', iso(t0)),
      message('02', 'alice', iso(t0 + 60_000)),
      message('03', 'alice', iso(t0 + 60_000 + GROUP_GAP_MS + 1)),
      message('04', 'bob', iso(t0 + 86_400_000)),
      message('05', 'bob', iso(t0 + 86_400_000 + 1000)),
    ]
    const rows = buildRows(items, '03', 'alice')
    expect(rows.map((r) => (r.type === 'message' ? `${r.message.id}${r.head ? '*' : ''}` : r.type))).toEqual([
      'day',
      '01*',
      '02',
      '03*',
      'day',
      'unread',
      '04*',
      '05',
    ])
  })

  it('groups replies only inside a thread', () => {
    const items = [message('01', 'alice', '2026-12-15T10:00:00Z', { reply_to_id: 'r' }), message('02', 'alice', '2026-12-15T10:01:00Z', { reply_to_id: 'r' })]
    const heads = (rows: ReturnType<typeof buildRows>) => rows.filter((r) => r.type === 'message').map((r) => r.type === 'message' && r.head)
    expect(heads(buildRows(items, null, 'me'))).toEqual([true, true])
    expect(heads(buildRows(items, null, 'me', { thread: true }))).toEqual([true, false])
  })

  it('starts a new group for each webhook name', () => {
    const hook = (id: string, name: string) => message(id, 'x', '2026-12-15T10:00:00Z', { author_id: null, webhook_id: 'w1', author_name: name })
    const heads = buildRows([hook('01', 'CI'), hook('02', 'CI'), hook('03', 'Grafana')], null, 'me')
      .filter((r) => r.type === 'message')
      .map((r) => r.type === 'message' && r.head)
    expect(heads).toEqual([true, false, true])
  })

  it('places no unread divider before own messages', () => {
    const rows = buildRows([message('01', 'alice', '2026-12-15T10:00:00Z'), message('02', 'me', '2026-12-15T10:01:00Z')], '01', 'me')
    expect(rows.some((r) => r.type === 'unread')).toBe(false)
  })
})

describe('read receipts', () => {
  const items = [message('01', 'me', '2026-12-15T10:00:00Z'), message('02', 'me', '2026-12-15T10:01:00Z'), message('03', 'bob', '2026-12-15T10:02:00Z')]

  it('marks the newest own message once the partner has read it', () => {
    expect(seenMessageId(items, 'me', '03')).toBe('02')
    expect(seenMessageId(items, 'me', '02')).toBe('02')
    expect(seenMessageId(items, 'me', '01')).toBeNull()
    expect(seenMessageId(items, 'me', undefined)).toBeNull()
  })

  it('skips unsent messages', () => {
    const pending = [...items, { ...message('local:x', 'me', '2026-12-15T10:03:00Z'), sendState: 'sending' as const }]
    expect(seenMessageId(pending, 'me', '03')).toBe('02')
  })
})

describe('side panels', () => {
  const thread = (): ThreadData => ({
    message: message('01', 'alice', '2026-12-15T10:00:00Z', { reply_count: 1 }),
    replies: [message('02', 'bob', '2026-12-15T10:01:00Z', { reply_to_id: '01' })],
    hasMore: false,
    deleted: false,
  })

  it('applies live events to a thread', () => {
    let d = thread()
    d = applyThreadEvent(d, { type: 'created', message: message('03', 'me', '2026-12-15T10:02:00Z', { reply_to_id: '01' }) })
    expect(d.replies.map((r) => r.id)).toEqual(['02', '03'])
    const other = message('04', 'me', '2026-12-15T10:03:00Z', { reply_to_id: 'xx' })
    expect(applyThreadEvent(d, { type: 'created', message: other })).toBe(d)
    d = applyThreadEvent(d, { type: 'updated', message: message('01', 'alice', '2026-12-15T10:00:00Z', { reply_count: 2 }) })
    expect(d.message.reply_count).toBe(2)
    d = applyThreadEvent(d, { type: 'reaction', event: { message_id: '02', channel_id: 'c1', user_id: 'me', emoji: '👍' }, added: true })
    expect(d.replies[0].reactions).toEqual([{ emoji: '👍', user_ids: ['me'] }])
    d = applyThreadEvent(d, { type: 'deleted', id: '02' })
    expect(d.replies.map((r) => r.id)).toEqual(['03'])
    expect(applyThreadEvent(d, { type: 'deleted', id: '01' }).deleted).toBe(true)
  })

  it('does not append to a thread whose newest replies are not loaded', () => {
    const d = { ...thread(), hasMore: true }
    expect(applyThreadEvent(d, { type: 'created', message: message('09', 'me', '2026-12-15T10:09:00Z', { reply_to_id: '01' }) })).toBe(d)
  })

  it('keeps the pin list ordered by pin time', () => {
    const a = message('01', 'alice', '2026-12-15T10:00:00Z', { pinned_at: '2026-12-16T10:00:00Z' })
    const b = message('02', 'alice', '2026-12-15T10:01:00Z', { pinned_at: '2026-12-16T09:00:00Z' })
    let list = applyPinUpdate([], b)
    list = applyPinUpdate(list, a)
    expect(list.map((m) => m.id)).toEqual(['01', '02'])
    expect(applyPinUpdate(list, { ...a, pinned_at: null }).map((m) => m.id)).toEqual(['02'])
    const unrelated = message('03', 'alice', '2026-12-15T10:02:00Z')
    expect(applyPinUpdate(list, unrelated)).toBe(list)
  })

  it('counts media pages in messages', () => {
    expect(mediaPageMessages([{ message_id: 'a' }, { message_id: 'a' }, { message_id: 'b' }])).toBe(2)
  })
})

describe('groupMembers', () => {
  const roles: Record<string, RoleView> = {
    admin: { id: 'admin', name: 'Admins', color: null, position: 100, hoist: true, mentionable: false },
    mod: { id: 'mod', name: 'Mods', color: null, position: 50, hoist: true, mentionable: false },
    user: { id: 'user', name: 'Users', color: null, position: 1, hoist: false, mentionable: false },
  }
  const user = (id: string, roleIds: string[], presence: UserView['presence']): UserView => ({
    id,
    username: id,
    display_name: null,
    avatar_url: null,
    status_text: null,
    social_links: {},
    is_guest: false,
    is_bot: false,
    role_ids: roleIds,
    presence,
  })

  it('groups online users under their highest hoisted role', () => {
    const groups = groupMembers(
      [user('zoe', ['user'], 'online'), user('amy', ['mod', 'admin'], 'idle'), user('bob', ['mod'], 'dnd'), user('cat', ['admin'], 'offline')],
      roles,
      'Online',
      'Offline',
    )
    expect(groups.map((g) => [g.label, g.members.map((m) => m.id)])).toEqual([
      ['Admins', ['amy']],
      ['Mods', ['bob']],
      ['Online', ['zoe']],
      ['Offline', ['cat']],
    ])
  })

  it('orders members by rank, then by name', () => {
    const groups = groupMembers(
      [user('zed', ['user'], 'offline'), user('ann', ['user'], 'offline'), user('max', ['mod'], 'offline'), user('eve', [], 'offline')],
      roles,
      'Online',
      'Offline',
    )
    expect(groups.map((g) => [g.label, g.members.map((m) => m.id)])).toEqual([['Offline', ['max', 'ann', 'zed', 'eve']]])
  })

  it('finds the rank and the name color', () => {
    const colored = { ...roles, user: { ...roles.user, color: 0x3fbf7f } }
    const u = user('amy', ['user', 'mod'], 'online')
    expect(topRole(u, colored)?.id).toBe('mod')
    expect(colorRole(u, colored)?.id).toBe('user')
    expect(topRole(user('ghost', ['gone'], 'online'), colored)).toBeUndefined()
  })

  it('filters by name, rank and status message', () => {
    const list = [user('amy', ['admin'], 'online'), { ...user('bob', ['user'], 'offline'), display_name: 'Bobby Tables' }, { ...user('cat', ['user'], 'online'), status_text: 'Raid tonight' }]
    expect(filterMembers(list, roles, '').map((u) => u.id)).toEqual(['amy', 'bob', 'cat'])
    expect(filterMembers(list, roles, ' TABLES ').map((u) => u.id)).toEqual(['bob'])
    expect(filterMembers(list, roles, 'admins').map((u) => u.id)).toEqual(['amy'])
    expect(filterMembers(list, roles, 'raid').map((u) => u.id)).toEqual(['cat'])
  })
})

describe('quick switcher', () => {
  const channel = (id: string, name: string, kind: ChannelView['kind'], parent: string | null, position: number) =>
    ({ id, name, kind, parent_id: parent, position }) as ChannelView
  const person = (id: string, name: string): UserView => ({
    id,
    username: name,
    display_name: null,
    avatar_url: null,
    status_text: null,
    social_links: {},
    is_guest: false,
    is_bot: false,
    role_ids: [],
    presence: 'online',
  })
  const source = {
    channels: {
      cat: channel('cat', 'Gaming', 'category', null, 0),
      gen: channel('gen', 'general', 'text', null, 1),
      raid: channel('raid', 'raid-planning', 'text', 'cat', 0),
      voice: channel('voice', 'Raid Voice', 'voice', 'cat', 1),
    },
    dms: { d1: { id: 'd1', user_id: 'ray', last_message_at: '2026-12-17T10:00:00Z' } },
    users: { me: person('me', 'me'), ray: person('ray', 'ray'), rachel: person('rachel', 'rachel') },
    roles: {},
    readStates: {
      'c:voice': { channel_id: 'voice', last_read_message_id: null, last_message_id: '9', unread_count: 2, mention_count: 1 },
    },
    selfId: 'me',
  }
  const items = switcherItems(source)

  it('lists channels in sidebar order, direct messages and other people', () => {
    // The sidebar shows categories before channels without one.
    expect(items.map((i) => i.key)).toEqual(['c:raid', 'c:voice', 'c:gen', 'd:d1', 'u:rachel'])
    expect(items.find((i) => i.key === 'c:raid')?.detail).toBe('Gaming')
  })

  it('shows unread conversations first for an empty query', () => {
    expect(rankItems(items, '').map((i) => i.key)).toEqual(['c:voice', 'c:raid', 'c:gen', 'd:d1'])
  })

  it('ranks exact and prefix matches before word and substring matches', () => {
    // "general" only contains "ra", so it comes last.
    expect(rankItems(items, 'ra').map((i) => i.key)).toEqual(['c:voice', 'c:raid', 'd:d1', 'u:rachel', 'c:gen'])
    expect(rankItems(items, 'ray').map((i) => i.key)).toEqual(['d:d1'])
    expect(rankItems(items, 'voice').map((i) => i.key)).toEqual(['c:voice'])
    expect(rankItems(items, 'planning').map((i) => i.key)).toEqual(['c:raid'])
  })

  it('limits the search with # and @', () => {
    expect(rankItems(items, '#ra').map((i) => i.key)).toEqual(['c:voice', 'c:raid', 'c:gen'])
    expect(rankItems(items, '@ra').map((i) => i.key)).toEqual(['d:d1', 'u:rachel'])
    expect(rankItems(items, '@').map((i) => i.key)).toEqual(['d:d1', 'u:rachel'])
  })
})

describe('decideNotification', () => {
  const base: NotifyContext = { selfId: 'me', presence: 'online', focused: 'c:c1', attentive: true }
  const msg = (extra: Partial<MessageView>) => message('09', 'alice', '2026-12-15T10:00:00Z', extra)

  it('ignores own, system and visible messages', () => {
    expect(decideNotification(msg({ author_id: 'me' }), base)).toEqual({ sound: null, notify: false })
    expect(decideNotification(msg({ kind: 'system' }), base)).toEqual({ sound: null, notify: false })
    expect(decideNotification(msg({ mentions: ['me'] }), base)).toEqual({ sound: null, notify: false })
  })

  it('announces mentions and direct messages elsewhere', () => {
    expect(decideNotification(msg({ channel_id: 'c2', mentions: ['me'] }), base)).toEqual({ sound: 'mention', notify: false })
    expect(decideNotification(msg({ channel_id: undefined, dm_id: 'd1' }), { ...base, attentive: false })).toEqual({ sound: 'mention', notify: true })
    expect(decideNotification(msg({ channel_id: 'c2', mentions_everyone: true }), { ...base, attentive: false })).toEqual({ sound: 'mention', notify: true })
    const hook = msg({ author_id: null, webhook_id: 'w1', author_name: 'CI', channel_id: 'c2', mentions: ['me'] })
    expect(decideNotification(hook, { ...base, attentive: false })).toEqual({ sound: 'mention', notify: true })
  })

  it('treats mentions of the own roles like mentions', () => {
    const away = { ...base, attentive: false, roleIds: ['raiders'] }
    expect(decideNotification(msg({ channel_id: 'c2', mention_roles: ['raiders'] }), away)).toEqual({ sound: 'mention', notify: true })
    expect(decideNotification(msg({ channel_id: 'c2', mention_roles: ['raiders'] }), { ...away, level: 'mentions' })).toEqual({ sound: 'mention', notify: true })
    expect(decideNotification(msg({ channel_id: 'c2', mention_roles: ['officers'] }), away)).toEqual({ sound: null, notify: false })
    expect(decideNotification(msg({ channel_id: 'c2', mention_roles: ['raiders'] }), { ...away, roleIds: undefined })).toEqual({ sound: null, notify: false })
  })

  it('chimes for the open conversation in the background only', () => {
    expect(decideNotification(msg({}), { ...base, attentive: false })).toEqual({ sound: 'message', notify: false })
    expect(decideNotification(msg({ channel_id: 'c2' }), { ...base, attentive: false })).toEqual({ sound: null, notify: false })
  })

  it('stays silent in do not disturb', () => {
    expect(decideNotification(msg({ channel_id: undefined, dm_id: 'd1' }), { ...base, presence: 'dnd', attentive: false })).toEqual({ sound: null, notify: false })
  })

  it('follows the conversation level, mute and quiet hours', () => {
    const away = { ...base, attentive: false }
    const silent = { sound: null, notify: false }
    expect(decideNotification(msg({ channel_id: 'c2' }), { ...away, level: 'all' })).toEqual({ sound: 'message', notify: true })
    expect(decideNotification(msg({ channel_id: 'c2', mentions_everyone: true }), { ...away, level: 'mentions' })).toEqual(silent)
    expect(decideNotification(msg({ channel_id: 'c2', mentions: ['me'] }), { ...away, level: 'mentions' })).toEqual({ sound: 'mention', notify: true })
    expect(decideNotification(msg({ channel_id: 'c2', mentions: ['me'] }), { ...away, level: 'none' })).toEqual(silent)
    expect(decideNotification(msg({ channel_id: undefined, dm_id: 'd1' }), { ...away, muted: true })).toEqual(silent)
    expect(decideNotification(msg({ channel_id: undefined, dm_id: 'd1' }), { ...away, quiet: true })).toEqual(silent)
  })
})

describe('notification settings', () => {
  it('ends timed mutes', () => {
    const now = Date.parse('2026-12-16T12:00:00Z')
    expect(isMuted(null, now)).toBe(false)
    expect(isMuted({ muted: true, muted_until: null }, now)).toBe(true)
    expect(isMuted({ muted: true, muted_until: '2026-12-16T13:00:00Z' }, now)).toBe(true)
    expect(isMuted({ muted: true, muted_until: '2026-12-16T11:00:00Z' }, now)).toBe(false)
  })

  it('reads the clock in the quiet hours time zone', () => {
    // 2026-12-16 is a Wednesday; Berlin is UTC+1 in winter.
    expect(zonedClock(Date.parse('2026-12-16T23:30:00Z'), 'Europe/Berlin')).toEqual({ minute: 30, day: 3 })
    expect(zonedClock(Date.parse('2026-12-16T23:30:00Z'), 'Not/AZone')).toEqual({ minute: 23 * 60 + 30, day: 2 })
  })

  it('applies overnight windows to the day they start on', () => {
    const q = { enabled: true, start: 22 * 60, end: 7 * 60, days: 0b0011111, timezone: 'Europe/Berlin' } // Monday to Friday
    const at = (iso: string) => inQuietHours(q, Date.parse(iso))
    expect(at('2026-12-16T22:30:00Z')).toBe(true) // Wednesday 23:30
    expect(at('2026-12-17T05:00:00Z')).toBe(true) // Thursday 06:00, from Wednesday
    expect(at('2026-12-17T06:00:00Z')).toBe(false) // Thursday 07:00
    expect(at('2026-12-19T22:00:00Z')).toBe(false) // Saturday 23:00
    expect(at('2026-12-19T02:00:00Z')).toBe(true) // Saturday 03:00, from Friday
    expect(at('2026-12-21T02:00:00Z')).toBe(false) // Monday 03:00, from Sunday
    expect(inQuietHours({ ...q, enabled: false }, Date.parse('2026-12-16T22:30:00Z'))).toBe(false)
  })
})

describe('server settings form', () => {
  it('sends only changed keys', () => {
    const saved = { 'server.name': 'Helium', 'uploads.blocked_mime_types': ['a/b'], 'voice.afk_channel_id': null }
    expect(settingsDiff(saved, { ...saved })).toEqual({})
    expect(settingsDiff(saved, { ...saved, 'server.name': 'Neon', 'uploads.blocked_mime_types': ['a/b'] })).toEqual({ 'server.name': 'Neon' })
    expect(settingsDiff(saved, { ...saved, 'voice.afk_channel_id': 'x' })).toEqual({ 'voice.afk_channel_id': 'x' })
  })

  it('parses MIME type lists', () => {
    expect(parseList(' Application/X-MSDownload \n\ntext/html, text/html ')).toEqual(['application/x-msdownload', 'text/html'])
  })

  it('has unique keys with translation ids', () => {
    const keys = SETTING_GROUPS.flatMap((g) => g.fields.map((f) => f.key))
    expect(new Set(keys).size).toBe(keys.length)
    expect(settingId('voice.afk_channel_id')).toBe('voice_afk_channel_id')
  })
})

describe('format helpers', () => {
  it('converts role colors', () => {
    expect(roleColor(0x5b8cff)).toBe('#5b8cff')
    expect(roleColor(0x0000ff)).toBe('#0000ff')
    expect(roleColor(null)).toBeNull()
    expect(parseColor('#5B8CFF')).toBe(0x5b8cff)
    expect(parseColor('red')).toBeNull()
  })

  it('round-trips datetime-local values', () => {
    const local = '2027-01-02T03:04'
    const iso = fromDateTimeLocal(local)
    expect(iso).not.toBeNull()
    expect(toDateTimeLocal(iso)).toBe(local)
    expect(fromDateTimeLocal('')).toBeNull()
    expect(toDateTimeLocal(null)).toBe('')
  })
})

describe('social links', () => {
  it('orders known platforms and builds profile URLs', () => {
    const links = profileLinks({ youtube: '@Helium', steam: '76561197960287930', battlenet: 'Name#1234', myspace: 'tom', twitch: '' })
    expect(links.map((l) => l.platform.key)).toEqual(['battlenet', 'steam', 'youtube'])
    expect(links[0].url).toBeNull()
    expect(links[1].url).toBe('https://steamcommunity.com/profiles/76561197960287930')
    expect(links[2].url).toBe('https://www.youtube.com/@Helium')
    expect(profileLinks({ steam: 'gaben' })[0].url).toBe('https://steamcommunity.com/id/gaben')
  })
})

describe('dashboard banners', () => {
  it('tells internal paths from external links', () => {
    expect(bannerTarget('/events')).toEqual({ internal: true, to: '/events' })
    expect(bannerTarget(' https://example.com/news ')).toEqual({ internal: false, href: 'https://example.com/news' })
    expect(bannerTarget('//evil.example')).toBeNull()
    expect(bannerTarget('javascript:alert(1)')).toBeNull()
    expect(bannerTarget('')).toBeNull()
    expect(bannerTarget(null)).toBeNull()
  })

  it('accepts the links the server accepts', () => {
    for (const ok of ['', '/events', '/channels/abc?message=1', 'https://example.com', 'http://example.com/a?b=c#d']) expect(validBannerLink(ok)).toBe(true)
    for (const bad of ['events', '//evil.example', 'javascript:alert(1)', 'ftp://example.com', 'http:example.com', 'https://u:p@example.com', '/a b', '/a\\b'])
      expect(validBannerLink(bad)).toBe(false)
  })

  it('wraps the slide index', () => {
    expect(wrapIndex(3, 3)).toBe(0)
    expect(wrapIndex(-1, 3)).toBe(2)
    expect(wrapIndex(7, 3)).toBe(1)
    expect(wrapIndex(5, 0)).toBe(0)
  })
})

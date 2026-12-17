import { describe, expect, it } from 'vitest'
import type { ChannelView, MessageView, RoleView, UserView } from '../api/types'
import { decideNotification, type NotifyContext } from '../app/notifyRules'
import { fromDateTimeLocal, parseColor, roleColor, toDateTimeLocal } from '../lib/format'
import { parseMimeList, SETTING_GROUPS, settingId, settingsDiff } from './admin/serverSettings'
import { computeMove, computeStep, dropParent } from './channels/tree'
import { buildRows, GROUP_GAP_MS } from './chat/grouping'
import { colorRole, groupMembers, topRole } from './users/members'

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
    mentions: [],
    attachments: [],
    embeds: [],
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

  it('places no unread divider before own messages', () => {
    const rows = buildRows([message('01', 'alice', '2026-12-15T10:00:00Z'), message('02', 'me', '2026-12-15T10:01:00Z')], '01', 'me')
    expect(rows.some((r) => r.type === 'unread')).toBe(false)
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
    is_guest: false,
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
  })

  it('chimes for the open conversation in the background only', () => {
    expect(decideNotification(msg({}), { ...base, attentive: false })).toEqual({ sound: 'message', notify: false })
    expect(decideNotification(msg({ channel_id: 'c2' }), { ...base, attentive: false })).toEqual({ sound: null, notify: false })
  })

  it('stays silent in do not disturb', () => {
    expect(decideNotification(msg({ channel_id: undefined, dm_id: 'd1' }), { ...base, presence: 'dnd', attentive: false })).toEqual({ sound: null, notify: false })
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
    expect(parseMimeList(' Application/X-MSDownload \n\ntext/html, text/html ')).toEqual(['application/x-msdownload', 'text/html'])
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

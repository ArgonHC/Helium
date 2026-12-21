import { describe, expect, it } from 'vitest'
import type { ChannelView, MessageView, ReadyPayload, UserView, VoiceState } from '../api/types'
import {
  TYPING_TTL_MS,
  applyReady,
  channelTree,
  channelVoiceStates,
  displayName,
  initialRealtime,
  pruneMutes,
  pruneTyping,
  readStateForMessage,
  reduceEvent,
  timeoutEnd,
  type RealtimeData,
} from './realtime'

function channel(id: string, over: Partial<ChannelView> = {}): ChannelView {
  return {
    id,
    parent_id: null,
    kind: 'text',
    name: id,
    topic: null,
    position: 0,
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
    ...over,
  }
}

function user(id: string, over: Partial<UserView> = {}): UserView {
  return { id, username: id, display_name: null, avatar_url: null, status_text: null, social_links: {}, is_guest: false, is_bot: false, role_ids: [], presence: 'online', ...over }
}

function voice(userId: string, channelId: string, joinedAt = '2026-01-01T00:00:00Z'): VoiceState {
  return {
    user_id: userId,
    channel_id: channelId,
    self_mute: false,
    self_deaf: false,
    server_mute: false,
    server_deaf: false,
    suppressed: false,
    video: false,
    screen: false,
    priority_speaker: false,
    joined_at: joinedAt,
  }
}

function message(id: string, over: Partial<MessageView> = {}): MessageView {
  return {
    id,
    channel_id: 'c1',
    author_id: 'u2',
    kind: 'default',
    content: 'hi',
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
    created_at: '2026-01-01T00:00:00Z',
    edited_at: null,
    ...over,
  }
}

function readyState(): RealtimeData {
  const ready: ReadyPayload = {
    user_id: 'u1',
    session_id: 's1',
    heartbeat_interval_ms: 25000,
    permissions: 7,
    server: { name: 'Helium', description: '', default_locale: 'en', version: '1.0.0', icon_url: null },
    limits: {
      max_message_length: 4000,
      max_attachments: 10,
      uploads_enabled: true,
      max_upload_bytes: 1 << 20,
      link_previews: false,
      temp_channels: true,
    },
    channels: [channel('c1'), channel('v1', { kind: 'voice' })],
    roles: [],
    users: [user('u1'), user('u2')],
    voice_states: [voice('u2', 'v1')],
    read_states: [{ channel_id: 'c1', last_read_message_id: 'm0', last_message_id: 'm0', unread_count: 0, mention_count: 0 }],
    dms: [{ id: 'd1', user_id: 'u2', last_message_at: null }],
    emojis: [{ id: 'e1', name: 'party', url: '/api/files/f1' }],
    notifications: {
      overrides: [{ channel_id: 'c1', level: 'all', muted: false, muted_until: null }],
      quiet_hours: { enabled: false, start: 1320, end: 420, days: 127, timezone: 'UTC' },
    },
  }
  return { ...initialRealtime, ...applyReady(ready) }
}

describe('applyReady', () => {
  it('indexes the snapshot', () => {
    const s = readyState()
    expect(s.ready).toBe(true)
    expect(s.selfId).toBe('u1')
    expect(Object.keys(s.channels)).toEqual(['c1', 'v1'])
    expect(s.voice.u2.channel_id).toBe('v1')
    expect(s.readStates['c:c1'].last_read_message_id).toBe('m0')
    expect(s.dms.d1.user_id).toBe('u2')
    expect(s.emojis.e1.name).toBe('party')
    expect(s.notifications['c:c1'].level).toBe('all')
    expect(s.quietHours?.start).toBe(1320)
  })
})

describe('reduceEvent', () => {
  it('updates presence and ignores unknown users', () => {
    const s = readyState()
    expect(reduceEvent(s, 'presence.update', { user_id: 'u2', presence: 'idle' })?.users?.u2.presence).toBe('idle')
    expect(reduceEvent(s, 'presence.update', { user_id: 'zz', presence: 'idle' })).toBeNull()
    expect(reduceEvent(s, 'presence.update', { user_id: 'u2', presence: 'online' })).toBeNull()
  })

  it('tracks voice joins and leaves', () => {
    let s = readyState()
    s = { ...s, ...reduceEvent(s, 'voice.state', voice('u1', 'v1')) }
    expect(channelVoiceStates(s.voice, 'v1').map((v) => v.user_id)).toEqual(['u1', 'u2'])
    // A stale leave for another channel is ignored.
    expect(reduceEvent(s, 'voice.left', { user_id: 'u1', channel_id: 'other', reason: 'left' })).toBeNull()
    s = { ...s, ...reduceEvent(s, 'voice.left', { user_id: 'u1', channel_id: 'v1', reason: 'left' }) }
    expect(s.voice.u1).toBeUndefined()
  })

  it('drops voice states of channels that disappear', () => {
    const s = readyState()
    const next = reduceEvent(s, 'channels.update', { channels: [channel('c1')], permissions: 3 })
    expect(next?.voice).toEqual({})
    expect(next?.permissions).toBe(3)
  })

  it('removes deleted users from voice', () => {
    const s = readyState()
    const next = reduceEvent(s, 'user.deleted', { id: 'u2' })
    expect(next?.users?.u2).toBeUndefined()
    expect(next?.voice?.u2).toBeUndefined()
  })

  it('records typing of others only and clears it on a message', () => {
    let s = readyState()
    expect(reduceEvent(s, 'typing.start', { user_id: 'u1', channel_id: 'c1' })).toBeNull()
    s = { ...s, ...reduceEvent(s, 'typing.start', { user_id: 'u2', channel_id: 'c1' }) }
    expect(s.typing['c:c1'].u2).toBeGreaterThan(Date.now())
    s = { ...s, ...reduceEvent(s, 'message.created', message('m1')) }
    expect(s.typing['c:c1'].u2).toBeUndefined()
  })

  it('updates DM activity on new messages', () => {
    const s = readyState()
    const next = reduceEvent(s, 'message.created', message('m1', { channel_id: undefined, dm_id: 'd1', created_at: '2026-02-02T00:00:00Z' }))
    expect(next?.dms?.d1.last_message_at).toBe('2026-02-02T00:00:00Z')
    expect(next?.readStates?.['d:d1'].mention_count).toBe(1)
  })

  it('applies read state updates', () => {
    let s = readyState()
    s = { ...s, ...reduceEvent(s, 'message.created', message('m5')) }
    expect(s.readStates['c:c1'].unread_count).toBe(1)
    s = { ...s, ...reduceEvent(s, 'read_state.updated', { channel_id: 'c1', last_read_message_id: 'm5', mention_count: 0 }) }
    expect(s.readStates['c:c1']).toMatchObject({ last_read_message_id: 'm5', last_message_id: 'm5', unread_count: 0 })
  })

  it('keeps the furthest read receipt of the DM partner', () => {
    let s = readyState()
    const peer = s.dms.d1.user_id
    s = { ...s, ...reduceEvent(s, 'dm.read', { dm_id: 'd1', user_id: peer, last_read_message_id: 'm7' }) }
    expect(s.dms.d1.peer_last_read_message_id).toBe('m7')
    // Older acks and own reads (other tabs) are ignored.
    expect(reduceEvent(s, 'dm.read', { dm_id: 'd1', user_id: peer, last_read_message_id: 'm3' })).toBeNull()
    expect(reduceEvent(s, 'dm.read', { dm_id: 'd1', user_id: 'u1', last_read_message_id: 'm9' })).toBeNull()
    expect(reduceEvent(s, 'dm.read', { dm_id: 'zz', user_id: peer, last_read_message_id: 'm9' })).toBeNull()
  })

  it('replaces the custom emojis', () => {
    const next = reduceEvent(readyState(), 'emojis.update', { emojis: [{ id: 'e2', name: 'wave', url: '/x' }] })
    expect(Object.keys(next?.emojis ?? {})).toEqual(['e2'])
  })

  it('replaces the server description (name, icon)', () => {
    const server = { name: 'Gilde', description: 'Hi', default_locale: 'de' as const, version: '1.0.0', icon_url: '/api/branding/icon/f1' }
    expect(reduceEvent(readyState(), 'server.update', server)?.server).toEqual(server)
  })

  it('ignores unknown events', () => {
    expect(reduceEvent(readyState(), 'something.else', {})).toBeNull()
  })
})

describe('timeoutEnd', () => {
  it('reports only timeouts that have not ended', () => {
    const now = Date.parse('2026-12-17T12:00:00Z')
    expect(timeoutEnd({ timeout_until: '2026-12-17T12:10:00Z' }, now)?.toISOString()).toBe('2026-12-17T12:10:00.000Z')
    expect(timeoutEnd({ timeout_until: '2026-12-17T11:59:00Z' }, now)).toBeNull()
    expect(timeoutEnd({ timeout_until: null }, now)).toBeNull()
    expect(timeoutEnd(undefined, now)).toBeNull()
  })
})

describe('readStateForMessage', () => {
  it('counts unread messages and mentions from others', () => {
    let s = readyState()
    s = { ...s, readStates: readStateForMessage(s, message('m1', { mentions: ['u1'] }))! }
    s = { ...s, readStates: readStateForMessage(s, message('m2', { mentions_everyone: true }))! }
    s = { ...s, readStates: readStateForMessage(s, message('m3'))! }
    expect(s.readStates['c:c1']).toMatchObject({ unread_count: 3, mention_count: 2, last_message_id: 'm3', last_read_message_id: 'm0' })
  })

  it('counts mentions of the own roles', () => {
    let s = readyState()
    s = { ...s, users: { ...s.users, u1: { ...s.users.u1, role_ids: ['r1'] } } }
    s = { ...s, readStates: readStateForMessage(s, message('m1', { mention_roles: ['r1'] }))! }
    s = { ...s, readStates: readStateForMessage(s, message('m2', { mention_roles: ['r2'] }))! }
    expect(s.readStates['c:c1']).toMatchObject({ unread_count: 2, mention_count: 1 })
  })

  it('treats own messages as read', () => {
    let s = readyState()
    s = { ...s, readStates: readStateForMessage(s, message('m1'))! }
    s = { ...s, readStates: readStateForMessage(s, message('m2', { author_id: 'u1' }))! }
    expect(s.readStates['c:c1']).toMatchObject({ unread_count: 0, mention_count: 0, last_read_message_id: 'm2' })
  })

  it('caps the unread counter', () => {
    let s = readyState()
    for (let i = 0; i < 150; i++) s = { ...s, readStates: readStateForMessage(s, message(`m${i}`))! }
    expect(s.readStates['c:c1'].unread_count).toBe(100)
  })
})

describe('notification settings', () => {
  it('applies updates and drops default settings', () => {
    const s = readyState()
    const muted = reduceEvent(s, 'notifications.updated', { override: { dm_id: 'd1', level: 'default', muted: true, muted_until: null } })
    expect(muted?.notifications?.['d:d1'].muted).toBe(true)
    const reset = reduceEvent(s, 'notifications.updated', { override: { channel_id: 'c1', level: 'default', muted: false, muted_until: null } })
    expect(reset?.notifications).toEqual({})
    const quiet = reduceEvent(s, 'notifications.updated', { quiet_hours: { enabled: true, start: 0, end: 60, days: 1, timezone: 'UTC' } })
    expect(quiet?.quietHours?.enabled).toBe(true)
  })

  it('ends timed mutes that ran out', () => {
    const now = Date.parse('2026-12-16T12:00:00Z')
    const past = '2026-12-16T11:00:00Z'
    const notifications = {
      'c:a': { channel_id: 'a', level: 'all' as const, muted: true, muted_until: past },
      'd:b': { dm_id: 'b', level: 'default' as const, muted: true, muted_until: past },
      'd:c': { dm_id: 'c', level: 'default' as const, muted: true, muted_until: null },
    }
    expect(pruneMutes(notifications, now)).toEqual({ 'c:a': { channel_id: 'a', level: 'all', muted: false, muted_until: null }, 'd:c': notifications['d:c'] })
    expect(pruneMutes({ 'd:c': notifications['d:c'] }, now)).toBeNull()
  })
})

describe('pruneTyping', () => {
  it('removes expired entries and empty conversations', () => {
    const now = 1_000_000
    const typing = { 'c:a': { u1: now + TYPING_TTL_MS, u2: now - 1 }, 'c:b': { u3: now - 5 } }
    expect(pruneTyping(typing, now)).toEqual({ 'c:a': { u1: now + TYPING_TTL_MS } })
    expect(pruneTyping({ 'c:a': { u1: now + 1 } }, now)).toBeNull()
  })
})

describe('channelTree', () => {
  it('nests and sorts channels', () => {
    const tree = channelTree({
      b: channel('b', { kind: 'category', position: 1, name: 'B' }),
      a: channel('a', { kind: 'category', position: 0, name: 'A' }),
      x: channel('x', { parent_id: 'b', position: 2, name: 'x' }),
      y: channel('y', { parent_id: 'b', position: 1, name: 'y' }),
      z: channel('z', { parent_id: 'missing', position: 5, name: 'z' }),
    })
    expect(tree.map((n) => n.channel.id)).toEqual(['a', 'b', 'z'])
    expect(tree[1].children.map((n) => n.channel.id)).toEqual(['y', 'x'])
  })
})

describe('displayName', () => {
  it('prefers a non-empty display name', () => {
    expect(displayName(user('u', { display_name: '  ' }))).toBe('u')
    expect(displayName(user('u', { display_name: 'Ulla' }))).toBe('Ulla')
    expect(displayName(null)).toBe('?')
  })
})

import type { TFunction } from 'i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { UserView } from '../../api/types'
import { sessionMethodKey } from '../../lib/format'
import { memberList } from '../../stores/realtime'
import { clearFederationResume, pendingFederationResume, rememberFederationResume } from './resume'
import { hostOf, serverById } from './servers'
import { sharedLabel, sharedWritable } from './shared'

class MemoryStorage {
  private items = new Map<string, string>()
  getItem(key: string) {
    return this.items.get(key) ?? null
  }
  setItem(key: string, value: string) {
    this.items.set(key, value)
  }
  removeItem(key: string) {
    this.items.delete(key)
  }
}

describe('federation resume', () => {
  const path = '/federation/authorize?server=0193f0f1-2b3c-7d4e-8f90-a1b2c3d4e5f6&state=abcdefghijklmnopqrstuvwxyz012345&nonce=abcdefghijklmnopqrstuvwxyz012345'

  beforeEach(() => {
    vi.stubGlobal('sessionStorage', new MemoryStorage())
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('remembers the consent page until it is cleared', () => {
    rememberFederationResume(path)
    expect(pendingFederationResume()).toBe(path)
    expect(pendingFederationResume()).toBe(path)
    clearFederationResume()
    expect(pendingFederationResume()).toBeNull()
  })

  it('ignores other pages', () => {
    rememberFederationResume('/admin/users')
    rememberFederationResume('https://evil.example/federation/authorize?x=1')
    expect(pendingFederationResume()).toBeNull()
  })

  it('drops entries older than ten minutes', () => {
    rememberFederationResume(path)
    vi.advanceTimersByTime(10 * 60 * 1000 + 1)
    expect(pendingFederationResume()).toBeNull()
    expect(sessionStorage.getItem('helium.federation.resume')).toBeNull()
  })

  it('drops unreadable entries', () => {
    sessionStorage.setItem('helium.federation.resume', '{not json')
    expect(pendingFederationResume()).toBeNull()
    sessionStorage.setItem('helium.federation.resume', JSON.stringify({ path: '//evil.example', at: Date.now() }))
    expect(pendingFederationResume()).toBeNull()
  })
})

describe('connected servers', () => {
  const servers = [
    {
      id: 'p1',
      server_id: 'S1',
      name: 'Raid',
      url: 'https://raid.example.com',
      trust: 'both' as const,
      reachable: true,
      online_users: 3,
      here_online: 1,
      last_seen_at: null,
    },
  ]

  it('finds a server by its server id', () => {
    expect(serverById(servers, 'S1')?.name).toBe('Raid')
    expect(serverById(servers, 'S2')).toBeUndefined()
    expect(serverById(servers, null)).toBeUndefined()
    expect(serverById(undefined, 'S1')).toBeUndefined()
  })

  it('shows the host of a server URL', () => {
    expect(hostOf('https://raid.example.com')).toBe('raid.example.com')
    expect(hostOf('https://chat.example.com:8443')).toBe('chat.example.com:8443')
    expect(hostOf('not a url')).toBe('not a url')
  })
})

describe('sessionMethodKey', () => {
  it('maps known sign-in methods and falls back to password', () => {
    expect(sessionMethodKey('federation')).toBe('settings.security.method.federation')
    expect(sessionMethodKey('oidc')).toBe('settings.security.method.oidc')
    expect(sessionMethodKey('passkey')).toBe('settings.security.method.passkey')
    expect(sessionMethodKey('password')).toBe('settings.security.method.password')
    expect(sessionMethodKey('something')).toBe('settings.security.method.password')
  })
})

describe('shared channels', () => {
  const t = ((key: string, opts?: Record<string, string>) => `${key}:${JSON.stringify(opts ?? {})}`) as unknown as TFunction
  const host = { server_id: '0193f0f1-2b3c-7d4e-8f90-a1b2c3d4e5f6', name: 'Nord' }

  it('describes copies and shared channels', () => {
    expect(sharedLabel(t, { host, available: true, servers: [] })).toBe('federation.shared.from:{"name":"Nord"}')
    expect(sharedLabel(t, { host, available: false, servers: [] })).toBe('federation.shared.withdrawn:{"name":"Nord"}')
    expect(sharedLabel(t, { host: null, available: true, servers: [host, { ...host, name: 'Süd' }] })).toBe('federation.shared.with:{"names":"Nord, Süd"}')
  })

  it('closes copies that are no longer shared', () => {
    expect(sharedWritable(undefined)).toBe(true)
    expect(sharedWritable({ federation: null })).toBe(true)
    expect(sharedWritable({ federation: { host: null, available: true, servers: [host] } })).toBe(true)
    expect(sharedWritable({ federation: { host, available: true, servers: [] } })).toBe(true)
    expect(sharedWritable({ federation: { host, available: false, servers: [] } })).toBe(false)
  })

  it('leaves users of other servers out of the member list', () => {
    const user = (id: string, isRemote?: boolean): UserView => ({
      id,
      username: id,
      display_name: null,
      avatar_url: null,
      status_text: null,
      social_links: {},
      is_guest: false,
      is_bot: false,
      role_ids: [],
      presence: 'offline',
      is_remote: isRemote,
    })
    const users = { a: user('a'), b: user('b', true), c: user('c', false) }
    expect(memberList(users).map((u) => u.id)).toEqual(['a', 'c'])
  })
})

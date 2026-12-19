import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { sessionMethodKey } from '../../lib/format'
import { clearFederationResume, pendingFederationResume, rememberFederationResume } from './resume'
import { hostOf, serverById } from './servers'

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

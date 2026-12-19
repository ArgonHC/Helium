import { describe, expect, it } from 'vitest'
import { Permission } from '../../api/permissions'
import type { AppView } from '../../api/types'
import { initialRealtime, reduceEvent } from '../../stores/realtime'
import { appAllowed } from './apps'
import { DEFAULT_RAID_SETTINGS, duckGain, parseRaidSettings, raidRoleName, roleKeyFromName, validateRaidSettings, type RaidSettings } from './raid/settings'

const raid: AppView = { id: 'raid-voices', version: '1.0.0', settings: DEFAULT_RAID_SETTINGS, grants: { assign: ['mods'] } }

describe('appAllowed', () => {
  it('grants app permissions through roles', () => {
    expect(appAllowed(raid, 'assign', ['users', 'mods'], 0)).toBe(true)
    expect(appAllowed(raid, 'assign', ['users'], 0)).toBe(false)
    expect(appAllowed(raid, 'other', ['mods'], 0)).toBe(false)
  })

  it('always allows administrators and never disabled apps or timed out members', () => {
    expect(appAllowed(raid, 'assign', [], Permission.Administrator)).toBe(true)
    expect(appAllowed(undefined, 'assign', ['mods'], Permission.Administrator)).toBe(false)
    expect(appAllowed(raid, 'assign', ['mods'], 0, true)).toBe(false)
  })
})

describe('apps in the realtime store', () => {
  it('replaces the enabled apps on apps.update', () => {
    const ready = reduceEvent(initialRealtime, 'apps.update', { apps: [raid] })
    expect(ready?.apps).toEqual({ 'raid-voices': raid })
    expect(reduceEvent({ ...initialRealtime, ...ready }, 'apps.update', { apps: [] })?.apps).toEqual({})
  })
})

describe('raid settings', () => {
  it('fall back to defaults for missing or broken values', () => {
    expect(parseRaidSettings(null)).toEqual(DEFAULT_RAID_SETTINGS)
    const parsed = parseRaidSettings({ roles: [{ key: 'x', icon: 'skull' }, 'junk'], ducking_db: 'loud' })
    expect(parsed.roles).toEqual([{ key: 'x', name: '', icon: 'star', color: '#888888', priority: false }])
    expect(parsed.ducking_db).toBe(DEFAULT_RAID_SETTINGS.ducking_db)
    expect(parsed.self_assign).toBe(true)
  })

  it('validate like the server', () => {
    const ok: RaidSettings = DEFAULT_RAID_SETTINGS
    expect(validateRaidSettings(ok)).toBeNull()
    expect(validateRaidSettings({ ...ok, roles: [] })).toBe('roles')
    expect(validateRaidSettings({ ...ok, roles: [...ok.roles, { key: 'caller', name: ' ', icon: 'flag', color: '#123456', priority: false }] })).toBe(
      'roleName',
    )
    expect(validateRaidSettings({ ...ok, roles: [...ok.roles, ok.roles[0]] })).toBe('roleKey')
    expect(validateRaidSettings({ ...ok, roles: [{ ...ok.roles[0], color: 'red' }] })).toBe('color')
    expect(validateRaidSettings({ ...ok, ducking_db: 41 })).toBe('ducking')
  })

  it('derive unique keys for new roles', () => {
    expect(roleKeyFromName('Off-Tank', [])).toBe('off-tank')
    expect(roleKeyFromName('Heiler (Gruppe 2)', [])).toBe('heiler-gruppe-2')
    expect(roleKeyFromName('Rufer', ['rufer', 'rufer-2'])).toBe('rufer-3')
    expect(roleKeyFromName('!!!', [])).toBe('role')
  })

  it('name built-in roles by translation unless renamed', () => {
    const t = ((key: string) => `t:${key}`) as never
    expect(raidRoleName({ key: 'tank', name: '' }, t)).toBe('t:apps.raid.roles.tank')
    expect(raidRoleName({ key: 'tank', name: 'Main tank ' }, t)).toBe('Main tank')
  })

  it('convert ducking to a gain within 6-40 dB', () => {
    expect(20 * Math.log10(duckGain(12))).toBeCloseTo(-12)
    expect(20 * Math.log10(duckGain(100))).toBeCloseTo(-40)
    expect(20 * Math.log10(duckGain(0))).toBeCloseTo(-6)
  })
})

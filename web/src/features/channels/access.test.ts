import { describe, expect, it } from 'vitest'
import type { Overwrite } from '../../api/chat'
import { Permission } from '../../api/permissions'
import type { ChannelView } from '../../api/types'
import {
  ALL_PERMISSIONS,
  allowsView,
  canView,
  channelPermissions,
  compact,
  inheritedChoice,
  isPrivateList,
  permissionGroups,
  setPrivate,
  setView,
  withOverwrite,
} from './access'
import { canApplyMove } from './tree'

const P = Permission
const USER = P.ViewChannel | P.Connect | P.Speak | P.SendMessages | P.AttachFiles
const MOD = USER | P.MoveMembers | P.ManageMessages | P.BanMembers
const roles: Record<string, number> = { user: USER, mod: MOD, raider: 0, lead: 0, admin: ALL_PERMISSIONS }

const privateLevel: Overwrite[] = [
  { everyone: true, allow: 0, deny: P.ViewChannel },
  { role_id: 'raider', allow: P.ViewChannel, deny: 0 },
]

describe('channelPermissions', () => {
  it('hides private channels from everyone without an allowing role', () => {
    expect(channelPermissions({ userId: 'u1', roleIds: ['user'] }, roles, [privateLevel])).toBe(0)
    expect(channelPermissions({ userId: 'u2', roleIds: ['mod'] }, roles, [privateLevel])).toBe(0)
    const raider = channelPermissions({ userId: 'u3', roleIds: ['user', 'raider'] }, roles, [privateLevel])
    expect(raider & P.SendMessages).toBeTruthy()
  })

  it('lets a member overwrite beat role and everyone rules', () => {
    const level = [...privateLevel, { user_id: 'u1', allow: P.ViewChannel, deny: 0 }]
    expect(channelPermissions({ userId: 'u1', roleIds: ['user'] }, roles, [level]) & P.ViewChannel).toBeTruthy()
  })

  it('applies role denies after the everyone allow', () => {
    const level: Overwrite[] = [
      { everyone: true, allow: P.SendMessages, deny: 0 },
      { role_id: 'user', allow: 0, deny: P.SendMessages },
    ]
    expect(channelPermissions({ userId: 'u1', roleIds: ['user'] }, roles, [level]) & P.SendMessages).toBe(0)
  })

  it('delegates MANAGE_CHANNELS per channel but never server permissions', () => {
    const level: Overwrite[] = [{ role_id: 'lead', allow: P.ManageChannels | P.ManageRoles, deny: 0 }]
    const p = channelPermissions({ userId: 'u1', roleIds: ['user', 'lead'] }, roles, [level])
    expect(p & P.ManageChannels).toBeTruthy()
    expect(p & P.ManageRoles).toBe(0)
    const denied = channelPermissions({ userId: 'u2', roleIds: ['mod'] }, roles, [[{ role_id: 'mod', allow: 0, deny: P.MoveMembers | P.BanMembers }]])
    expect(denied & P.MoveMembers).toBe(0)
    expect(denied & P.BanMembers).toBeTruthy()
  })

  it('gives administrators everything and strips guests and timeouts', () => {
    expect(channelPermissions({ userId: 'a', roleIds: ['admin'] }, roles, [privateLevel])).toBe(ALL_PERMISSIONS)
    const guest = channelPermissions({ userId: 'g', roleIds: ['user'], isGuest: true }, roles, [])
    expect(guest & P.AttachFiles).toBe(0)
    const timedOut = channelPermissions({ userId: 't', roleIds: ['user'], timedOut: true }, roles, [])
    expect(timedOut & P.SendMessages).toBe(0)
    expect(timedOut & P.ViewChannel).toBeTruthy()
  })

  it('needs every parent to be visible', () => {
    const openChild: Overwrite[] = [{ everyone: true, allow: P.ViewChannel, deny: 0 }]
    expect(canView({ userId: 'u1', roleIds: ['user'] }, roles, [privateLevel, openChild])).toBe(false)
    expect(canView({ userId: 'u1', roleIds: ['user', 'raider'] }, roles, [privateLevel, openChild])).toBe(true)
    expect(canView({ userId: 'u1', roleIds: ['user'] }, roles, [[], []])).toBe(true)
  })
})

describe('private channel helpers', () => {
  it('turns private on and off and manages who may see it', () => {
    let list: Overwrite[] = [{ role_id: 'user', allow: 0, deny: P.AttachFiles }]
    list = setPrivate(list, true)
    expect(isPrivateList(list)).toBe(true)
    list = setView(list, 'r:raider', true)
    expect(allowsView(list, 'r:raider')).toBe(true)
    list = setView(list, 'r:raider', false)
    expect(list.some((o) => o.role_id === 'raider')).toBe(false)
    list = setPrivate(list, false)
    expect(isPrivateList(list)).toBe(false)
    expect(list).toEqual([{ role_id: 'user', allow: 0, deny: P.AttachFiles }])
  })

  it('keeps empty overwrites while editing and drops them on save', () => {
    const list = withOverwrite([], { role_id: 'lead', allow: 0, deny: 0 })
    expect(list).toHaveLength(1)
    expect(compact(list)).toHaveLength(0)
  })

  it('reports what the nearest parent sets for a target', () => {
    const parents = [
      { name: 'Guild', overwrites: [{ role_id: 'raider', allow: P.Speak, deny: 0 }] },
      { name: 'Raid', overwrites: [{ role_id: 'raider', allow: 0, deny: P.Speak }] },
    ]
    expect(inheritedChoice(parents, 'r:raider', 19)).toEqual({ choice: 'deny', from: 'Raid' })
    expect(inheritedChoice(parents, 'r:user', 19)).toBeNull()
  })

  it('shows only the permissions that matter for a channel kind', () => {
    const ids = (k: 'text' | 'voice' | 'category') => permissionGroups(k).map((g) => g.id)
    expect(ids('text')).toEqual(['general', 'text'])
    expect(ids('voice')).toEqual(['general', 'voice', 'moderation'])
    expect(ids('category')).toEqual(['general', 'text', 'voice', 'moderation'])
  })
})

describe('canApplyMove', () => {
  const ch = (id: string, parent: string | null, perms: number): ChannelView =>
    ({ id, parent_id: parent, kind: parent ? 'text' : 'category', name: id, position: 0, permissions: perms }) as ChannelView
  const channels = {
    raid: ch('raid', null, P.ViewChannel | P.ManageChannels),
    loot: ch('loot', 'raid', P.ViewChannel | P.ManageChannels),
    other: ch('other', null, P.ViewChannel),
    general: ch('general', 'other', P.ViewChannel),
  }
  it('allows sorting inside a managed category only', () => {
    expect(canApplyMove(channels, [{ id: 'loot', parent_id: 'raid', position: 1 }], 0)).toBe(true)
    expect(canApplyMove(channels, [{ id: 'loot', parent_id: null, position: 1 }], 0)).toBe(false)
    expect(canApplyMove(channels, [{ id: 'loot', parent_id: 'other', position: 1 }], 0)).toBe(false)
    expect(canApplyMove(channels, [{ id: 'general', parent_id: 'raid', position: 1 }], 0)).toBe(false)
    expect(canApplyMove(channels, [{ id: 'loot', parent_id: null, position: 1 }], P.ManageChannels)).toBe(true)
    expect(canApplyMove(channels, null, P.Administrator)).toBe(false)
  })
})

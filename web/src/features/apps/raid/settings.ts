// Raid Voices settings: raid roles with icon, colour and priority, ducking
// strength and self assignment. Mirrors server/internal/apps/raidvoices.

import type { TFunction } from 'i18next'
import type { IconName } from '../../../components/icons'

export const RAID_APP = 'raid-voices'
export const RAID_ASSIGN = 'assign'

export const RAID_ICONS = ['crown', 'shield', 'cross', 'sword', 'star', 'flag', 'target', 'bolt'] as const satisfies readonly IconName[]
export type RaidIcon = (typeof RAID_ICONS)[number]

/** Roles whose name may stay empty (a translated name is shown). */
export const BUILTIN_RAID_ROLES = ['leader', 'tank', 'healer', 'damage', 'support'] as const

export const MAX_RAID_ROLES = 12
export const MAX_RAID_NAME = 24
export const MIN_DUCKING_DB = 6
export const MAX_DUCKING_DB = 40

export interface RaidRole {
  key: string
  name: string
  icon: RaidIcon
  color: string
  priority: boolean
}

export interface RaidSettings {
  roles: RaidRole[]
  ducking_db: number
  self_assign: boolean
}

export const DEFAULT_RAID_SETTINGS: RaidSettings = {
  roles: [
    { key: 'leader', name: '', icon: 'crown', color: '#e2a03f', priority: true },
    { key: 'tank', name: '', icon: 'shield', color: '#6c8ebf', priority: false },
    { key: 'healer', name: '', icon: 'cross', color: '#4caf7a', priority: false },
    { key: 'damage', name: '', icon: 'sword', color: '#d9534f', priority: false },
    { key: 'support', name: '', icon: 'star', color: '#a77bd6', priority: true },
  ],
  ducking_db: 12,
  self_assign: true,
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

function isIcon(v: unknown): v is RaidIcon {
  return typeof v === 'string' && (RAID_ICONS as readonly string[]).includes(v)
}

/** Reads settings from the server, falling back to defaults per field. */
export function parseRaidSettings(raw: unknown): RaidSettings {
  if (!isRecord(raw)) return DEFAULT_RAID_SETTINGS
  const roles: RaidRole[] = []
  if (Array.isArray(raw.roles)) {
    for (const r of raw.roles) {
      if (!isRecord(r) || typeof r.key !== 'string') continue
      roles.push({
        key: r.key,
        name: typeof r.name === 'string' ? r.name : '',
        icon: isIcon(r.icon) ? r.icon : 'star',
        color: typeof r.color === 'string' ? r.color : '#888888',
        priority: r.priority === true,
      })
    }
  }
  return {
    roles: roles.length > 0 ? roles : DEFAULT_RAID_SETTINGS.roles,
    ducking_db: typeof raw.ducking_db === 'number' ? raw.ducking_db : DEFAULT_RAID_SETTINGS.ducking_db,
    self_assign: typeof raw.self_assign === 'boolean' ? raw.self_assign : DEFAULT_RAID_SETTINGS.self_assign,
  }
}

export function isBuiltinRole(key: string): boolean {
  return (BUILTIN_RAID_ROLES as readonly string[]).includes(key)
}

/** The shown name of a role: the custom name or the translated default. */
export function raidRoleName(role: Pick<RaidRole, 'key' | 'name'>, t: TFunction): string {
  if (role.name.trim()) return role.name.trim()
  return isBuiltinRole(role.key) ? t(`apps.raid.roles.${role.key as (typeof BUILTIN_RAID_ROLES)[number]}`) : role.key
}

/** Linear gain applied to other speakers while a priority role talks. */
export function duckGain(db: number): number {
  const clamped = Math.min(MAX_DUCKING_DB, Math.max(MIN_DUCKING_DB, db))
  return 10 ** (-clamped / 20)
}

const KEY_PATTERN = /^[a-z0-9][a-z0-9-]{0,23}$/
const COLOR_PATTERN = /^#[0-9a-f]{6}$/

/** Derives a key for a new custom role from its name. */
export function roleKeyFromName(name: string, taken: readonly string[]): string {
  const base =
    name
      .toLowerCase()
      .normalize('NFKD')
      .replace(/[\u0300-\u036f]/g, '')
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 20) || 'role'
  let key = base
  for (let i = 2; taken.includes(key); i++) key = `${base}-${i}`
  return key
}

export type RaidSettingsError = 'roles' | 'roleName' | 'roleKey' | 'color' | 'ducking'

/** Client-side check before saving (the server validates again). */
export function validateRaidSettings(s: RaidSettings): RaidSettingsError | null {
  if (s.roles.length === 0 || s.roles.length > MAX_RAID_ROLES) return 'roles'
  const keys = new Set<string>()
  for (const r of s.roles) {
    if (!KEY_PATTERN.test(r.key) || keys.has(r.key)) return 'roleKey'
    keys.add(r.key)
    const name = r.name.trim()
    if (name.length > MAX_RAID_NAME || (!name && !isBuiltinRole(r.key))) return 'roleName'
    if (!COLOR_PATTERN.test(r.color.toLowerCase())) return 'color'
  }
  if (!Number.isInteger(s.ducking_db) || s.ducking_db < MIN_DUCKING_DB || s.ducking_db > MAX_DUCKING_DB) return 'ducking'
  return null
}

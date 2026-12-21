// Pen & Paper: settings and the D&D 5e rules the sheets and the table use.
// The server computes every roll; these helpers only show the numbers.

import type { PnpFigure, PnpHealth, PnpSheet } from '../../../api/apps'

export const PNP_APP = 'pen-and-paper'
/** Game masters run tables, see all secret rolls and edit every character. */
export const PNP_GM = 'gm'

export const MIN_CHARACTERS = 1
export const MAX_CHARACTERS = 20
export const MAX_NAME = 40
export const MAX_SHORT = 40
export const MAX_NOTES = 4000
export const MAX_ATTACKS = 12
export const MAX_RESOURCES = 12
export const MAX_FIGURES = 50
export const MAX_ADD_AT_ONCE = 10
export const MAX_MAP_BYTES = 25 * 1024 * 1024
export const MIN_GRID = 10
export const MAX_GRID = 400
export const MAP_ACCEPT = 'image/jpeg,image/png,image/gif,image/webp'

export interface PnpSettings {
  max_characters: number
  /** Players may roll secretly to the game masters. */
  secret_rolls: boolean
  /** Players see hit points and armor class of NPCs. */
  reveal_npcs: boolean
}

export const DEFAULT_PNP_SETTINGS: PnpSettings = { max_characters: 5, secret_rolls: true, reveal_npcs: false }

export function parsePnpSettings(raw: unknown): PnpSettings {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const d = DEFAULT_PNP_SETTINGS
  const n = r.max_characters
  return {
    max_characters: typeof n === 'number' && Number.isInteger(n) && n >= MIN_CHARACTERS && n <= MAX_CHARACTERS ? n : d.max_characters,
    secret_rolls: typeof r.secret_rolls === 'boolean' ? r.secret_rolls : d.secret_rolls,
    reveal_npcs: typeof r.reveal_npcs === 'boolean' ? r.reveal_npcs : d.reveal_npcs,
  }
}

export const ABILITIES = ['str', 'dex', 'con', 'int', 'wis', 'cha'] as const
export type Ability = (typeof ABILITIES)[number]

/** Skills and their abilities, in the order of the character sheet. */
export const SKILLS: Record<string, Ability> = {
  acrobatics: 'dex',
  animal_handling: 'wis',
  arcana: 'int',
  athletics: 'str',
  deception: 'cha',
  history: 'int',
  insight: 'wis',
  intimidation: 'cha',
  investigation: 'int',
  medicine: 'wis',
  nature: 'int',
  perception: 'wis',
  performance: 'cha',
  persuasion: 'cha',
  religion: 'int',
  sleight_of_hand: 'dex',
  stealth: 'dex',
  survival: 'wis',
}

export const CONDITIONS = [
  'blinded',
  'charmed',
  'deafened',
  'exhaustion',
  'frightened',
  'grappled',
  'incapacitated',
  'invisible',
  'paralyzed',
  'petrified',
  'poisoned',
  'prone',
  'restrained',
  'stunned',
  'unconscious',
  'concentrating',
] as const

/** Token colours offered for characters and figures. */
export const COLORS = ['#8b5cf6', '#3b82f6', '#06b6d4', '#22c55e', '#eab308', '#f97316', '#ef4444', '#ec4899', '#a16207', '#64748b']

/** The modifier of an ability score (floor of (score - 10) / 2). */
export function modifier(score: number): number {
  return Math.floor((score - 10) / 2)
}

export function proficiency(level: number): number {
  return 2 + Math.floor((Math.max(level, 1) - 1) / 4)
}

export function saveModifier(sheet: PnpSheet, ability: Ability): number {
  return modifier(sheet.abilities[ability] ?? 10) + (sheet.saves.includes(ability) ? proficiency(sheet.level) : 0)
}

export function skillModifier(sheet: PnpSheet, skill: string): number {
  const ability = SKILLS[skill]
  return modifier(sheet.abilities[ability] ?? 10) + (sheet.skills[skill] ?? 0) * proficiency(sheet.level)
}

export function initiativeModifier(sheet: PnpSheet): number {
  return modifier(sheet.abilities.dex ?? 10) + sheet.initiative_bonus
}

export function passivePerception(sheet: PnpSheet): number {
  return 10 + skillModifier(sheet, 'perception')
}

/** "+3", "−1" (with a real minus sign), "+0". */
export function formatBonus(n: number): string {
  return n < 0 ? `−${Math.abs(n)}` : `+${n}`
}

export function defaultSheet(color = COLORS[0]): PnpSheet {
  return {
    species: '',
    class: '',
    level: 1,
    background: '',
    alignment: '',
    abilities: { str: 10, dex: 10, con: 10, int: 10, wis: 10, cha: 10 },
    saves: [],
    skills: {},
    ac: 10,
    speed: '',
    hp_max: 10,
    hp: 10,
    hp_temp: 0,
    hit_dice: '',
    initiative_bonus: 0,
    inspiration: false,
    death_saves: { successes: 0, failures: 0 },
    conditions: [],
    attacks: [],
    resources: [],
    notes: '',
    color,
  }
}

/** Health without numbers, as the server computes it. */
export function health(hp: number, max: number): PnpHealth {
  if (hp <= 0) return 'down'
  if (hp * 2 <= max) return 'bloodied'
  if (hp < max) return 'injured'
  return 'unhurt'
}

/** Share of hit points left (0..1) for the bar, or null when unknown. */
export function hpShare(f: Pick<PnpFigure, 'hp' | 'hp_max' | 'health'>): number | null {
  if (f.hp === null || f.hp_max === null || f.hp_max <= 0) return null
  return Math.min(1, Math.max(0, f.hp / f.hp_max))
}

/** Text colour that reads on a token colour. */
export function contrastText(hex: string): string {
  const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(hex)
  if (!m) return '#ffffff'
  const [r, g, b] = [m[1], m[2], m[3]].map((x) => parseInt(x, 16) / 255)
  const lum = 0.2126 * r + 0.7152 * g + 0.0722 * b
  return lum > 0.6 ? '#111827' : '#ffffff'
}

/** Initials for a token ("Goblin 2" → "G2", "Lia Sturmwind" → "LS"). */
export function initials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean)
  if (words.length === 0) return '?'
  const last = words[words.length - 1]
  if (words.length > 1 && /^\d+$/.test(last)) return `${[...words[0]][0].toUpperCase()}${last}`
  if (words.length === 1) return [...words[0]].slice(0, 2).join('').toUpperCase()
  return `${[...words[0]][0]}${[...last][0]}`.toUpperCase()
}

/** Squares a figure of a size takes on the map (at least 1). */
export function footprint(size: number): number {
  return Math.min(Math.max(Math.round(size) || 1, 1), 4)
}

/** Whether the member may change a figure (game masters: all; players: their characters). */
export function canControl(f: Pick<PnpFigure, 'owner_id'>, selfId: string | null, gm: boolean): boolean {
  return gm || (!!f.owner_id && f.owner_id === selfId)
}

export const MAX_MAP_CELLS = 500

/** Squares of the map along one side, as the server counts them (partial squares count). */
export function mapCells(size: number, offset: number, grid: number): number {
  return Math.min(Math.max(Math.ceil((size - offset) / grid), 1), MAX_MAP_CELLS)
}

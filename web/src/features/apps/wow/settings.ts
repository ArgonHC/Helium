// WoW Forever: settings and pure helpers (localised Blizzard names, class
// colours, armory links). Mirrors server/internal/apps/wowforever.

import type { WoWLocalized } from '../../../api/apps'

export const WOW_APP = 'wow-forever'
export const WOW_MANAGE = 'manage'

export const WOW_REGIONS = ['eu', 'us', 'kr', 'tw'] as const
export type WoWRegion = (typeof WOW_REGIONS)[number]

export const MIN_WOW_CHARACTERS = 1
export const MAX_WOW_CHARACTERS = 20

/** What members see of the settings. */
export interface WoWPublicSettings {
  region: WoWRegion
  max_characters: number
  show_in_voice: boolean
  configured: boolean
}

/** What the admin panel sees (the secret never leaves the server). */
export interface WoWAdminSettings {
  region: WoWRegion
  client_id: string
  has_client_secret: boolean
  max_characters: number
  show_in_voice: boolean
}

function isRegion(v: unknown): v is WoWRegion {
  return typeof v === 'string' && (WOW_REGIONS as readonly string[]).includes(v)
}

export function parseWoWSettings(raw: unknown): WoWPublicSettings {
  const o = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  return {
    region: isRegion(o.region) ? o.region : 'eu',
    max_characters: typeof o.max_characters === 'number' ? o.max_characters : 10,
    show_in_voice: o.show_in_voice !== false,
    configured: o.configured === true,
  }
}

export function parseWoWAdminSettings(raw: unknown): WoWAdminSettings {
  const o = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const pub = parseWoWSettings(raw)
  return {
    region: pub.region,
    client_id: typeof o.client_id === 'string' ? o.client_id : '',
    has_client_secret: o.has_client_secret === true,
    max_characters: pub.max_characters,
    show_in_voice: pub.show_in_voice,
  }
}

/** Blizzard locales to try for an interface language, best first. */
const LOCALES: Record<string, string[]> = {
  de: ['de_DE'],
  en: ['en_GB', 'en_US'],
}

/** A Blizzard name in the interface language, falling back to English. */
export function wowName(name: WoWLocalized | null | undefined, language: string): string {
  if (!name) return ''
  const lang = language.slice(0, 2)
  for (const key of [...(LOCALES[lang] ?? []), '', 'en_GB', 'en_US']) {
    if (name[key]) return name[key]
  }
  const first = Object.keys(name).sort()[0]
  return first ? name[first] : ''
}

/** Class colours as the game shows them (by playable class id). */
export const CLASS_COLORS: Record<number, string> = {
  1: '#c69b6d', // Warrior
  2: '#f48cba', // Paladin
  3: '#aad372', // Hunter
  4: '#fff468', // Rogue
  5: '#ffffff', // Priest
  6: '#c41e3a', // Death Knight
  7: '#0070dd', // Shaman
  8: '#3fc7eb', // Mage
  9: '#8788ee', // Warlock
  10: '#00ff98', // Monk
  11: '#ff7c0a', // Druid
  12: '#a330c9', // Demon Hunter
  13: '#33937f', // Evoker
}

export function classColor(classId: number | undefined): string {
  return (classId && CLASS_COLORS[classId]) || '#9aa3b5'
}

/**
 * Text in a class colour that stays readable in both themes: the colour
 * is mixed with the text colour (lighter on dark, darker on light), or
 * with white on a dark overlay.
 */
export function classTextColor(classId: number | undefined, onDark = false): string {
  return `color-mix(in oklab, ${classColor(classId)} ${onDark ? '75%, white' : '65%, var(--color-text)'})`
}

/** Link to the character on the official WoW Forever armory. */
export function armoryUrl(region: string, slug: string, language: string): string {
  const locale = language.startsWith('de') ? 'de-de' : region === 'us' ? 'en-us' : 'en-gb'
  return `https://worldofwarcraft.blizzard.com/${locale}/forever/${encodeURIComponent(region)}/armory/character/${encodeURIComponent(slug)}`
}

/**
 * Light check of what members type before asking the server: an armory
 * link or "Name Surname". The server validates again.
 */
export function looksLikeCharacter(input: string): boolean {
  const v = input.trim()
  if (/\/forever\/(eu|us|kr|tw)\/(armory\/)?character\/[^/?#]+/i.test(v)) return true
  const parts = v.split(/[\s-]+/).filter(Boolean)
  return parts.length === 2 && parts.every((p) => /^\p{L}{2,24}$/u.test(p))
}

/** Faction colours for tags. */
export function factionTone(faction: string): 'accent' | 'danger' | 'muted' {
  if (faction === 'ALLIANCE') return 'accent'
  if (faction === 'HORDE') return 'danger'
  return 'muted'
}

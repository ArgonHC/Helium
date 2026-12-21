// Pen & Paper chat commands: "/roll 2d6+3 Fireball", "/r stealth adv",
// "/gmroll 1d20" (secret). Checks of the active character are found by
// their English or German name; everything else goes to the server as dice
// notation, which it parses and rolls.

import type { PnpAttack } from '../../../api/apps'
import { ABILITIES, SKILLS } from './rules'

export const ROLL_COMMANDS = ['roll', 'r'] as const
export const SECRET_COMMANDS = ['gmroll', 'gr'] as const

export type RollCommand =
  | { type: 'help'; secret: boolean }
  | { type: 'dice'; secret: boolean; input: string }
  | { type: 'check'; secret: boolean; check: string; mode?: 'adv' | 'dis'; extra?: string; label?: string }

/** Lower case without accents ("Stärke" → "starke"). */
export function normalizeWord(s: string): string {
  return s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().replace(/[_-]+/g, ' ').replace(/\s+/g, ' ').trim()
}

/** Names of checks → check keys ("heimlichkeit" → "skill:stealth"). */
export type CheckVocabulary = Map<string, string>

/** Translated names of abilities and skills, per language. */
export interface RuleNames {
  ability: (key: string) => string
  abilityShort: (key: string) => string
  skill: (key: string) => string
}

const SAVE_WORDS = ['save', 'saving throw', 'rw', 'rettungswurf', 'rettung']
const INITIATIVE_WORDS = ['init', 'initiative', 'ini']
const DEATH_WORDS = ['death', 'death save', 'deathsave', 'todesrettungswurf', 'todeswurf', 'todesrw']
const CHECK_WORDS = ['check', 'probe', 'wurf']

/** Builds the names a check can be typed as, in all given languages. */
export function checkVocabulary(languages: RuleNames[], attacks: PnpAttack[] = []): CheckVocabulary {
  const v: CheckVocabulary = new Map()
  const add = (name: string, key: string) => {
    const n = normalizeWord(name)
    if (n && !v.has(n)) v.set(n, key)
  }
  for (const w of INITIATIVE_WORDS) add(w, 'initiative')
  for (const w of DEATH_WORDS) add(w, 'death')
  for (const skill of Object.keys(SKILLS)) {
    add(skill, `skill:${skill}`)
    for (const l of languages) add(l.skill(skill), `skill:${skill}`)
  }
  for (const ability of ABILITIES) {
    const names = new Set([ability, ...languages.flatMap((l) => [l.ability(ability), l.abilityShort(ability)])])
    for (const name of names) {
      add(name, `ability:${ability}`)
      for (const w of CHECK_WORDS) {
        add(`${name} ${w}`, `ability:${ability}`)
        add(`${w} ${name}`, `ability:${ability}`)
      }
      for (const w of SAVE_WORDS) {
        add(`${name} ${w}`, `save:${ability}`)
        add(`${w} ${name}`, `save:${ability}`)
        add(`${name}${w}`, `save:${ability}`)
      }
    }
  }
  for (const a of attacks) add(a.name, `attack:${a.id}`)
  return v
}

const MODE_WORDS: Record<string, 'adv' | 'dis'> = {
  adv: 'adv',
  advantage: 'adv',
  vorteil: 'adv',
  vt: 'adv',
  dis: 'dis',
  disadvantage: 'dis',
  nachteil: 'dis',
  nt: 'dis',
}

/** Splits "/roll …" into the command and its arguments, or null. */
export function splitCommand(text: string): { name: string; secret: boolean; rest: string } | null {
  const m = /^\/([a-z]+)(?:\s+([\s\S]*))?$/i.exec(text.trim())
  if (!m) return null
  const name = m[1].toLowerCase()
  const secret = (SECRET_COMMANDS as readonly string[]).includes(name)
  if (!secret && !(ROLL_COMMANDS as readonly string[]).includes(name)) return null
  return { name, secret, rest: (m[2] ?? '').trim() }
}

/** Parses a roll command, or returns null for other text. */
export function parseRollCommand(text: string, vocabulary: CheckVocabulary): RollCommand | null {
  const cmd = splitCommand(text)
  if (!cmd) return null
  const { secret, rest } = cmd
  if (!rest || rest === '?' || normalizeWord(rest) === 'help' || normalizeWord(rest) === 'hilfe') return { type: 'help', secret }
  const words = rest.split(/\s+/)
  // The longest run of leading words that names a check.
  for (let k = Math.min(words.length, 4); k >= 1; k--) {
    const key = vocabulary.get(normalizeWord(words.slice(0, k).join(' ')))
    if (!key) continue
    let mode: 'adv' | 'dis' | undefined
    const extra: string[] = []
    const label: string[] = []
    for (const w of words.slice(k)) {
      const m = MODE_WORDS[normalizeWord(w)]
      if (m && !mode && label.length === 0) mode = m
      else if (/^[+-]/.test(w) && label.length === 0) extra.push(w)
      else label.push(w)
    }
    return {
      type: 'check',
      secret,
      check: key,
      ...(mode ? { mode } : {}),
      ...(extra.length > 0 ? { extra: extra.join('') } : {}),
      ...(label.length > 0 ? { label: label.join(' ') } : {}),
    }
  }
  // Dice notation; "vorteil+5" is "adv+5".
  const input = rest.replace(/^(\S+)/, (w) => {
    const m = MODE_WORDS[normalizeWord(w.replace(/[+-].*$/, ''))]
    return m ? w.replace(/^[^+-]+/, m) : w
  })
  return { type: 'dice', secret, input }
}

/** Check names starting with the typed word (for suggestions), best first. */
export function suggestChecks(vocabulary: CheckVocabulary, typed: string, limit = 6): { name: string; key: string }[] {
  const q = normalizeWord(typed)
  if (!q) return []
  const seen = new Set<string>()
  const out: { name: string; key: string }[] = []
  for (const [name, key] of vocabulary) {
    if (!name.startsWith(q) || seen.has(key)) continue
    seen.add(key)
    out.push({ name, key })
  }
  out.sort((a, b) => a.name.length - b.name.length || a.name.localeCompare(b.name))
  return out.slice(0, limit)
}

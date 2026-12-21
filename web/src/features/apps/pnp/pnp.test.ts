import { describe, expect, it } from 'vitest'
import type { PnpSheet } from '../../../api/apps'
import { checkVocabulary, normalizeWord, parseRollCommand, splitCommand, suggestChecks, type RuleNames } from './command'
import {
  canControl,
  defaultSheet,
  formatBonus,
  health,
  initials,
  mapCells,
  modifier,
  parsePnpSettings,
  proficiency,
  saveModifier,
  skillModifier,
} from './rules'

const en: RuleNames = {
  ability: (k) => ({ str: 'Strength', dex: 'Dexterity', con: 'Constitution', int: 'Intelligence', wis: 'Wisdom', cha: 'Charisma' })[k] ?? k,
  abilityShort: (k) => k.toUpperCase(),
  skill: (k) => ({ stealth: 'Stealth', sleight_of_hand: 'Sleight of Hand', animal_handling: 'Animal Handling' })[k] ?? k,
}
const de: RuleNames = {
  ability: (k) => ({ str: 'Stärke', dex: 'Geschicklichkeit', con: 'Konstitution', int: 'Intelligenz', wis: 'Weisheit', cha: 'Charisma' })[k] ?? k,
  abilityShort: (k) => ({ str: 'STÄ', dex: 'GES', con: 'KON', int: 'INT', wis: 'WEI', cha: 'CHA' })[k] ?? k,
  skill: (k) => ({ stealth: 'Heimlichkeit', sleight_of_hand: 'Fingerfertigkeit', animal_handling: 'Mit Tieren umgehen' })[k] ?? k,
}
const vocabulary = checkVocabulary([en, de], [{ id: 'a1b2c3d4', name: 'Longsword', bonus: 5, damage: '1d8+3', note: '' }])

describe('roll commands', () => {
  it('recognises the commands', () => {
    expect(splitCommand('/roll 2d6')).toEqual({ name: 'roll', secret: false, rest: '2d6' })
    expect(splitCommand('/GR d20')).toEqual({ name: 'gr', secret: true, rest: 'd20' })
    expect(splitCommand('/shrug')).toBeNull()
    expect(splitCommand('roll 2d6')).toBeNull()
  })

  it('passes dice notation to the server', () => {
    expect(parseRollCommand('/roll 20', vocabulary)).toEqual({ type: 'dice', secret: false, input: '20' })
    expect(parseRollCommand('/r 2d6+3 Fireball', vocabulary)).toEqual({ type: 'dice', secret: false, input: '2d6+3 Fireball' })
    expect(parseRollCommand('/gmroll vorteil+5', vocabulary)).toEqual({ type: 'dice', secret: true, input: 'adv+5' })
  })

  it('finds checks in English and German', () => {
    expect(parseRollCommand('/roll stealth', vocabulary)).toEqual({ type: 'check', secret: false, check: 'skill:stealth' })
    expect(parseRollCommand('/roll Heimlichkeit vorteil', vocabulary)).toEqual({ type: 'check', secret: false, check: 'skill:stealth', mode: 'adv' })
    expect(parseRollCommand('/roll mit tieren umgehen', vocabulary)).toMatchObject({ check: 'skill:animal_handling' })
    expect(parseRollCommand('/roll stärke rettungswurf dis +1d4 Bless', vocabulary)).toEqual({
      type: 'check',
      secret: false,
      check: 'save:str',
      mode: 'dis',
      extra: '+1d4',
      label: 'Bless',
    })
    expect(parseRollCommand('/roll dex save', vocabulary)).toMatchObject({ check: 'save:dex' })
    expect(parseRollCommand('/roll ges', vocabulary)).toMatchObject({ check: 'ability:dex' })
    expect(parseRollCommand('/roll init', vocabulary)).toMatchObject({ check: 'initiative' })
    expect(parseRollCommand('/roll longsword adv', vocabulary)).toMatchObject({ check: 'attack:a1b2c3d4', mode: 'adv' })
  })

  it('shows help without arguments', () => {
    expect(parseRollCommand('/roll', vocabulary)).toEqual({ type: 'help', secret: false })
    expect(parseRollCommand('/gmroll hilfe', vocabulary)).toEqual({ type: 'help', secret: true })
  })

  it('suggests checks by prefix, shortest first', () => {
    const list = suggestChecks(vocabulary, 'st')
    expect(list[0]).toEqual({ name: 'str', key: 'ability:str' })
    expect(list.map((s) => s.key)).toContain('skill:stealth')
    expect(new Set(list.map((s) => s.key)).size).toBe(list.length)
    expect(normalizeWord('Mit_Tieren-Umgehen')).toBe('mit tieren umgehen')
  })
})

describe('rules', () => {
  const sheet: PnpSheet = {
    ...defaultSheet(),
    level: 5,
    abilities: { str: 8, dex: 16, con: 14, int: 10, wis: 13, cha: 9 },
    saves: ['dex'],
    skills: { stealth: 2, perception: 1 },
  }

  it('computes modifiers like the server', () => {
    expect([1, 7, 8, 9, 10, 11, 20, 30].map(modifier)).toEqual([-5, -2, -1, -1, 0, 0, 5, 10])
    expect([1, 4, 5, 9, 13, 17, 20].map(proficiency)).toEqual([2, 2, 3, 4, 5, 6, 6])
    expect(saveModifier(sheet, 'dex')).toBe(6)
    expect(saveModifier(sheet, 'str')).toBe(-1)
    expect(skillModifier(sheet, 'stealth')).toBe(9)
    expect(skillModifier(sheet, 'perception')).toBe(4)
    expect(formatBonus(-2)).toBe('−2')
    expect(formatBonus(0)).toBe('+0')
  })

  it('describes health and tokens', () => {
    expect([health(10, 10), health(6, 10), health(5, 10), health(0, 10)]).toEqual(['unhurt', 'injured', 'bloodied', 'down'])
    expect(initials('Goblin 12')).toBe('G12')
    expect(initials('Lia Sturmwind')).toBe('LS')
    expect(initials('Ödland')).toBe('ÖD')
    expect(mapCells(1000, 0, 70)).toBe(15)
    expect(mapCells(1000, 30, 70)).toBe(14)
    expect(canControl({ owner_id: 'u1' }, 'u1', false)).toBe(true)
    expect(canControl({ owner_id: null }, 'u1', false)).toBe(false)
    expect(canControl({ owner_id: null }, 'u1', true)).toBe(true)
  })

  it('reads settings with defaults', () => {
    expect(parsePnpSettings(null)).toEqual({ max_characters: 5, secret_rolls: true, reveal_npcs: false })
    expect(parsePnpSettings({ max_characters: 30, secret_rolls: false })).toEqual({ max_characters: 5, secret_rolls: false, reveal_npcs: false })
  })
})

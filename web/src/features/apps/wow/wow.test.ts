import { describe, expect, it } from 'vitest'
import { armoryUrl, classColor, classTextColor, looksLikeCharacter, parseWoWAdminSettings, parseWoWSettings, wowName } from './settings'

describe('wowName', () => {
  const name = { en_US: 'Warrior', en_GB: 'Warrior (GB)', de_DE: 'Krieger', fr_FR: 'Guerrier' }

  it('picks the interface language and falls back to English', () => {
    expect(wowName(name, 'de')).toBe('Krieger')
    expect(wowName(name, 'de-AT')).toBe('Krieger')
    expect(wowName(name, 'en')).toBe('Warrior (GB)')
    expect(wowName({ en_US: 'Warrior', fr_FR: 'Guerrier' }, 'de')).toBe('Warrior')
    expect(wowName({ fr_FR: 'Guerrier', es_ES: 'Guerrero' }, 'de')).toBe('Guerrero')
  })

  it('uses unlocalised names and handles missing ones', () => {
    expect(wowName({ '': 'Eisenwacht' }, 'de')).toBe('Eisenwacht')
    expect(wowName(null, 'en')).toBe('')
    expect(wowName({}, 'en')).toBe('')
  })
})

describe('settings', () => {
  it('parses public settings with defaults', () => {
    expect(parseWoWSettings(null)).toEqual({ region: 'eu', max_characters: 10, show_in_voice: true, configured: false })
    expect(parseWoWSettings({ region: 'us', max_characters: 3, show_in_voice: false, configured: true })).toEqual({
      region: 'us',
      max_characters: 3,
      show_in_voice: false,
      configured: true,
    })
    expect(parseWoWSettings({ region: 'cn' }).region).toBe('eu')
  })

  it('parses admin settings without a secret', () => {
    const admin = parseWoWAdminSettings({ region: 'kr', client_id: 'abc', has_client_secret: true, max_characters: 5, show_in_voice: true })
    expect(admin).toEqual({ region: 'kr', client_id: 'abc', has_client_secret: true, max_characters: 5, show_in_voice: true })
    expect(parseWoWAdminSettings({}).client_id).toBe('')
  })
})

describe('characters', () => {
  it('recognises armory links and names', () => {
    expect(looksLikeCharacter('https://worldofwarcraft.blizzard.com/de-de/forever/eu/armory/character/gernhart-reinholzend')).toBe(true)
    expect(looksLikeCharacter('Gernhart Reinholzend')).toBe(true)
    expect(looksLikeCharacter('sédexus-shimizu')).toBe(true)
    expect(looksLikeCharacter('Gernhart')).toBe(false)
    expect(looksLikeCharacter('Gern hart Reinholzend')).toBe(false)
    expect(looksLikeCharacter('Thr4ll Durotan')).toBe(false)
  })

  it('links the armory in the interface language', () => {
    expect(armoryUrl('eu', 'gernhart-reinholzend', 'de')).toBe('https://worldofwarcraft.blizzard.com/de-de/forever/eu/armory/character/gernhart-reinholzend')
    expect(armoryUrl('us', 'anduin-wrynn', 'en')).toBe('https://worldofwarcraft.blizzard.com/en-us/forever/us/armory/character/anduin-wrynn')
    expect(armoryUrl('eu', 'pröudmoore-x', 'en')).toBe('https://worldofwarcraft.blizzard.com/en-gb/forever/eu/armory/character/pr%C3%B6udmoore-x')
  })

  it('knows class colours and keeps text readable', () => {
    expect(classColor(1)).toBe('#c69b6d')
    expect(classColor(99)).toBe('#9aa3b5')
    expect(classTextColor(5)).toBe('color-mix(in oklab, #ffffff 65%, var(--color-text))')
    expect(classTextColor(9, true)).toBe('color-mix(in oklab, #8788ee 75%, white)')
  })
})

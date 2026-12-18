import { describe, expect, it } from 'vitest'
import { applyReaction } from '../../stores/messages'
import { customId, customToken, decodeCustomEmojis, emojiByName, emojiLabel, emojiNameFromFile, encodeCustomEmojis, knownTokens, searchCustom, validEmojiName } from './custom'
import { buildEmojiData, emojiQuery, searchEmojis, withTone, type RawEmoji, type RawMessages } from './data'
import { MAX_RECENT, pushRecent } from './store'

const messages: RawMessages = {
  groups: [
    { key: 'smileys-emotion', message: 'Smileys', order: 0 },
    { key: 'people-body', message: 'People', order: 1 },
    { key: 'component', message: 'Components', order: 2 },
  ],
}

const raw: RawEmoji[] = [
  { label: 'grinning face', emoji: '😀', tags: ['face', 'grin'], group: 0, order: 1, version: 1 },
  { label: 'face with tears of joy', emoji: '😂', tags: ['laugh', 'tear'], group: 0, order: 2, version: 0.6 },
  { label: 'grinning squinting face', emoji: '😆', tags: ['laugh', 'satisfied'], group: 0, order: 3, version: 0.6 },
  { label: 'melting face', emoji: '🫠', tags: ['melt'], group: 0, order: 4, version: 14 },
  { label: 'face with bags under eyes', emoji: '🫩', tags: ['tired'], group: 0, order: 5, version: 16 },
  { label: 'lächelndes Gesicht', emoji: '☺️', tags: ['lächeln'], group: 0, order: 5.5, version: 0.6 },
  { label: 'lachendes Gesicht', emoji: '😄', tags: ['lachen'], group: 0, order: 5.6, version: 0.6 },
  {
    label: 'thumbs up',
    emoji: '👍️',
    tags: ['+1', 'like'],
    group: 1,
    order: 6,
    version: 0.6,
    skins: [1, 2, 3, 4, 5].map((tone) => ({ emoji: `👍${String.fromCodePoint(0x1f3fa + tone)}`, tone, version: 1 })),
  },
  { label: 'light skin tone', emoji: '🏻', group: 2, order: 7, version: 1 },
  { label: 'regional indicator A', emoji: '🇦', version: 0 },
]

describe('emoji data', () => {
  const data = buildEmojiData(raw, messages)

  it('groups supported emojis and drops components and newer versions', () => {
    expect(data.groups.map((g) => g.key)).toEqual(['smileys-emotion', 'people-body'])
    expect(data.all.map((e) => e.emoji)).toEqual(['😀', '😂', '😆', '🫠', '☺️', '😄', '👍️'])
    expect(data.byEmoji.get('👍')?.label).toBe('thumbs up')
    expect(data.byEmoji.get('👍🏽')?.label).toBe('thumbs up')
  })

  it('applies skin tones', () => {
    const thumbs = data.byEmoji.get('👍️')
    expect(thumbs && withTone(thumbs, 0)).toBe('👍️')
    expect(thumbs && withTone(thumbs, 3)).toBe('👍🏽')
    expect(withTone(data.all[0], 3)).toBe('😀')
  })

  it('ranks names before keywords', () => {
    expect(searchEmojis(data, 'grin').map((e) => e.emoji)).toEqual(['😀', '😆'])
    expect(searchEmojis(data, 'laugh').map((e) => e.emoji)).toEqual(['😂', '😆'])
    expect(searchEmojis(data, '+1').map((e) => e.emoji)).toEqual(['👍️'])
    expect(searchEmojis(data, 'MELT')).toHaveLength(1)
    expect(searchEmojis(data, '  ')).toEqual([])
    // Umlauts matter first; without them, matches still come later.
    expect(searchEmojis(data, 'lach').map((e) => e.emoji)).toEqual(['😄', '☺️'])
    expect(searchEmojis(data, 'lacheln').map((e) => e.emoji)).toEqual(['☺️'])
  })

  it('finds the :name before the caret', () => {
    expect(emojiQuery('hi :gri', 7)).toEqual({ start: 3, query: 'gri' })
    expect(emojiQuery(':smile', 6)).toEqual({ start: 0, query: 'smile' })
    expect(emojiQuery('at 12:30', 8)).toBeNull()
    expect(emojiQuery('see https://x', 13)).toBeNull()
    expect(emojiQuery('hi :g', 5)).toBeNull()
    expect(emojiQuery('hi :grin more', 13)).toBeNull()
  })

  it('keeps recently used emojis unique and short', () => {
    expect(pushRecent(['😀', '😂'], '😂')).toEqual(['😂', '😀'])
    const many = Array.from({ length: MAX_RECENT }, (_, i) => String(i))
    expect(pushRecent(many, '😀')).toHaveLength(MAX_RECENT)
  })
})

describe('reactions', () => {
  it('adds and removes users per emoji', () => {
    let r = applyReaction([], '👍', 'a', true)
    r = applyReaction(r, '👍', 'b', true)
    r = applyReaction(r, '🎉', 'a', true)
    expect(r).toEqual([
      { emoji: '👍', user_ids: ['a', 'b'] },
      { emoji: '🎉', user_ids: ['a'] },
    ])
    expect(applyReaction(r, '👍', 'a', true)).toBe(r)
    r = applyReaction(r, '👍', 'a', false)
    r = applyReaction(r, '🎉', 'a', false)
    expect(r).toEqual([{ emoji: '👍', user_ids: ['b'] }])
    expect(applyReaction(r, '🎉', 'a', false)).toBe(r)
  })
})

describe('custom emojis', () => {
  const party = { id: 'e1', name: 'party', url: '/a' }
  const parrot = { id: 'e2', name: 'party_parrot', url: '/b' }
  const wave = { id: 'e3', name: 'wave', url: '/c' }
  const byName = emojiByName({ e1: party, e2: parrot, e3: wave })

  it('encodes known :names: outside of code', () => {
    expect(encodeCustomEmojis('hi :wave::PARTY: and :nope: `:wave:`', byName)).toBe('hi <:wave:e3><:party:e1> and :nope: `:wave:`')
    expect(encodeCustomEmojis('at 12:30:45 or <:wave:e3>', byName)).toBe('at 12:30:45 or <:wave:e3>')
  })

  it('finds names by prefix first', () => {
    expect(searchCustom([wave, parrot, party], 'par').map((e) => e.name)).toEqual(['party', 'party_parrot'])
    expect(searchCustom([wave, parrot, party], 'rot').map((e) => e.name)).toEqual(['party_parrot'])
    expect(searchCustom([wave], ':')).toEqual([])
  })

  it('maps picker values', () => {
    expect(customId(customToken('e1'))).toBe('e1')
    expect(customId('👍')).toBeNull()
    expect(emojiLabel('c:e1', { e1: party })).toBe(':party:')
    expect(knownTokens(['c:e1', 'c:gone', '👍'], { e1: party })).toEqual(['c:e1', '👍'])
  })

  it('suggests names from file names', () => {
    expect(emojiNameFromFile('Party Parrot (2).GIF')).toBe('party_parrot_2')
    expect(emojiNameFromFile('Überraschung.png')).toBe('uberraschung')
    expect(emojiNameFromFile('😀.png')).toBe('')
    expect(validEmojiName('ok_1')).toBe(true)
    expect(validEmojiName('Nope')).toBe(false)
  })
})

describe('custom emoji decoding', () => {
  it('turns stored emojis back into :names:', () => {
    const id = '0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b'
    const known = { id, name: 'renamed', url: '/a' }
    expect(decodeCustomEmojis(`hi <:old:${id}> \`<:old:${id}>\``, (x) => (x === id ? known : undefined))).toBe(`hi :renamed: \`<:old:${id}>\``)
  })
})

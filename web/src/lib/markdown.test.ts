import { describe, expect, it } from 'vitest'
import { decodeMentions, encodeMentions, mentionQuery } from './mentions'
import { markdownToText, parseInline, parseMarkdown, safeUrl } from './markdown'

const ID = '0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b'

describe('parseInline', () => {
  it('parses emphasis, code and strike-through', () => {
    expect(parseInline('**bold** and *it* `x*y*` ~~gone~~')).toEqual([
      { type: 'strong', children: [{ type: 'text', text: 'bold' }] },
      { type: 'text', text: ' and ' },
      { type: 'em', children: [{ type: 'text', text: 'it' }] },
      { type: 'text', text: ' ' },
      { type: 'code', text: 'x*y*' },
      { type: 'text', text: ' ' },
      { type: 'del', children: [{ type: 'text', text: 'gone' }] },
    ])
  })

  it('nests italics inside bold and keeps unmatched markers as text', () => {
    expect(parseInline('**a *b* c**')).toEqual([
      {
        type: 'strong',
        children: [
          { type: 'text', text: 'a ' },
          { type: 'em', children: [{ type: 'text', text: 'b' }] },
          { type: 'text', text: ' c' },
        ],
      },
    ])
    expect(parseInline('2 * 3 = 6 and **open')).toEqual([{ type: 'text', text: '2 * 3 = 6 and **open' }])
  })

  it('does not treat underscores inside words as emphasis', () => {
    expect(parseInline('snake_case_name')).toEqual([{ type: 'text', text: 'snake_case_name' }])
    expect(parseInline('__under__')).toEqual([{ type: 'u', children: [{ type: 'text', text: 'under' }] }])
  })

  it('parses spoilers, mentions, @everyone and escapes', () => {
    expect(parseInline(`||secret|| <@${ID}> @everyone \\*not\\*`)).toEqual([
      { type: 'spoiler', children: [{ type: 'text', text: 'secret' }] },
      { type: 'text', text: ' ' },
      { type: 'mention', userId: ID },
      { type: 'text', text: ' ' },
      { type: 'everyone' },
      { type: 'text', text: ' *not*' },
    ])
  })

  it('links only safe URLs and trims trailing punctuation from bare links', () => {
    expect(parseInline('see https://example.com/a_(b).')).toEqual([
      { type: 'text', text: 'see ' },
      { type: 'link', href: 'https://example.com/a_(b)', children: [{ type: 'text', text: 'https://example.com/a_(b)' }] },
      { type: 'text', text: '.' },
    ])
    expect(parseInline('[docs](https://example.com/docs)')).toEqual([
      { type: 'link', href: 'https://example.com/docs', children: [{ type: 'text', text: 'docs' }] },
    ])
    const evil = parseInline('[click](javascript:alert(1))')
    expect(evil.some((n) => n.type === 'link')).toBe(false)
  })
})

describe('safeUrl', () => {
  it('accepts http, https and mailto only', () => {
    expect(safeUrl('https://example.com')).toBe('https://example.com/')
    expect(safeUrl('mailto:a@example.com')).toBe('mailto:a@example.com')
    expect(safeUrl('javascript:alert(1)')).toBeNull()
    expect(safeUrl('data:text/html,hi')).toBeNull()
    expect(safeUrl('//example.com')).toBeNull()
  })
})

describe('parseMarkdown', () => {
  it('parses fenced code without inline formatting', () => {
    expect(parseMarkdown('```js\nconst a = **1**\n```')).toEqual([{ type: 'code', lang: 'js', text: 'const a = **1**' }])
  })

  it('parses headings, quotes and lists', () => {
    const blocks = parseMarkdown('# Title\n> quoted\n- one\n- two\n  1. nested')
    expect(blocks[0]).toEqual({ type: 'heading', level: 1, children: [{ type: 'text', text: 'Title' }] })
    expect(blocks[1]).toEqual({ type: 'quote', children: [{ type: 'paragraph', children: [{ type: 'text', text: 'quoted' }] }] })
    expect(blocks[2].type).toBe('list')
    const list = blocks[2] as Extract<(typeof blocks)[number], { type: 'list' }>
    expect(list.ordered).toBe(false)
    expect(list.items).toHaveLength(2)
    expect(list.items[1][1]).toMatchObject({ type: 'list', ordered: true, start: 1 })
  })

  it('keeps single line breaks inside a paragraph', () => {
    expect(parseMarkdown('a\nb')).toEqual([
      {
        type: 'paragraph',
        children: [{ type: 'text', text: 'a' }, { type: 'br' }, { type: 'text', text: 'b' }],
      },
    ])
  })

  it('limits nesting depth', () => {
    const deep = '>'.repeat(50) + ' x'
    expect(() => parseMarkdown(deep)).not.toThrow()
  })
})

describe('markdownToText', () => {
  it('flattens formatting, hides spoilers and names mentions', () => {
    expect(markdownToText(`**Hi** <@${ID}>, ||secret||\n- item`, () => 'alice')).toBe('Hi @alice, ▒▒▒ item')
  })

  it('writes custom emojis as :name:', () => {
    expect(markdownToText(`gg <:party_parrot:${ID}>`)).toBe('gg :party_parrot:')
  })
})

describe('custom emojis', () => {
  it('parses <:name:id> outside of code', () => {
    expect(parseInline(`a<:wave:${ID.toUpperCase()}>b`)).toEqual([
      { type: 'text', text: 'a' },
      { type: 'emoji', name: 'wave', id: ID },
      { type: 'text', text: 'b' },
    ])
    expect(parseInline(`\`<:wave:${ID}>\``)).toEqual([{ type: 'code', text: `<:wave:${ID}>` }])
    expect(parseInline('<:Wave:nope>')).toEqual([{ type: 'text', text: '<:Wave:nope>' }])
  })
})

describe('mentions', () => {
  const ids: Record<string, string> = { alice: ID }
  const names: Record<string, string> = { [ID]: 'alice' }

  it('encodes known user names outside of code', () => {
    expect(encodeMentions('hi @Alice and @bob, `@alice`', (n) => ids[n])).toBe(`hi <@${ID}> and @bob, \`@alice\``)
    expect(encodeMentions('mail a@alice.example', (n) => ids[n])).toBe('mail a@alice.example')
    expect(encodeMentions('thanks @alice.', (n) => ids[n])).toBe(`thanks <@${ID}>.`)
  })

  it('decodes mention tokens for editing', () => {
    expect(decodeMentions(`hey <@${ID}>`, (id) => names[id])).toBe('hey @alice')
    expect(decodeMentions('```\n<@' + ID + '>\n```', (id) => names[id])).toBe('```\n<@' + ID + '>\n```')
  })

  it('finds the mention being typed', () => {
    expect(mentionQuery('hello @al', 9)).toEqual({ start: 6, query: 'al' })
    expect(mentionQuery('hello @', 7)).toEqual({ start: 6, query: '' })
    expect(mentionQuery('mail a@b', 8)).toBeNull()
  })
})

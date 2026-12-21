import { describe, expect, it } from 'vitest'
import type { ChannelView, RoleView } from '../api/types'
import { decodeMentions, encodeMentions, mentionQuery, mentionableRoles, mentionsUser } from './mentions'
import { markdownToText, parseInline, parseMarkdown, safeUrl } from './markdown'

const ID = '0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b'
const RID = '0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5c'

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

  it('parses role mentions outside of code', () => {
    expect(parseInline(`<@&${RID.toUpperCase()}> \`<@&${RID}>\``)).toEqual([
      { type: 'role', roleId: RID },
      { type: 'text', text: ' ' },
      { type: 'code', text: `<@&${RID}>` },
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

  it('names role mentions', () => {
    expect(
      markdownToText(
        `<@&${RID}> pull at 8`,
        () => 'alice',
        () => 'Raid Leads',
      ),
    ).toBe('@Raid Leads pull at 8')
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
    expect(
      decodeMentions(
        `<@&${RID}> and <@${ID}>`,
        (id) => names[id],
        (id) => (id === RID ? 'Raid Leads' : undefined),
      ),
    ).toBe('@Raid Leads and @alice')
  })

  it('encodes role names, also with spaces', () => {
    const roles = [
      { id: RID, name: 'Raid Leads' },
      { id: 'short', name: 'Raid' },
      { id: 'alice-role', name: 'alice' },
    ]
    const users: Record<string, string> = { alice: ID, raid: 'user-raid' }
    expect(encodeMentions('@raid leads, pull!', (n) => users[n], roles)).toBe(`<@&${RID}>, pull!`)
    // A user wins a tie, a longer role name wins over a shorter user name.
    expect(encodeMentions('@alice @Raid now', (n) => users[n], roles)).toBe(`<@${ID}> <@user-raid> now`)
    expect(encodeMentions('@Raiders and `@Raid Leads`', (n) => users[n], roles)).toBe('@Raiders and `@Raid Leads`')
    expect(encodeMentions('mail x@Raid Leads', (n) => users[n], roles)).toBe('mail x@Raid Leads')
    expect(encodeMentions('@Raid Leads', () => undefined)).toBe('@Raid Leads')
  })

  it('finds role mentions of the user', () => {
    expect(mentionsUser({ mentions: [], mention_roles: [RID] }, 'me', [RID])).toBe(true)
    expect(mentionsUser({ mentions: ['me'], mention_roles: [] }, 'me', undefined)).toBe(true)
    expect(mentionsUser({ mentions: [], mention_roles: [RID] }, 'me', ['other'])).toBe(false)
    expect(mentionsUser({ mentions: [], mention_roles: [RID] }, null, [RID])).toBe(false)
  })

  it('lists the roles that can be mentioned', () => {
    const role = (id: string, mentionable: boolean, position: number): RoleView => ({ id, name: id, color: null, position, hoist: false, mentionable })
    const roles = { open: role('open', true, 10), closed: role('closed', false, 20), top: role('top', true, 30) }
    const channel = (permissions: number, host = false): Pick<ChannelView, 'permissions' | 'federation'> => ({
      permissions,
      federation: host ? { host: { server_id: 's', name: 'Other' }, available: true, servers: [] } : null,
    })
    expect(mentionableRoles(roles, channel(0)).map((r) => r.id)).toEqual(['top', 'open'])
    expect(mentionableRoles(roles, channel(1 << 26)).map((r) => r.id)).toEqual(['top', 'closed', 'open'])
    expect(mentionableRoles(roles, channel(1 << 26, true))).toEqual([])
    expect(mentionableRoles(roles, undefined)).toEqual([])
  })

  it('finds the mention being typed', () => {
    expect(mentionQuery('hello @al', 9)).toEqual({ start: 6, query: 'al' })
    expect(mentionQuery('hello @', 7)).toEqual({ start: 6, query: '' })
    expect(mentionQuery('mail a@b', 8)).toBeNull()
  })
})

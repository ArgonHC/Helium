// Custom server emojis: reaction keys are "c:<id>", message text stores
// "<:name:id>" and the composer shows ":name:" while typing.

import type { CustomEmoji } from '../../api/types'
import { splitCode } from '../../lib/mentions'

const PREFIX = 'c:'

/** At most this many custom emojis per server (server: httpapi.MaxEmojis). */
export const MAX_EMOJIS = 200

const NAME = /^[a-z0-9_]{2,32}$/

export function validEmojiName(name: string): boolean {
  return NAME.test(name)
}

/** A valid name suggestion from an uploaded file name ("Party Parrot.gif" → "party_parrot"). */
export function emojiNameFromFile(fileName: string): string {
  const base = fileName
    .replace(/\.[^.]*$/, '')
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
  const name = base
    .toLowerCase()
    .replace(/[^a-z0-9_]+/g, '_')
    .replace(/_+/g, '_')
    .replace(/^_|_$/g, '')
    .slice(0, 32)
  return name.length >= 2 ? name : ''
}

/** The reaction key (and picker value) of a custom emoji. */
export function customToken(id: string): string {
  return PREFIX + id
}

/** The emoji id of a custom reaction key, or null for Unicode emojis. */
export function customId(token: string): string | null {
  return token.startsWith(PREFIX) ? token.slice(PREFIX.length) : null
}

/** The stored form of a custom emoji in message text. */
export function emojiMarkup(e: Pick<CustomEmoji, 'id' | 'name'>): string {
  return `<:${e.name}:${e.id}>`
}

/** The readable form of a picker value (":name:" for custom emojis). */
export function emojiLabel(value: string, emojis: Record<string, CustomEmoji>): string {
  const id = customId(value)
  if (id === null) return value
  return `:${emojis[id]?.name ?? '?'}:`
}

/** Drops custom emojis that no longer exist from a list of picker values. */
export function knownTokens(tokens: string[], emojis: Record<string, CustomEmoji>): string[] {
  return tokens.filter((t) => {
    const id = customId(t)
    return id === null || id in emojis
  })
}

/** Emojis whose name contains the query; names starting with it first. */
export function searchCustom(emojis: Iterable<CustomEmoji>, query: string, limit = 50): CustomEmoji[] {
  const q = query.trim().toLowerCase().replace(/^:|:$/g, '')
  if (!q) return []
  const starts: CustomEmoji[] = []
  const contains: CustomEmoji[] = []
  for (const e of emojis) {
    if (e.name.startsWith(q)) starts.push(e)
    else if (e.name.includes(q)) contains.push(e)
  }
  const byName = (a: CustomEmoji, b: CustomEmoji) => a.name.localeCompare(b.name)
  return [...starts.sort(byName), ...contains.sort(byName)].slice(0, limit)
}

/** Lookup by name for encodeCustomEmojis. */
export function emojiByName(emojis: Record<string, CustomEmoji>): (name: string) => CustomEmoji | undefined {
  const map = new Map(Object.values(emojis).map((e) => [e.name, e]))
  return (name) => map.get(name)
}

/** "<:name:id>" → ":name:" for editing; the current name is used when known. */
export function decodeCustomEmojis(text: string, byId: (id: string) => CustomEmoji | undefined): string {
  return splitCode(text)
    .map((p) =>
      p.code
        ? p.text
        : p.text.replace(/<:([a-z0-9_]{2,32}):([0-9a-fA-F-]{36})>/g, (_all, name: string, id: string) => `:${byId(id.toLowerCase())?.name ?? name}:`),
    )
    .join('')
}

/** ":name:" → "<:name:id>" for known emojis, outside of code. */
export function encodeCustomEmojis(text: string, byName: (name: string) => CustomEmoji | undefined): string {
  return splitCode(text)
    .map((p) =>
      p.code
        ? p.text
        : p.text.replace(/(?<![\w<]):([A-Za-z0-9_]{2,32}):/g, (all, name: string) => {
            const e = byName(name.toLowerCase())
            return e ? emojiMarkup(e) : all
          }),
    )
    .join('')
}

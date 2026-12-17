// Emoji data for the picker and the ":name" autocomplete. The Unicode emoji
// list with localized names and keywords comes from emojibase-data and is
// loaded on first use (one chunk per language).

/** Newer emojis are left out: most systems cannot draw them yet. */
export const MAX_EMOJI_VERSION = 15.1

export const SKIN_TONES = 5

export interface EmojiEntry {
  emoji: string
  label: string
  group: string
  /** Variants for skin tones 1-5 (light to dark), if the emoji has them. */
  skins?: string[]
  /** Lower-case label, its words and the keywords, for searching. */
  terms: string[]
  /** The same without accents and umlauts. */
  plain: string[]
  order: number
}

export interface EmojiGroup {
  key: string
  name: string
  emojis: EmojiEntry[]
}

export interface EmojiData {
  groups: EmojiGroup[]
  /** Any variant (with or without skin tone) to its entry. */
  byEmoji: Map<string, EmojiEntry>
  all: EmojiEntry[]
}

/** The fields of emojibase-data's data.json that are used here. */
export interface RawEmoji {
  label: string
  emoji: string
  tags?: string[]
  group?: number
  order?: number
  version: number
  skins?: { emoji: string; tone?: number | number[]; version: number }[]
}

export interface RawMessages {
  groups: { key: string; message: string; order: number }[]
}

/** Lower case without accents, so "lacheln" also finds "lächeln". */
export function plainTerm(s: string): string {
  return s
    .toLowerCase()
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
}

export function buildEmojiData(raw: RawEmoji[], messages: RawMessages, maxVersion = MAX_EMOJI_VERSION): EmojiData {
  const groupKeys = new Map(messages.groups.map((g) => [g.order, g]))
  const groups = new Map<string, EmojiGroup>()
  for (const g of [...messages.groups].sort((a, b) => a.order - b.order)) {
    if (g.key !== 'component') groups.set(g.key, { key: g.key, name: g.message, emojis: [] })
  }
  const byEmoji = new Map<string, EmojiEntry>()
  const all: EmojiEntry[] = []
  for (const e of [...raw].sort((a, b) => (a.order ?? 0) - (b.order ?? 0))) {
    const group = e.group === undefined ? undefined : groups.get(groupKeys.get(e.group)?.key ?? '')
    if (!group || e.version > maxVersion) continue
    let skins: string[] | undefined
    if (e.skins) {
      const tones: string[] = []
      for (let tone = 1; tone <= SKIN_TONES; tone++) {
        const s = e.skins.find((v) => v.tone === tone && v.version <= maxVersion)
        if (s) tones.push(s.emoji)
      }
      if (tones.length === SKIN_TONES) skins = tones
    }
    const label = e.label.toLowerCase()
    const terms = [label, ...label.split(/[\s:,]+/), ...(e.tags ?? []).map((t) => t.toLowerCase())]
    const entry: EmojiEntry = {
      emoji: e.emoji,
      label: e.label,
      group: group.key,
      skins,
      terms,
      plain: terms.map(plainTerm),
      order: e.order ?? 0,
    }
    group.emojis.push(entry)
    all.push(entry)
    byEmoji.set(e.emoji, entry)
    // Reactions may come without the emoji presentation selector.
    byEmoji.set(e.emoji.replace(/\uFE0F/g, ''), entry)
    for (const s of skins ?? []) byEmoji.set(s, entry)
  }
  return {
    groups: [...groups.values()].filter((g) => g.emojis.length > 0),
    byEmoji,
    all,
  }
}

/** The variant of an emoji for a skin tone (0 = default yellow). */
export function withTone(e: EmojiEntry, tone: number): string {
  return tone > 0 && e.skins ? e.skins[tone - 1] : e.emoji
}

function score(terms: string[], q: string): number {
  const [label, ...rest] = terms
  if (label === q) return 0
  if (label.startsWith(q)) return 1
  if (rest.includes(q)) return 2
  if (rest.some((t) => t.startsWith(q))) return 3
  if (q.length >= 3 && (label.includes(q) || rest.some((t) => t.includes(q)))) return 4
  return -1
}

/**
 * Finds emojis by name or keyword: exact names first, then names and
 * keywords that start with the query, then other matches. Matches that only
 * work without accents and umlauts ("lach" in "lächeln") come last.
 */
export function searchEmojis(data: EmojiData, query: string, limit = 150): EmojiEntry[] {
  const q = query.trim().toLowerCase()
  if (!q) return []
  const plain = plainTerm(q)
  const scored: { e: EmojiEntry; score: number }[] = []
  for (const e of data.all) {
    let s = score(e.terms, q)
    if (s < 0) {
      s = score(e.plain, plain)
      if (s >= 0) s += 5
    }
    if (s >= 0) scored.push({ e, score: s })
  }
  scored.sort((a, b) => a.score - b.score || a.e.order - b.e.order)
  return scored.slice(0, limit).map((s) => s.e)
}

const cache = new Map<string, Promise<EmojiData>>()

/** Loads the emoji list in the given language (German or English). */
export function loadEmojiData(language: string): Promise<EmojiData> {
  const lang = language.startsWith('de') ? 'de' : 'en'
  let p = cache.get(lang)
  if (!p) {
    const files =
      lang === 'de'
        ? Promise.all([import('emojibase-data/de/data.json'), import('emojibase-data/de/messages.json')])
        : Promise.all([import('emojibase-data/en/data.json'), import('emojibase-data/en/messages.json')])
    p = files.then(([data, messages]) => buildEmojiData(data.default as RawEmoji[], messages.default as RawMessages))
    p.catch(() => cache.delete(lang))
    cache.set(lang, p)
  }
  return p
}

/** The ":name" typed right before the caret, for the emoji autocomplete. */
export function emojiQuery(text: string, caret: number): { start: number; query: string } | null {
  const m = /(?:^|[\s(]):([\p{L}\p{N}_+-]{2,32})$/u.exec(text.slice(0, caret))
  return m ? { start: caret - m[1].length - 1, query: m[1] } : null
}

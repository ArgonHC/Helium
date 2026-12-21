// A small, safe Markdown dialect for chat messages and release notes.
//
// The parser turns text into a tree of plain objects; components/Markdown.tsx
// renders the tree as React elements. No HTML is ever produced or parsed, and
// links are limited to http(s) and mailto URLs.
//
// Blocks: paragraphs (single line breaks are kept), headings (#, ##, ###),
// fenced code blocks (```lang), block quotes (>), bullet lists (-, *, +) and
// ordered lists (1. or 1)), nested by indentation.
// Inline: `code`, **bold**, *italic* / _italic_, __underline__, ~~strike~~,
// ||spoiler||, [text](url), bare URLs, <url> (no preview), <@user-id> and
// <@&role-id> mentions, <:name:emoji-id> custom emojis, @everyone and
// backslash escapes.

export type Inline =
  | { type: 'text'; text: string }
  | { type: 'code'; text: string }
  | { type: 'strong' | 'em' | 'u' | 'del' | 'spoiler'; children: Inline[] }
  | { type: 'link'; href: string; children: Inline[] }
  | { type: 'mention'; userId: string }
  | { type: 'role'; roleId: string }
  | { type: 'emoji'; id: string; name: string }
  | { type: 'everyone' }
  | { type: 'br' }

export type Block =
  | { type: 'paragraph'; children: Inline[] }
  | { type: 'heading'; level: 1 | 2 | 3; children: Inline[] }
  | { type: 'code'; lang: string | null; text: string }
  | { type: 'quote'; children: Block[] }
  | { type: 'list'; ordered: boolean; start: number; items: Block[][] }

const MAX_DEPTH = 6

const FENCE = /^ {0,3}(`{3,}|~{3,})\s*([\w+#.-]{0,32})\s*$/
const HEADING = /^ {0,3}(#{1,3})\s+(.+?)\s*#*\s*$/
const QUOTE = /^ {0,3}>(?:[ \t](.*))?$/
const LIST_ITEM = /^( {0,12})([-*+]|\d{1,9}[.)])\s+(.*)$/

/** Parses a document into blocks. */
export function parseMarkdown(source: string): Block[] {
  const text = source.replace(/\r\n?/g, '\n')
  return parseBlocks(text.split('\n'), 0)
}

function isBlockStart(line: string): boolean {
  return FENCE.test(line) || HEADING.test(line) || QUOTE.test(line) || LIST_ITEM.test(line)
}

function parseBlocks(lines: string[], depth: number): Block[] {
  const blocks: Block[] = []
  let i = 0
  while (i < lines.length) {
    const line = lines[i]
    if (line.trim() === '') {
      i++
      continue
    }

    const fence = FENCE.exec(line)
    if (fence) {
      const marker = fence[1]
      const body: string[] = []
      i++
      while (i < lines.length && !(lines[i].trim().startsWith(marker[0].repeat(marker.length)) && lines[i].trim().replace(/[`~]/g, '') === '')) {
        body.push(lines[i])
        i++
      }
      i++ // closing fence (or end of input)
      blocks.push({ type: 'code', lang: fence[2] || null, text: body.join('\n') })
      continue
    }

    if (depth < MAX_DEPTH) {
      const heading = HEADING.exec(line)
      if (heading) {
        blocks.push({ type: 'heading', level: heading[1].length as 1 | 2 | 3, children: parseInline(heading[2]) })
        i++
        continue
      }

      if (QUOTE.test(line)) {
        const body: string[] = []
        while (i < lines.length) {
          const m = QUOTE.exec(lines[i])
          if (!m) break
          body.push(m[1] ?? '')
          i++
        }
        blocks.push({ type: 'quote', children: parseBlocks(body, depth + 1) })
        continue
      }

      const item = LIST_ITEM.exec(line)
      if (item) {
        const [list, next] = parseList(lines, i, depth)
        blocks.push(list)
        i = next
        continue
      }
    }

    // Paragraph: consecutive lines until a blank line or another block.
    const body: string[] = [line]
    i++
    while (i < lines.length && lines[i].trim() !== '' && !isBlockStart(lines[i])) {
      body.push(lines[i])
      i++
    }
    blocks.push({ type: 'paragraph', children: parseInline(body.join('\n')) })
  }
  return blocks
}

function parseList(lines: string[], start: number, depth: number): [Block, number] {
  const first = LIST_ITEM.exec(lines[start]) as RegExpExecArray
  const indent = first[1].length
  const ordered = /\d/.test(first[2])
  const items: Block[][] = []
  let i = start
  while (i < lines.length) {
    const m = LIST_ITEM.exec(lines[i])
    if (!m || m[1].length !== indent || /\d/.test(m[2]) !== ordered) break
    const body: string[] = [m[3]]
    i++
    // Continuation lines: indented deeper than the marker (nested lists) or
    // plain text lines directly following the item.
    while (i < lines.length) {
      const l = lines[i]
      if (l.trim() === '') break
      const lead = l.length - l.trimStart().length
      if (lead > indent) {
        body.push(l.slice(Math.min(lead, indent + 2)))
        i++
        continue
      }
      if (isBlockStart(l)) break
      body.push(l)
      i++
    }
    items.push(parseBlocks(body, depth + 1))
  }
  const startNumber = ordered ? Math.min(999_999_999, parseInt(first[2], 10)) : 1
  return [{ type: 'list', ordered, start: startNumber, items }, i]
}

// ---------------------------------------------------------------------------
// Inline parsing
// ---------------------------------------------------------------------------

const ESCAPABLE = /[\\`*_{}[\]()#+\-.!|~<>@]/
const MENTION = /^<@([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})>/
const ROLE_MENTION = /^<@&([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})>/
const CUSTOM_EMOJI = /^<:([a-z0-9_]{2,32}):([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})>/
const ANGLE_URL = /^<(https?:\/\/[^\s<>]+)>/
const BARE_URL = /^https?:\/\/[^\s<]+/
const EVERYONE = /^@everyone\b/

const DELIMITERS: { marker: string; type: 'strong' | 'em' | 'u' | 'del' | 'spoiler' }[] = [
  { marker: '**', type: 'strong' },
  { marker: '__', type: 'u' },
  { marker: '~~', type: 'del' },
  { marker: '||', type: 'spoiler' },
  { marker: '*', type: 'em' },
  { marker: '_', type: 'em' },
]

/** Only these URL schemes become links. */
export function safeUrl(raw: string): string | null {
  const url = raw.trim()
  if (!/^(https?:\/\/|mailto:)/i.test(url)) return null
  try {
    const parsed = new URL(url)
    if (!['http:', 'https:', 'mailto:'].includes(parsed.protocol)) return null
    return parsed.href
  } catch {
    return null
  }
}

/** Trailing punctuation is usually not part of a bare URL. */
function trimUrl(url: string): string {
  let end = url.length
  while (end > 0) {
    const ch = url[end - 1]
    if ('.,:;!?\'"'.includes(ch)) {
      end--
      continue
    }
    if (ch === ')') {
      const opens = url.slice(0, end).split('(').length - 1
      const closes = url.slice(0, end).split(')').length - 1
      if (closes > opens) {
        end--
        continue
      }
    }
    break
  }
  return url.slice(0, end)
}

function isWordChar(ch: string | undefined): boolean {
  return ch !== undefined && /[\p{L}\p{N}]/u.test(ch)
}

/** Length of a code span starting at `i` (backticks included), or 0. */
function codeSpanLength(src: string, i: number): number {
  let n = 0
  while (src[i + n] === '`') n++
  const fence = '`'.repeat(n)
  let j = src.indexOf(fence, i + n)
  while (j >= 0) {
    // The closing run must have exactly n backticks.
    let k = j + n
    if (src[k] !== '`' && src[j - 1] !== '`') return k - i
    while (src[k] === '`') k++
    j = src.indexOf(fence, k)
  }
  return 0
}

class InlineParser {
  /** marker → position from which no closing marker exists. */
  private noClose = new Map<string, number>()
  private readonly src: string

  constructor(src: string) {
    this.src = src
  }

  private findClosing(from: number, end: number, marker: string): number {
    const known = this.noClose.get(marker)
    if (known !== undefined && from >= known) return -1
    const src = this.src
    let i = from
    while (i < end) {
      const ch = src[i]
      if (ch === '\\') {
        i += 2
        continue
      }
      if (ch === '`') {
        const len = codeSpanLength(src, i)
        if (len > 0) {
          i += len
          continue
        }
      }
      if (ch === marker[0]) {
        // Look at the whole run of the marker character: "***" can close
        // "**" (bold) after an inner "*", while "**" never closes "*".
        let run = 0
        while (i + run < end && src[i + run] === ch) run++
        let candidate = -1
        if (run === marker.length) candidate = i
        else if (run > marker.length && !(marker.length === 1 && run === 2)) candidate = i + run - marker.length
        if (candidate > from && !/\s/.test(src[candidate - 1]) && !(ch === '_' && isWordChar(src[i + run]))) return candidate
        i += run
        continue
      }
      i++
    }
    if (end === src.length) this.noClose.set(marker, Math.min(from, known ?? from))
    return -1
  }

  parse(start: number, end: number, depth: number): Inline[] {
    const src = this.src
    const out: Inline[] = []
    let text = ''
    const flush = () => {
      if (text) out.push({ type: 'text', text })
      text = ''
    }
    let i = start
    while (i < end) {
      const ch = src[i]

      if (ch === '\\' && i + 1 < end && ESCAPABLE.test(src[i + 1])) {
        text += src[i + 1]
        i += 2
        continue
      }

      if (ch === '\n') {
        flush()
        out.push({ type: 'br' })
        i++
        continue
      }

      if (ch === '`') {
        const len = codeSpanLength(src, i)
        if (len > 0 && i + len <= end) {
          let n = 0
          while (src[i + n] === '`') n++
          let code = src.slice(i + n, i + len - n)
          if (code.length > 2 && code.startsWith(' ') && code.endsWith(' ')) code = code.slice(1, -1)
          flush()
          out.push({ type: 'code', text: code.replace(/\n/g, ' ') })
          i += len
          continue
        }
        // Unmatched backticks are literal.
        while (src[i] === '`' && i < end) text += src[i++]
        continue
      }

      if (ch === '<') {
        const rest = src.slice(i, end)
        const mention = MENTION.exec(rest)
        if (mention) {
          flush()
          out.push({ type: 'mention', userId: mention[1].toLowerCase() })
          i += mention[0].length
          continue
        }
        const role = ROLE_MENTION.exec(rest)
        if (role) {
          flush()
          out.push({ type: 'role', roleId: role[1].toLowerCase() })
          i += role[0].length
          continue
        }
        const emoji = CUSTOM_EMOJI.exec(rest)
        if (emoji) {
          flush()
          out.push({ type: 'emoji', name: emoji[1], id: emoji[2].toLowerCase() })
          i += emoji[0].length
          continue
        }
        const angle = ANGLE_URL.exec(rest)
        const href = angle ? safeUrl(angle[1]) : null
        if (angle && href) {
          flush()
          out.push({ type: 'link', href, children: [{ type: 'text', text: angle[1] }] })
          i += angle[0].length
          continue
        }
      }

      if (ch === '@' && !isWordChar(src[i - 1])) {
        const m = EVERYONE.exec(src.slice(i, end))
        if (m) {
          flush()
          out.push({ type: 'everyone' })
          i += m[0].length
          continue
        }
      }

      if (ch === '[' && depth < MAX_DEPTH) {
        const link = this.link(i, end, depth)
        if (link) {
          flush()
          out.push(link.node)
          i = link.next
          continue
        }
      }

      if ((ch === 'h' || ch === 'H') && !isWordChar(src[i - 1])) {
        const m = BARE_URL.exec(src.slice(i, end))
        if (m) {
          const url = trimUrl(m[0])
          const href = safeUrl(url)
          if (href) {
            flush()
            out.push({ type: 'link', href, children: [{ type: 'text', text: url }] })
            i += url.length
            continue
          }
        }
      }

      if (depth < MAX_DEPTH && '*_~|'.includes(ch)) {
        const span = this.delimited(i, end, depth)
        if (span) {
          flush()
          out.push(span.node)
          i = span.next
          continue
        }
        // Not a valid opener: emit the whole run literally.
        while (src[i] === ch && i < end) text += src[i++]
        continue
      }

      text += ch
      i++
    }
    flush()
    return out
  }

  private delimited(i: number, end: number, depth: number): { node: Inline; next: number } | null {
    const src = this.src
    for (const d of DELIMITERS) {
      if (!src.startsWith(d.marker, i)) continue
      const contentStart = i + d.marker.length
      if (contentStart >= end || /\s/.test(src[contentStart])) continue
      if ((d.marker === '_' || d.marker === '__') && isWordChar(src[i - 1])) continue
      if (d.marker === '*' && src[contentStart] === '*') continue
      const close = this.findClosing(contentStart, end, d.marker)
      if (close < 0 || close === contentStart) continue
      return {
        node: { type: d.type, children: this.parse(contentStart, close, depth + 1) },
        next: close + d.marker.length,
      }
    }
    return null
  }

  private link(i: number, end: number, depth: number): { node: Inline; next: number } | null {
    const src = this.src
    // Find the matching "]" (brackets may nest).
    let level = 0
    let j = i
    for (; j < end; j++) {
      const ch = src[j]
      if (ch === '\\') {
        j++
        continue
      }
      if (ch === '[') level++
      else if (ch === ']') {
        level--
        if (level === 0) break
      } else if (ch === '\n') return null
    }
    if (level !== 0 || src[j + 1] !== '(') return null
    // URL up to the matching ")" (one level of parentheses allowed).
    let k = j + 2
    let parens = 0
    for (; k < end; k++) {
      const ch = src[k]
      if (/\s/.test(ch)) return null
      if (ch === '(') parens++
      else if (ch === ')') {
        if (parens === 0) break
        parens--
      }
    }
    if (k >= end) return null
    const href = safeUrl(src.slice(j + 2, k))
    if (!href || j === i + 1) return null
    return { node: { type: 'link', href, children: this.parse(i + 1, j, depth + 1) }, next: k + 1 }
  }
}

export function parseInline(source: string): Inline[] {
  return new InlineParser(source).parse(0, source.length, 0)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

type Names = { user: (userId: string) => string; role: (roleId: string) => string }

function inlineText(nodes: Inline[], name: Names): string {
  let out = ''
  for (const n of nodes) {
    switch (n.type) {
      case 'text':
      case 'code':
        out += n.text
        break
      case 'br':
        out += ' '
        break
      case 'mention':
        out += `@${name.user(n.userId)}`
        break
      case 'role':
        out += `@${name.role(n.roleId)}`
        break
      case 'everyone':
        out += '@everyone'
        break
      case 'emoji':
        out += `:${n.name}:`
        break
      case 'spoiler':
        out += '▒▒▒'
        break
      default:
        out += inlineText(n.children, name)
    }
  }
  return out
}

function blockText(blocks: Block[], name: Names): string[] {
  const out: string[] = []
  for (const b of blocks) {
    switch (b.type) {
      case 'paragraph':
      case 'heading':
        out.push(inlineText(b.children, name))
        break
      case 'code':
        out.push(b.text)
        break
      case 'quote':
        out.push(...blockText(b.children, name))
        break
      case 'list':
        for (const item of b.items) out.push(...blockText(item, name))
        break
    }
  }
  return out
}

/** Plain text of a message (reply previews, notifications). */
export function markdownToText(source: string, name: (userId: string) => string = (id) => id, role: (roleId: string) => string = (id) => id): string {
  return blockText(parseMarkdown(source), { user: name, role }).join(' ').replace(/\s+/g, ' ').trim()
}

/** The mention token for a user. */
export function mentionToken(userId: string): string {
  return `<@${userId}>`
}

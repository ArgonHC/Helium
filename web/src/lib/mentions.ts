// Mentions are stored as <@user-id>. The composer shows "@username" while
// typing; these helpers convert between both forms outside of code.

const USERNAME = /^[A-Za-z0-9._-]{3,32}$/

/** Splits text into code (``` blocks and `spans`) and other parts. */
export function splitCode(text: string): { code: boolean; text: string }[] {
  const parts: { code: boolean; text: string }[] = []
  const re = /```[\s\S]*?(?:```|$)|`[^`\n]*`/g
  let last = 0
  for (const m of text.matchAll(re)) {
    const idx = m.index ?? 0
    if (idx > last) parts.push({ code: false, text: text.slice(last, idx) })
    parts.push({ code: true, text: m[0] })
    last = idx + m[0].length
  }
  if (last < text.length) parts.push({ code: false, text: text.slice(last) })
  return parts
}

/** "@alice" → "<@id>" for known user names (case-insensitive). */
export function encodeMentions(text: string, idByUsername: (username: string) => string | undefined): string {
  return splitCode(text)
    .map((p) =>
      p.code
        ? p.text
        : p.text.replace(/(^|[^\w<@])@([A-Za-z0-9._-]{3,32})/g, (all, before: string, name: string) => {
            // A trailing dot or dash usually ends the sentence, not the name.
            const trimmed = name.replace(/[.-]+$/, '')
            const id = USERNAME.test(trimmed) ? idByUsername(trimmed.toLowerCase()) : undefined
            return id ? `${before}<@${id}>${name.slice(trimmed.length)}` : all
          }),
    )
    .join('')
}

/** "<@id>" → "@username" for editing. Unknown ids stay as they are. */
export function decodeMentions(text: string, usernameById: (id: string) => string | undefined): string {
  return splitCode(text)
    .map((p) =>
      p.code
        ? p.text
        : p.text.replace(/<@([0-9a-fA-F-]{36})>/g, (all, id: string) => {
            const name = usernameById(id.toLowerCase())
            return name ? `@${name}` : all
          }),
    )
    .join('')
}

/** The "@query" being typed right before the caret, if any. */
export function mentionQuery(text: string, caret: number): { start: number; query: string } | null {
  const before = text.slice(0, caret)
  const m = /(^|\s)@([\p{L}\p{N}._-]{0,32})$/u.exec(before)
  if (!m) return null
  return { start: before.length - m[2].length - 1, query: m[2] }
}

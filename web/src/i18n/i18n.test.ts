import { describe, expect, it } from 'vitest'
import de from './de'
import en from './en'

type Tree = { [key: string]: string | Tree }

function flatten(tree: Tree, prefix = ''): Map<string, string> {
  const out = new Map<string, string>()
  for (const [key, value] of Object.entries(tree)) {
    const path = prefix ? `${prefix}.${key}` : key
    if (typeof value === 'string') out.set(path, value)
    else for (const [k, v] of flatten(value, path)) out.set(k, v)
  }
  return out
}

function placeholders(text: string): string[] {
  return [...text.matchAll(/\{\{\s*([\w.]+)\s*\}\}/g)].map((m) => m[1]).sort()
}

const enKeys = flatten(en as unknown as Tree)
const deKeys = flatten(de as unknown as Tree)

const sources = import.meta.glob<string>(['../**/*.{ts,tsx}', '!../**/*.test.{ts,tsx}', '!../i18n/*.ts'], {
  query: '?raw',
  import: 'default',
  eager: true,
})

describe('translations', () => {
  it('have the same keys in every language', () => {
    expect([...deKeys.keys()].sort()).toEqual([...enKeys.keys()].sort())
  })

  it('have no empty texts and the same placeholders', () => {
    for (const [key, text] of enKeys) {
      expect(text.trim(), key).not.toBe('')
      const other = deKeys.get(key) ?? ''
      expect(other.trim(), `de:${key}`).not.toBe('')
      expect(placeholders(other), `placeholders of ${key}`).toEqual(placeholders(text))
    }
  })

  it('define both plural forms', () => {
    for (const key of enKeys.keys()) {
      if (key.endsWith('_one')) expect(enKeys.has(key.replace(/_one$/, '_other')), key).toBe(true)
      if (key.endsWith('_other')) expect(enKeys.has(key.replace(/_other$/, '_one')), key).toBe(true)
    }
  })

  it('cover every key used in the source code', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(20)
    const missing: string[] = []
    const literal = /\b(?:t|toast|i18n\.t)\(\s*'([A-Za-z0-9_.]+)'/g
    const template = /\bt\(\s*`([A-Za-z0-9_.]+)\.\$\{/g
    for (const [file, code] of Object.entries(sources)) {
      for (const [, key] of code.matchAll(literal)) {
        if (!enKeys.has(key) && !(enKeys.has(`${key}_one`) && enKeys.has(`${key}_other`))) missing.push(`${file}: ${key}`)
      }
      for (const [, prefix] of code.matchAll(template)) {
        if (![...enKeys.keys()].some((k) => k.startsWith(`${prefix}.`))) missing.push(`${file}: ${prefix}.*`)
      }
    }
    expect(missing).toEqual([])
  })
})

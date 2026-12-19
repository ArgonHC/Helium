// Emoji picker popover: search in the UI language, categories, the server's
// custom emojis, recently used emojis and skin tones. Used by the composer and
// for message reactions. Custom emojis are picked as "c:<id>".

import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type MouseEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Icon } from '../../components/icons'
import { Spinner } from '../../components/ui'
import type { CustomEmoji } from '../../api/types'
import { useRealtime } from '../../stores/realtime'
import { customToken, knownTokens, searchCustom } from './custom'
import { searchEmojis, SKIN_TONES, withTone, type EmojiData } from './data'
import { CustomEmojiImage } from './EmojiGlyph'
import { DEFAULT_RECENT, useEmojiData, useEmojiPrefs } from './store'

const COLUMNS = 8
const CELL = 40
const WIDTH = COLUMNS * CELL + 24
const HEIGHT = 420
const TONE_SAMPLE = '✋'

export interface EmojiPickerProps {
  /** The button that opened the picker; the popover is placed next to it. */
  anchor: HTMLElement
  label: string
  /** keepOpen is true when Shift was held (pick several emojis). */
  onSelect: (emoji: string, keepOpen: boolean) => void
  onClose: () => void
  /** Offer the server's custom emojis (default true). */
  allowCustom?: boolean
}

const NO_CUSTOM: Record<string, CustomEmoji> = {}

interface Item {
  emoji: string
  label: string
  /** Set for custom server emojis. */
  custom?: CustomEmoji
}

interface Section {
  key: string
  name: string
  items: Item[]
}

function customItem(e: CustomEmoji): Item {
  return { emoji: customToken(e.id), label: `:${e.name}:`, custom: e }
}

function sectionsFor(data: EmojiData, recent: string[], tone: number, custom: Record<string, CustomEmoji>, names: { recent: string; server: string }): Section[] {
  const recentItems = knownTokens(recent.length > 0 ? recent : DEFAULT_RECENT, custom).map((emoji) => {
    const e = emoji.startsWith('c:') ? custom[emoji.slice(2)] : undefined
    return e ? customItem(e) : { emoji, label: data.byEmoji.get(emoji)?.label ?? emoji }
  })
  const serverItems = Object.values(custom)
    .sort((a, b) => a.name.localeCompare(b.name))
    .map(customItem)
  return [
    { key: 'recent', name: names.recent, items: recentItems },
    ...(serverItems.length > 0 ? [{ key: 'server', name: names.server, items: serverItems }] : []),
    ...data.groups.map((g) => ({
      key: g.key,
      name: g.name,
      items: g.emojis.map((e) => ({
        emoji: withTone(e, tone),
        label: e.label,
      })),
    })),
  ]
}

export function EmojiPicker({ anchor, label, onSelect, onClose, allowCustom = true }: EmojiPickerProps) {
  const { t, i18n } = useTranslation()
  const ref = useRef<HTMLDivElement>(null)
  const bodyRef = useRef<HTMLDivElement>(null)
  const searchRef = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [preview, setPreview] = useState<Item | null>(null)
  const [toneOpen, setToneOpen] = useState(false)
  const [activeSection, setActiveSection] = useState('recent')
  const tone = useEmojiPrefs((s) => s.tone)
  const recent = useEmojiPrefs((s) => s.recent)
  const serverEmojis = useRealtime((s) => s.emojis)
  const custom = allowCustom ? serverEmojis : NO_CUSTOM
  const { data, error } = useEmojiData(i18n.language)
  const closeRef = useRef(onClose)
  useEffect(() => {
    closeRef.current = onClose
  }, [onClose])

  const sections = useMemo(
    () => (data ? sectionsFor(data, recent, tone, custom, { recent: t('emoji.recent'), server: t('emoji.server') }) : []),
    [data, recent, tone, custom, t],
  )
  const sample = data?.byEmoji.get(TONE_SAMPLE)
  const sampleFor = (i: number) => (sample ? withTone(sample, i) : TONE_SAMPLE)
  const results = useMemo<Item[] | null>(
    () =>
      data && query.trim()
        ? [
            ...searchCustom(Object.values(custom), query, 24).map(customItem),
            ...searchEmojis(data, query).map((e) => ({
              emoji: withTone(e, tone),
              label: e.label,
            })),
          ]
        : null,
    [data, query, tone, custom],
  )

  // Place the popover above or below its button, inside the viewport.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const rect = anchor.getBoundingClientRect()
    const vw = window.innerWidth
    const vh = window.innerHeight
    const w = Math.min(WIDTH, vw - 16)
    const h = Math.min(HEIGHT, vh - 16)
    let y = rect.top - h - 6
    if (y < 8) y = Math.min(rect.bottom + 6, vh - h - 8)
    const x = Math.min(Math.max(8, rect.right - w), vw - w - 8)
    el.style.width = `${w}px`
    el.style.height = `${h}px`
    el.style.left = `${Math.round(x)}px`
    el.style.top = `${Math.round(Math.max(8, y))}px`
    el.style.visibility = 'visible'
  }, [anchor])

  useEffect(() => {
    searchRef.current?.focus()
    const el = ref.current
    const onPointer = (e: PointerEvent) => {
      const target = e.target as Node
      if (el?.contains(target) || anchor.contains(target)) return
      closeRef.current()
    }
    const onResize = () => closeRef.current()
    document.addEventListener('pointerdown', onPointer, true)
    window.addEventListener('resize', onResize)
    return () => {
      document.removeEventListener('pointerdown', onPointer, true)
      window.removeEventListener('resize', onResize)
      if (el?.contains(document.activeElement) || document.activeElement === document.body) {
        if (anchor.isConnected) anchor.focus()
      }
    }
  }, [anchor])

  const pick = (item: Item, e: MouseEvent | KeyboardEvent) => {
    useEmojiPrefs.getState().used(item.emoji)
    onSelect(item.emoji, e.shiftKey)
  }

  const buttons = () => [...(bodyRef.current?.querySelectorAll<HTMLButtonElement>('button[data-emoji]') ?? [])]

  const onRootKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      if (toneOpen) setToneOpen(false)
      else onClose()
    }
  }

  const onSearchKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      buttons()[0]?.focus()
    } else if (e.key === 'Enter') {
      e.preventDefault()
      const first = results ? results[0] : undefined
      if (first) pick(first, e)
    }
  }

  // Arrow keys move through the grid; up from the first row returns to the search.
  const onGridKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const list = buttons()
    const idx = list.indexOf(document.activeElement as HTMLButtonElement)
    if (idx < 0) return
    const steps: Record<string, number> = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: COLUMNS, ArrowUp: -COLUMNS }
    const step = steps[e.key]
    if (step === undefined) return
    const next = e.key === 'ArrowUp' ? idx + step : Math.min(Math.max(0, idx + step), list.length - 1)
    e.preventDefault()
    if (next < 0) searchRef.current?.focus()
    else list[next].focus()
  }

  const onScroll = () => {
    const body = bodyRef.current
    if (!body || results) return
    let current = 'recent'
    for (const section of body.querySelectorAll<HTMLElement>('section[data-section]')) {
      if (section.offsetTop <= body.scrollTop + 8) current = section.dataset.section ?? current
    }
    setActiveSection(current)
  }

  const jump = (key: string) => {
    setQuery('')
    requestAnimationFrame(() => {
      const body = bodyRef.current
      const section = body?.querySelector<HTMLElement>(`section[data-section="${key}"]`)
      if (body && section) body.scrollTop = section.offsetTop
      setActiveSection(key)
    })
  }

  const grid = (items: Item[]) => (
    <div className="grid grid-cols-8">
      {items.map((item) => (
        <button
          key={item.emoji}
          type="button"
          data-emoji={item.emoji}
          aria-label={item.label}
          title={item.label}
          onClick={(e) => pick(item, e)}
          onMouseEnter={() => setPreview(item)}
          onFocus={() => setPreview(item)}
          className="flex h-10 w-10 items-center justify-center rounded-md font-emoji text-2xl leading-none hover:bg-surface-3 focus:bg-surface-3 focus:outline-none"
        >
          {item.custom ? <CustomEmojiImage emoji={item.custom} /> : item.emoji}
        </button>
      ))}
    </div>
  )

  return (
    <div
      ref={ref}
      role="dialog"
      aria-label={label}
      onKeyDown={onRootKeyDown}
      style={{ position: 'fixed', left: 0, top: 0, visibility: 'hidden' }}
      className="z-50 flex flex-col overflow-hidden rounded-lg border border-border bg-surface-2 shadow-xl"
    >
      <div className="flex items-center gap-2 border-b border-border p-2">
        <label className="flex min-w-0 flex-1 items-center gap-2 rounded-md border border-border bg-surface px-2 focus-within:border-accent">
          <Icon name="search" size={14} className="shrink-0 text-faint" />
          <span className="sr-only">{t('emoji.search')}</span>
          <input
            ref={searchRef}
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={onSearchKeyDown}
            placeholder={t('emoji.search')}
            autoComplete="off"
            spellCheck={false}
            className="min-w-0 flex-1 bg-transparent py-1.5 text-sm placeholder:text-faint focus:outline-none"
          />
        </label>
        <div className="relative">
          <button
            type="button"
            aria-label={t('emoji.skinTone')}
            aria-expanded={toneOpen}
            title={t('emoji.skinTone')}
            onClick={() => setToneOpen((v) => !v)}
            className="flex h-8 w-8 items-center justify-center rounded-md font-emoji text-xl hover:bg-surface-3"
          >
            {sampleFor(tone)}
          </button>
          {toneOpen && (
            <div
              role="radiogroup"
              aria-label={t('emoji.skinTone')}
              className="absolute top-full right-0 z-10 mt-1 flex rounded-md border border-border bg-surface-2 p-1 shadow-lg"
            >
              {Array.from({ length: SKIN_TONES + 1 }, (_, i) => (
                <button
                  key={i}
                  type="button"
                  role="radio"
                  aria-checked={tone === i}
                  aria-label={t(`emoji.tones.${i}`)}
                  title={t(`emoji.tones.${i}`)}
                  onClick={() => {
                    useEmojiPrefs.getState().setTone(i)
                    setToneOpen(false)
                  }}
                  className={`flex h-8 w-8 items-center justify-center rounded-md font-emoji text-xl hover:bg-surface-3 ${tone === i ? 'bg-surface-3' : ''}`}
                >
                  {sampleFor(i)}
                </button>
              ))}
            </div>
          )}
        </div>
      </div>
      {data && (
        <nav aria-label={t('emoji.categories')} className="flex justify-between border-b border-border px-1 py-1">
          {sections.map((s) => (
            <button
              key={s.key}
              type="button"
              title={s.name}
              aria-label={s.name}
              aria-current={!results && activeSection === s.key ? 'true' : undefined}
              onClick={() => jump(s.key)}
              className={`flex h-7 w-7 items-center justify-center rounded-md font-emoji text-base hover:bg-surface-3 ${!results && activeSection === s.key ? 'bg-surface-3' : 'opacity-70'}`}
            >
              {s.key === 'recent' ? <Icon name="clock" size={15} /> : s.key === 'server' ? <Icon name="star" size={15} /> : s.items[0]?.emoji}
            </button>
          ))}
        </nav>
      )}
      <div ref={bodyRef} onScroll={onScroll} onKeyDown={onGridKeyDown} className="relative min-h-0 flex-1 overflow-y-auto px-3 py-2">
        {error ? (
          <p className="p-4 text-center text-sm text-muted">{t('emoji.loadFailed')}</p>
        ) : !data ? (
          <div className="flex h-full items-center justify-center">
            <Spinner label={t('app.loading')} />
          </div>
        ) : results ? (
          results.length > 0 ? (
            grid(results)
          ) : (
            <p className="p-4 text-center text-sm text-muted">{t('emoji.noResults')}</p>
          )
        ) : (
          sections.map((s) => (
            <section
              key={s.key}
              data-section={s.key}
              aria-label={s.name}
              style={{
                contentVisibility: 'auto',
                containIntrinsicSize: `auto ${Math.ceil(s.items.length / COLUMNS) * CELL + 28}px`,
              }}
            >
              <h3 className="sticky top-0 z-[1] -mx-1 bg-surface-2 px-1 py-1 text-xs font-semibold text-muted">{s.name}</h3>
              {grid(s.items)}
            </section>
          ))
        )}
      </div>
      <div className="flex h-12 shrink-0 items-center gap-2 border-t border-border px-3">
        {preview ? (
          <>
            <span className="font-emoji text-2xl leading-none">{preview.custom ? <CustomEmojiImage emoji={preview.custom} /> : preview.emoji}</span>
            <span className="truncate text-sm">{preview.label}</span>
          </>
        ) : (
          <span className="text-xs text-faint">{t('emoji.shiftHint')}</span>
        )}
      </div>
    </div>
  )
}

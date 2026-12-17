// Emoji choices of this device: skin tone and recently used emojis.

import { create } from 'zustand'
import { useEffect, useState } from 'react'
import { loadEmojiData, SKIN_TONES, type EmojiData } from './data'

const STORAGE_KEY = 'helium.emoji'
export const MAX_RECENT = 32
/** Shown before the user has picked any emoji. */
export const DEFAULT_RECENT = ['👍', '❤️', '😂', '😮', '😢', '🎉', '🔥', '👀']

interface Persisted {
  tone: number
  recent: string[]
}

function load(): Persisted {
  try {
    const raw = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null') as Partial<Persisted> | null
    const tone = typeof raw?.tone === 'number' && raw.tone >= 0 && raw.tone <= SKIN_TONES ? Math.round(raw.tone) : 0
    const recent = Array.isArray(raw?.recent) ? raw.recent.filter((e): e is string => typeof e === 'string' && e.length <= 64).slice(0, MAX_RECENT) : []
    return { tone, recent }
  } catch {
    return { tone: 0, recent: [] }
  }
}

function save(p: Persisted): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(p))
  } catch {
    // Storage disabled: choices last for this tab only.
  }
}

/** Moves an emoji to the front of the recently used list. */
export function pushRecent(recent: string[], emoji: string): string[] {
  return [emoji, ...recent.filter((e) => e !== emoji)].slice(0, MAX_RECENT)
}

interface EmojiState extends Persisted {
  setTone: (tone: number) => void
  /** Remembers an emoji as recently used. */
  used: (emoji: string) => void
}

export const useEmojiPrefs = create<EmojiState>((set, get) => ({
  ...load(),
  setTone(tone) {
    set({ tone })
    save({ tone, recent: get().recent })
  },
  used(emoji) {
    const recent = pushRecent(get().recent, emoji)
    set({ recent })
    save({ tone: get().tone, recent })
  },
}))

/** The emoji list in the UI language, loaded when `enabled` turns true. */
export function useEmojiData(language: string, enabled = true): { data: EmojiData | null; error: boolean } {
  const [state, setState] = useState<{
    lang: string
    data: EmojiData | null
    error: boolean
  }>({ lang: '', data: null, error: false })
  useEffect(() => {
    if (!enabled) return
    let cancelled = false
    loadEmojiData(language).then(
      (data) => !cancelled && setState({ lang: language, data, error: false }),
      () => !cancelled && setState({ lang: language, data: null, error: true }),
    )
    return () => {
      cancelled = true
    }
  }, [language, enabled])
  return state.lang === language ? { data: state.data, error: state.error } : { data: null, error: false }
}

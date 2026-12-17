// Global keyboard shortcuts: definitions for the overview dialog, key
// matching and the order in which channels are stepped through. Pure, so
// the rules are unit tested; useShortcuts.ts wires them to the app.

export type ShortcutId = 'switcher' | 'prevChannel' | 'nextChannel' | 'prevUnread' | 'nextUnread' | 'toggleMute' | 'toggleDeaf' | 'shortcuts'

/** Key names; `mod` is Ctrl, or ⌘ on Apple devices. */
export type KeyName = 'mod' | 'alt' | 'shift' | 'up' | 'down' | 'K' | 'M' | 'D' | '/'

export const SHORTCUTS: { id: ShortcutId; keys: KeyName[] }[] = [
  { id: 'switcher', keys: ['mod', 'K'] },
  { id: 'prevChannel', keys: ['alt', 'up'] },
  { id: 'nextChannel', keys: ['alt', 'down'] },
  { id: 'prevUnread', keys: ['alt', 'shift', 'up'] },
  { id: 'nextUnread', keys: ['alt', 'shift', 'down'] },
  { id: 'toggleMute', keys: ['mod', 'shift', 'M'] },
  { id: 'toggleDeaf', keys: ['mod', 'shift', 'D'] },
  { id: 'shortcuts', keys: ['mod', '/'] },
]

export interface KeyInput {
  key: string
  ctrlKey: boolean
  metaKey: boolean
  altKey: boolean
  shiftKey: boolean
}

export function isApple(): boolean {
  return typeof navigator !== 'undefined' && /Mac|iPhone|iPad|iPod/.test(navigator.platform || navigator.userAgent)
}

/** The shortcut a key press triggers, if any. */
export function matchShortcut(e: KeyInput, apple: boolean): ShortcutId | null {
  const mod = apple ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey
  const key = e.key.toLowerCase()
  if (mod && !e.altKey) {
    if (!e.shiftKey && key === 'k') return 'switcher'
    if (e.shiftKey && key === 'm') return 'toggleMute'
    if (e.shiftKey && key === 'd') return 'toggleDeaf'
    // "/" needs Shift on some layouts (German: Shift+7).
    if (key === '/') return 'shortcuts'
    return null
  }
  if (e.altKey && !e.ctrlKey && !e.metaKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
    const down = e.key === 'ArrowDown'
    if (e.shiftKey) return down ? 'nextUnread' : 'prevUnread'
    return down ? 'nextChannel' : 'prevChannel'
  }
  return null
}

/**
 * The next entry after `current` in `order` (step 1) or before it (step -1)
 * that `accept` allows, wrapping around. Without a current entry the search
 * starts at the first (or last) one. Returns null when nothing else matches.
 */
export function findNext(order: string[], current: string | null, step: 1 | -1, accept: (entry: string) => boolean = () => true): string | null {
  const n = order.length
  const start = current === null ? -1 : order.indexOf(current)
  for (let i = 0; i < n; i++) {
    const idx = start === -1 ? (step === 1 ? i : n - 1 - i) : (((start + step * (i + 1)) % n) + n) % n
    const entry = order[idx]
    if (entry !== current && accept(entry)) return entry
  }
  return null
}

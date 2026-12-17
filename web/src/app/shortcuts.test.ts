import { describe, expect, it } from 'vitest'
import { findNext, matchShortcut, type KeyInput } from './shortcuts'

const key = (k: string, mods: Partial<KeyInput> = {}): KeyInput => ({ key: k, ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...mods })

describe('matchShortcut', () => {
  it('uses Ctrl, or Cmd on Apple devices', () => {
    expect(matchShortcut(key('k', { ctrlKey: true }), false)).toBe('switcher')
    expect(matchShortcut(key('k', { metaKey: true }), false)).toBeNull()
    expect(matchShortcut(key('k', { metaKey: true }), true)).toBe('switcher')
    expect(matchShortcut(key('k', { ctrlKey: true }), true)).toBeNull()
  })

  it('matches the voice toggles with Shift', () => {
    expect(matchShortcut(key('M', { ctrlKey: true, shiftKey: true }), false)).toBe('toggleMute')
    expect(matchShortcut(key('D', { ctrlKey: true, shiftKey: true }), false)).toBe('toggleDeaf')
    expect(matchShortcut(key('m', { ctrlKey: true }), false)).toBeNull()
  })

  it('accepts "/" with or without Shift', () => {
    expect(matchShortcut(key('/', { ctrlKey: true }), false)).toBe('shortcuts')
    expect(matchShortcut(key('/', { ctrlKey: true, shiftKey: true }), false)).toBe('shortcuts')
  })

  it('steps through channels with Alt and the arrow keys', () => {
    expect(matchShortcut(key('ArrowDown', { altKey: true }), false)).toBe('nextChannel')
    expect(matchShortcut(key('ArrowUp', { altKey: true }), false)).toBe('prevChannel')
    expect(matchShortcut(key('ArrowDown', { altKey: true, shiftKey: true }), false)).toBe('nextUnread')
    expect(matchShortcut(key('ArrowUp', { altKey: true, shiftKey: true }), false)).toBe('prevUnread')
    expect(matchShortcut(key('ArrowDown'), false)).toBeNull()
    // AltGr on Windows reports Ctrl+Alt.
    expect(matchShortcut(key('ArrowDown', { altKey: true, ctrlKey: true }), false)).toBeNull()
  })
})

describe('findNext', () => {
  const order = ['a', 'b', 'c', 'd']

  it('wraps around in both directions', () => {
    expect(findNext(order, 'b', 1)).toBe('c')
    expect(findNext(order, 'd', 1)).toBe('a')
    expect(findNext(order, 'a', -1)).toBe('d')
  })

  it('starts at either end without a current entry', () => {
    expect(findNext(order, null, 1)).toBe('a')
    expect(findNext(order, '/elsewhere', -1)).toBe('d')
  })

  it('skips entries the predicate rejects and never returns the current one', () => {
    expect(findNext(order, 'a', 1, (e) => e === 'd')).toBe('d')
    expect(findNext(order, 'd', 1, (e) => e === 'b')).toBe('b')
    expect(findNext(order, 'b', 1, (e) => e === 'b')).toBeNull()
    expect(findNext([], null, 1)).toBeNull()
  })
})

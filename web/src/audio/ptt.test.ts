// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PushToTalk, bindingLabel, isTypingKey, parseBinding, serializeBinding } from './ptt'

describe('bindings', () => {
  it('serializes and parses', () => {
    expect(parseBinding(serializeBinding({ type: 'key', code: 'KeyV' }))).toEqual({ type: 'key', code: 'KeyV' })
    expect(parseBinding('mouse:3')).toEqual({ type: 'mouse', button: 3 })
    expect(parseBinding('key:<script>')).toBeNull()
    expect(parseBinding(null)).toBeNull()
  })

  it('labels keys', () => {
    expect(bindingLabel({ type: 'key', code: 'KeyV' })).toBe('V')
    expect(bindingLabel({ type: 'key', code: 'Digit4' })).toBe('4')
    expect(bindingLabel({ type: 'key', code: 'ControlLeft' })).toBe('Control Left')
    expect(bindingLabel({ type: 'mouse', button: 3 })).toBe('Mouse 4')
    expect(bindingLabel(null)).toBe('–')
  })

  it('detects typing keys', () => {
    expect(isTypingKey('KeyA')).toBe(true)
    expect(isTypingKey('Space')).toBe(true)
    expect(isTypingKey('F13')).toBe(false)
    expect(isTypingKey('CapsLock')).toBe(false)
  })
})

describe('PushToTalk', () => {
  afterEach(() => vi.useRealTimers())

  it('activates on key down and releases after the delay', () => {
    vi.useFakeTimers()
    const changes: boolean[] = []
    const ptt = new PushToTalk((a) => changes.push(a))
    ptt.configure({ type: 'key', code: 'KeyV' }, 200)
    ptt.attach(window)
    window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyV' }))
    expect(changes).toEqual([true])
    window.dispatchEvent(new KeyboardEvent('keyup', { code: 'KeyV' }))
    vi.advanceTimersByTime(150)
    expect(ptt.isActive).toBe(true)
    vi.advanceTimersByTime(100)
    expect(changes).toEqual([true, false])
    ptt.dispose()
  })

  it('ignores typing keys inside text fields', () => {
    const changes: boolean[] = []
    const ptt = new PushToTalk((a) => changes.push(a))
    ptt.configure({ type: 'key', code: 'KeyV' }, 0)
    ptt.attach(window)
    const input = document.createElement('input')
    document.body.append(input)
    input.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyV', bubbles: true }))
    expect(changes).toEqual([])
    input.remove()
    ptt.dispose()
  })

  it('combines the local key with the companion', () => {
    vi.useFakeTimers()
    const ptt = new PushToTalk(() => undefined)
    ptt.configure({ type: 'mouse', button: 3 }, 0)
    ptt.setExternal(true)
    expect(ptt.isActive).toBe(true)
    ptt.setExternal(false)
    vi.advanceTimersByTime(1)
    expect(ptt.isActive).toBe(false)
  })

  it('releases when the window loses focus', () => {
    vi.useFakeTimers()
    const ptt = new PushToTalk(() => undefined)
    ptt.configure({ type: 'key', code: 'F13' }, 0)
    ptt.attach(window)
    window.dispatchEvent(new KeyboardEvent('keydown', { code: 'F13' }))
    window.dispatchEvent(new Event('blur'))
    vi.advanceTimersByTime(1)
    expect(ptt.isActive).toBe(false)
    ptt.dispose()
  })
})

import { describe, expect, it } from 'vitest'
import { detectSystem, orderSystems, SYSTEMS } from './system'

const MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15'

describe('system detection for the app downloads', () => {
  it('recognises the systems', () => {
    expect(detectSystem({ userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/145.0.0.0 Safari/537.36' })).toBe('windows')
    expect(detectSystem({ userAgent: MAC, maxTouchPoints: 0 })).toBe('macos')
    expect(detectSystem({ userAgent: 'Mozilla/5.0 (X11; Linux x86_64; rv:145.0) Gecko/20100101 Firefox/145.0' })).toBe('linux')
    expect(detectSystem({ userAgent: 'Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/145.0.0.0 Mobile Safari/537.36' })).toBe('android')
    expect(detectSystem({ userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15' })).toBe('ios')
  })

  it('recognises iPads that pretend to be a Mac', () => {
    expect(detectSystem({ userAgent: MAC, maxTouchPoints: 5 })).toBe('ios')
  })

  it('returns null for other systems', () => {
    expect(detectSystem({ userAgent: 'Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36' })).toBeNull()
  })

  it('puts the own system first and keeps all others', () => {
    expect(orderSystems('android')).toEqual(['android', 'windows', 'macos', 'linux', 'ios'])
    expect(orderSystems(null)).toEqual(SYSTEMS)
  })
})

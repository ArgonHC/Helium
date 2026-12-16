import { describe, expect, it } from 'vitest'
import { backoffDelay } from './backoff'
import { base64ToBytes, base64UrlToBytes, bytesToBase64, bytesToBase64Url } from './base64'
import { Emitter } from './emitter'
import { randomId } from './id'

describe('base64', () => {
  it('round-trips binary data', () => {
    const data = new Uint8Array(70000)
    for (let i = 0; i < data.length; i++) data[i] = (i * 31) & 0xff
    expect(base64ToBytes(bytesToBase64(data))).toEqual(data)
    expect(base64UrlToBytes(bytesToBase64Url(data))).toEqual(data)
  })

  it('uses the URL-safe alphabet without padding', () => {
    const bytes = new Uint8Array([0xfb, 0xff, 0xfe])
    expect(bytesToBase64(bytes)).toBe('+//+')
    expect(bytesToBase64Url(bytes)).toBe('-__-')
    expect(bytesToBase64Url(new Uint8Array([1]))).toBe('AQ')
    expect(base64UrlToBytes('AQ')).toEqual(new Uint8Array([1]))
  })
})

describe('backoffDelay', () => {
  it('grows exponentially up to the maximum', () => {
    const opts = { base: 1000, max: 30000, random: () => 1 }
    expect(backoffDelay(0, opts)).toBe(1000)
    expect(backoffDelay(3, opts)).toBe(8000)
    expect(backoffDelay(10, opts)).toBe(30000)
  })

  it('honours the minimum', () => {
    expect(backoffDelay(0, { base: 1000, max: 30000, min: 250, random: () => 0 })).toBe(250)
  })
})

describe('Emitter', () => {
  it('delivers events and supports unsubscribe', () => {
    const e = new Emitter<{ a: number }>()
    const seen: number[] = []
    const off = e.on('a', (v) => seen.push(v))
    e.emit('a', 1)
    off()
    e.emit('a', 2)
    expect(seen).toEqual([1])
  })

  it('isolates failing listeners', () => {
    const e = new Emitter<{ a: number }>()
    const seen: number[] = []
    const original = console.error
    console.error = () => undefined
    e.on('a', () => {
      throw new Error('boom')
    })
    e.on('a', (v) => seen.push(v))
    e.emit('a', 5)
    console.error = original
    expect(seen).toEqual([5])
  })
})

describe('randomId', () => {
  it('returns hex of the requested size', () => {
    expect(randomId(8)).toMatch(/^[0-9a-f]{16}$/)
    expect(randomId()).not.toBe(randomId())
  })
})

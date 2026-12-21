import { describe, expect, it } from 'vitest'
import { movedTarget } from './moved'

const here = { origin: 'https://old.example.com', pathname: '/channels/abc', search: '?q=1', hash: '#m' }

describe('movedTarget', () => {
  it('keeps the path on the new address', () => {
    expect(movedTarget('https://new.example.com', here)).toBe('https://new.example.com/channels/abc?q=1#m')
    expect(movedTarget('https://new.example.com:8443', here)).toBe('https://new.example.com:8443/channels/abc?q=1#m')
  })
  it('ignores missing, same-origin and non-https addresses', () => {
    expect(movedTarget(undefined, here)).toBeNull()
    expect(movedTarget('https://old.example.com', here)).toBeNull()
    expect(movedTarget('http://new.example.com', here)).toBeNull()
    expect(movedTarget('javascript:alert(1)', here)).toBeNull()
    expect(movedTarget('not a url', here)).toBeNull()
  })
})

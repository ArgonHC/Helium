import { describe, expect, it } from 'vitest'
import { QualityGovernor, cappedQuality } from './sfu'

describe('cappedQuality', () => {
  it('takes the lower of request and cap', () => {
    expect(cappedQuality('high', 'medium')).toBe('medium')
    expect(cappedQuality('low', 'high')).toBe('low')
  })
})

describe('QualityGovernor', () => {
  it('steps down on loss and back up after ten good samples', () => {
    const g = new QualityGovernor()
    expect(g.update(12, null, 2)).toBe(true)
    expect(g.cap).toBe('medium')
    expect(g.update(null, 200, 2)).toBe(true)
    expect(g.cap).toBe('low')
    expect(g.update(20, null, 2)).toBe(false)
    for (let i = 0; i < 9; i++) expect(g.update(0, 5000, 2)).toBe(false)
    expect(g.update(0, 5000, 2)).toBe(true)
    expect(g.cap).toBe('medium')
  })

  it('ignores bandwidth estimates without video', () => {
    const g = new QualityGovernor()
    expect(g.update(0, 10, 0)).toBe(false)
    expect(g.cap).toBe('high')
  })
})

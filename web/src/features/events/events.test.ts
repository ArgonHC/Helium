import { describe, expect, it } from 'vitest'
import type { EventView } from '../../api/types'
import { overlaps, upcomingEvents } from '../../stores/events'
import { defaultStart, fromLocalInput, monthGrid, onDay, ownRSVP, rsvpGroups, toLocalInput } from './calendar'

function ev(id: string, start: Date, end: Date | null = null): EventView {
  return {
    id,
    title: id,
    description: '',
    location: null,
    channel_id: null,
    starts_at: start.toISOString(),
    ends_at: end ? end.toISOString() : null,
    remind_minutes: 15,
    created_by: 'u1',
    created_at: start.toISOString(),
    updated_at: start.toISOString(),
    rsvps: [
      { user_id: 'u1', status: 'going' },
      { user_id: 'u2', status: 'maybe' },
    ],
  }
}

describe('calendar', () => {
  it('builds six weeks starting on Monday', () => {
    const days = monthGrid(2026, 11) // December 2026 starts on a Tuesday
    expect(days).toHaveLength(42)
    expect(days[0].getDay()).toBe(1)
    expect(days[0].getDate()).toBe(30)
    expect(days[1].getDate()).toBe(1)
  })

  it('places events on every day they touch', () => {
    const late = ev('late', new Date(2026, 11, 18, 23, 0), new Date(2026, 11, 19, 1, 0))
    expect(onDay(late, new Date(2026, 11, 18))).toBe(true)
    expect(onDay(late, new Date(2026, 11, 19))).toBe(true)
    const toMidnight = ev('m', new Date(2026, 11, 18, 20, 0), new Date(2026, 11, 19, 0, 0))
    expect(onDay(toMidnight, new Date(2026, 11, 19))).toBe(false)
    expect(onDay(ev('open', new Date(2026, 11, 20, 10, 0)), new Date(2026, 11, 20))).toBe(true)
    expect(onDay(ev('open', new Date(2026, 11, 20, 23, 30)), new Date(2026, 11, 21))).toBe(false)
  })

  it('converts datetime-local values', () => {
    const d = new Date(2026, 0, 5, 7, 30)
    expect(toLocalInput(d)).toBe('2026-01-05T07:30')
    expect(fromLocalInput('2026-01-05T07:30')?.getTime()).toBe(d.getTime())
    expect(fromLocalInput('nope')).toBeNull()
  })

  it('suggests a start time', () => {
    const now = new Date(2026, 11, 17, 14, 20)
    expect(toLocalInput(defaultStart(null, now))).toBe('2026-12-17T15:00')
    expect(toLocalInput(defaultStart(new Date(2026, 11, 24), now))).toBe('2026-12-24T19:00')
  })

  it('groups answers', () => {
    const e = ev('a', new Date())
    expect(rsvpGroups(e)).toEqual({ going: ['u1'], maybe: ['u2'], declined: [] })
    expect(ownRSVP(e, 'u2')).toBe('maybe')
    expect(ownRSVP(e, 'u3')).toBeNull()
  })
})

describe('events store helpers', () => {
  it('checks overlap with a range', () => {
    const e = ev('a', new Date('2026-12-20T10:00:00Z'), new Date('2026-12-20T12:00:00Z'))
    expect(overlaps(e, new Date('2026-12-20T11:00:00Z'), new Date('2026-12-21T00:00:00Z'))).toBe(true)
    expect(overlaps(e, new Date('2026-12-20T12:00:00Z'), new Date('2026-12-21T00:00:00Z'))).toBe(false)
  })

  it('lists events that have not ended, soonest first', () => {
    const now = Date.parse('2026-12-20T12:00:00Z')
    const past = ev('past', new Date('2026-12-19T10:00:00Z'))
    const running = ev('running', new Date('2026-12-20T11:30:00Z'))
    const later = ev('later', new Date('2026-12-22T10:00:00Z'))
    const soon = ev('soon', new Date('2026-12-21T10:00:00Z'))
    expect(upcomingEvents({ past, running, later, soon }, now, 2).map((e) => e.id)).toEqual(['running', 'soon'])
  })
})

// Pure calendar helpers for the events page: month grids (weeks start on
// Monday), day matching and conversions for <input type="datetime-local">.

import type { EventView, RSVPStatus } from '../../api/types'

/** Reminder choices in minutes before the start. */
export const REMIND_OPTIONS = [0, 5, 15, 30, 60, 180, 1440, 10080] as const

/** Midnight (local time) of the given day. */
export function startOfDay(d: Date): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate())
}

export function addDays(d: Date, days: number): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() + days, d.getHours(), d.getMinutes())
}

export function sameDay(a: Date, b: Date): boolean {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate()
}

/** The 42 days (6 weeks from Monday) shown for a month. */
export function monthGrid(year: number, month: number): Date[] {
  const first = new Date(year, month, 1)
  const offset = (first.getDay() + 6) % 7
  const start = new Date(year, month, 1 - offset)
  return Array.from({ length: 42 }, (_, i) => new Date(start.getFullYear(), start.getMonth(), start.getDate() + i))
}

/** End of an event; events without an end count as one hour long. */
export function eventEnd(e: Pick<EventView, 'starts_at' | 'ends_at'>): Date {
  return e.ends_at ? new Date(e.ends_at) : new Date(Date.parse(e.starts_at) + 3_600_000)
}

/** Whether the event takes place (partly) on that local day; events without an end only on their first day. */
export function onDay(e: Pick<EventView, 'starts_at' | 'ends_at'>, day: Date): boolean {
  if (!e.ends_at) return sameDay(new Date(e.starts_at), day)
  const from = startOfDay(day).getTime()
  const to = addDays(startOfDay(day), 1).getTime()
  // An event ending exactly at midnight does not reach into the next day.
  return Date.parse(e.starts_at) < to && eventEnd(e).getTime() > from
}

/** Local "YYYY-MM-DDTHH:mm" for datetime-local inputs. */
export function toLocalInput(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

/** Parses a datetime-local value as local time; null when invalid. */
export function fromLocalInput(value: string): Date | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(value)
  if (!m) return null
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]), Number(m[4]), Number(m[5]))
  return Number.isNaN(d.getTime()) ? null : d
}

/** A sensible default start: the next full hour, or 19:00 on a future day. */
export function defaultStart(day: Date | null, now: Date): Date {
  if (day && !sameDay(day, now) && day.getTime() > now.getTime()) return new Date(day.getFullYear(), day.getMonth(), day.getDate(), 19, 0)
  return new Date(now.getFullYear(), now.getMonth(), now.getDate(), now.getHours() + 1, 0)
}

/** Answers per status, in the order going, maybe, declined. */
export function rsvpGroups(e: Pick<EventView, 'rsvps'>): Record<RSVPStatus, string[]> {
  const out: Record<RSVPStatus, string[]> = { going: [], maybe: [], declined: [] }
  for (const r of e.rsvps) out[r.status].push(r.user_id)
  return out
}

/** The own answer, if any. */
export function ownRSVP(e: Pick<EventView, 'rsvps'>, selfId: string | null): RSVPStatus | null {
  return e.rsvps.find((r) => r.user_id === selfId)?.status ?? null
}

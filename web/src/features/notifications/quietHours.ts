// Helpers for the quiet hours form.

import type { QuietHours } from '../../api/types'

export const DEFAULT_QUIET_HOURS: QuietHours = { enabled: false, start: 22 * 60, end: 7 * 60, days: 127, timezone: 'UTC' }

/** "HH:MM" for minutes after midnight. */
export function minutesToTime(minutes: number): string {
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`
}

/** Minutes after midnight for "HH:MM", or null. */
export function timeToMinutes(value: string): number | null {
  const m = /^(\d{2}):(\d{2})/.exec(value)
  if (!m) return null
  const h = Number(m[1])
  const min = Number(m[2])
  return h < 24 && min < 60 ? h * 60 + min : null
}

export function browserTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}

/** IANA time zones the browser knows, always including `current` and UTC. */
export function timeZones(current: string): string[] {
  let zones: string[]
  try {
    zones = Intl.supportedValuesOf('timeZone')
  } catch {
    zones = []
  }
  const set = new Set(zones)
  set.add('UTC')
  set.add(current)
  return [...set].sort((a, b) => (a === 'UTC' ? -1 : b === 'UTC' ? 1 : a.localeCompare(b)))
}

/** The form starts with the browser's time zone until quiet hours were saved once. */
export function initialDraft(saved: QuietHours | null): QuietHours {
  const q = saved ?? DEFAULT_QUIET_HOURS
  if (!q.enabled && q.timezone === 'UTC') return { ...q, timezone: browserTimeZone() }
  return q
}

/** Short weekday names, Monday first. */
export function weekdayNames(locale: string): string[] {
  const fmt = new Intl.DateTimeFormat(locale, { weekday: 'short', timeZone: 'UTC' })
  // 2026-12-14 is a Monday.
  return Array.from({ length: 7 }, (_, i) => fmt.format(Date.UTC(2026, 11, 14 + i, 12)))
}

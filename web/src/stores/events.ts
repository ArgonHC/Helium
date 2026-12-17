// Server events (calendar): the events loaded so far by id, kept current by
// the event.updated and event.deleted socket events.

import { create } from 'zustand'
import { listEvents } from '../api/events'
import type { EventView } from '../api/types'

interface EventsState {
  events: Record<string, EventView>
  /** Loads the events overlapping [from, to) and replaces those in that range. */
  load: (from: Date, to: Date) => Promise<void>
  upsert: (e: EventView) => void
  remove: (id: string) => void
  reset: () => void
}

/** The event overlaps [from, to); events without an end last one hour. */
export function overlaps(e: Pick<EventView, 'starts_at' | 'ends_at'>, from: Date, to: Date): boolean {
  const start = Date.parse(e.starts_at)
  const end = e.ends_at ? Date.parse(e.ends_at) : start + 3_600_000
  return start < to.getTime() && end > from.getTime()
}

/** Events sorted by start, then title. */
export function sortEvents(list: EventView[]): EventView[] {
  return [...list].sort((a, b) => a.starts_at.localeCompare(b.starts_at) || a.title.localeCompare(b.title) || a.id.localeCompare(b.id))
}

/** Events that have not ended yet, soonest first. */
export function upcomingEvents(events: Record<string, EventView>, now: number, limit: number): EventView[] {
  return sortEvents(Object.values(events).filter((e) => (e.ends_at ? Date.parse(e.ends_at) : Date.parse(e.starts_at) + 3_600_000) > now)).slice(0, limit)
}

export const useEvents = create<EventsState>((set, get) => ({
  events: {},
  async load(from, to) {
    const list = await listEvents(from, to)
    const next: Record<string, EventView> = {}
    // Events in the range that the server no longer returns were deleted or
    // moved out of sight; events outside the range are kept.
    for (const e of Object.values(get().events)) if (!overlaps(e, from, to)) next[e.id] = e
    for (const e of list) next[e.id] = e
    set({ events: next })
  },
  upsert: (e) => set({ events: { ...get().events, [e.id]: e } }),
  remove(id) {
    if (!(id in get().events)) return
    const next = { ...get().events }
    delete next[id]
    set({ events: next })
  },
  reset: () => set({ events: {} }),
}))

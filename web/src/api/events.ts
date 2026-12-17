// Server events with RSVPs (/api/events).

import { request } from './http'
import type { EventView, RSVPStatus } from './types'

export interface EventInput {
  title: string
  description: string
  location: string | null
  channel_id: string | null
  starts_at: string
  ends_at: string | null
  remind_minutes: number
}

/** Events overlapping [from, to). */
export async function listEvents(from: Date, to: Date): Promise<EventView[]> {
  const res = await request<{ events: EventView[] }>('/api/events', { query: { from: from.toISOString(), to: to.toISOString() } })
  return res.events
}

export function getEvent(id: string): Promise<EventView> {
  return request(`/api/events/${encodeURIComponent(id)}`)
}

export function createEvent(input: EventInput): Promise<EventView> {
  return request('/api/events', { method: 'POST', body: { ...input } })
}

export function updateEvent(id: string, input: EventInput): Promise<EventView> {
  return request(`/api/events/${encodeURIComponent(id)}`, { method: 'PUT', body: { ...input } })
}

export function deleteEvent(id: string): Promise<void> {
  return request(`/api/events/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

/** Stores the own answer; null removes it. */
export function setRSVP(id: string, status: RSVPStatus | null): Promise<EventView> {
  const path = `/api/events/${encodeURIComponent(id)}/rsvp`
  return status ? request(path, { method: 'PUT', body: { status } }) : request(path, { method: 'DELETE' })
}

// Podcaster: settings, limits and pure helpers shared by the voice controls,
// the recordings page and the admin form. The server checks every request.

import type { TFunction } from 'i18next'
import type { ActiveRecording, Recording } from '../../../api/apps'

export const PODCASTER_APP = 'podcaster'
export const PERM_RECORD = 'record'
export const PERM_RECORDINGS = 'recordings'

export const MIN_DURATION_MINUTES = 10
export const MAX_DURATION_MINUTES = 720
export const MAX_RETENTION_DAYS = 365
export const MAX_TITLE = 100

export interface PodcasterSettings {
  max_duration_minutes: number
  /** 0 keeps recordings until they are deleted by hand. */
  retention_days: number
}

export const DEFAULT_PODCASTER_SETTINGS: PodcasterSettings = { max_duration_minutes: 240, retention_days: 30 }

function int(v: unknown, min: number, max: number, fallback: number): number {
  return typeof v === 'number' && Number.isInteger(v) && v >= min && v <= max ? v : fallback
}

export function parsePodcasterSettings(raw: unknown): PodcasterSettings {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const d = DEFAULT_PODCASTER_SETTINGS
  return {
    max_duration_minutes: int(r.max_duration_minutes, MIN_DURATION_MINUTES, MAX_DURATION_MINUTES, d.max_duration_minutes),
    retention_days: int(r.retention_days, 0, MAX_RETENTION_DAYS, d.retention_days),
  }
}

/** Elapsed time as a clock: "4:05", "1:02:03". */
export function formatClock(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`
}

/** Milliseconds a running recording has been going at time now. */
export function elapsedMs(rec: Pick<ActiveRecording, 'started_at'>, now: number): number {
  return Math.max(0, now - Date.parse(rec.started_at))
}

/** Minutes → hours and the minutes left. */
export function splitMinutes(minutes: number): { hours: number; minutes: number } {
  return { hours: Math.floor(minutes / 60), minutes: minutes % 60 }
}

/** A length in minutes for people: "4 h", "1 h 30 min", "45 minutes". */
export function formatMinutes(t: TFunction, total: number): string {
  const { hours, minutes } = splitMinutes(total)
  if (hours === 0) return t('apps.podcaster.minutes', { count: minutes })
  if (minutes === 0) return t('apps.podcaster.hours', { hours })
  return t('apps.podcaster.hoursMinutes', { hours, minutes })
}

/**
 * Whether a member may stop a running recording: with the record permission
 * when they started it or are in the channel, with the recordings
 * permission always.
 */
export function canStopRecording(
  rec: Pick<ActiveRecording, 'channel_id' | 'started_by'>,
  selfId: string | null,
  voiceChannelId: string | null,
  mayRecord: boolean,
  mayManage: boolean,
): boolean {
  if (mayManage) return true
  return mayRecord && !!selfId && (rec.started_by === selfId || rec.channel_id === voiceChannelId)
}

/** The name shown for a recording: its title, else the channel name. */
export function recordingTitle(rec: Pick<Recording, 'title' | 'channel_name'>): string {
  return rec.title ?? rec.channel_name
}

/** Total size of the files of a recording. */
export function recordingSize(rec: Pick<Recording, 'archive' | 'mix'>): number {
  return (rec.archive?.size ?? 0) + (rec.mix?.size ?? 0)
}

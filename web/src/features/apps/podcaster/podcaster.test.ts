import type { TFunction } from 'i18next'
import { describe, expect, it } from 'vitest'
import { allowedSections, canOpenSection } from '../../admin/access'
import { canStopRecording, elapsedMs, formatClock, formatMinutes, parsePodcasterSettings, recordingSize, recordingTitle, splitMinutes } from './settings'

describe('podcaster settings', () => {
  it('falls back to defaults for missing or invalid values', () => {
    expect(parsePodcasterSettings(null)).toEqual({ max_duration_minutes: 240, retention_days: 30 })
    expect(parsePodcasterSettings({ max_duration_minutes: 5, retention_days: 400 })).toEqual({ max_duration_minutes: 240, retention_days: 30 })
    expect(parsePodcasterSettings({ max_duration_minutes: 720, retention_days: 0 })).toEqual({ max_duration_minutes: 720, retention_days: 0 })
    expect(parsePodcasterSettings({ max_duration_minutes: 60.5, retention_days: '7' })).toEqual({ max_duration_minutes: 240, retention_days: 30 })
  })

  it('splits minutes into hours and minutes', () => {
    expect(splitMinutes(250)).toEqual({ hours: 4, minutes: 10 })
    expect(splitMinutes(45)).toEqual({ hours: 0, minutes: 45 })
  })

  it('names whole hours without minutes', () => {
    const t = ((key: string, opts: Record<string, number>) => `${key.replace('apps.podcaster.', '')} ${JSON.stringify(opts)}`) as unknown as TFunction
    expect(formatMinutes(t, 240)).toBe('hours {"hours":4}')
    expect(formatMinutes(t, 250)).toBe('hoursMinutes {"hours":4,"minutes":10}')
    expect(formatMinutes(t, 10)).toBe('minutes {"count":10}')
  })
})

describe('podcaster clock', () => {
  it('formats elapsed time like a clock', () => {
    expect(formatClock(0)).toBe('0:00')
    expect(formatClock(65_400)).toBe('1:05')
    expect(formatClock(3_723_000)).toBe('1:02:03')
    expect(formatClock(-5)).toBe('0:00')
  })

  it('measures from the start of a recording', () => {
    const started = '2026-12-19T20:00:00.000Z'
    expect(elapsedMs({ started_at: started }, Date.parse(started) + 90_000)).toBe(90_000)
    expect(elapsedMs({ started_at: started }, Date.parse(started) - 1000)).toBe(0)
  })
})

describe('stopping recordings', () => {
  const rec = { channel_id: 'c1', started_by: 'u1' }
  it('lets managers stop any recording', () => {
    expect(canStopRecording(rec, 'u9', null, false, true)).toBe(true)
  })
  it('lets recorders stop their own recordings and those of their channel', () => {
    expect(canStopRecording(rec, 'u1', null, true, false)).toBe(true)
    expect(canStopRecording(rec, 'u2', 'c1', true, false)).toBe(true)
    expect(canStopRecording(rec, 'u2', 'c2', true, false)).toBe(false)
  })
  it('needs a permission', () => {
    expect(canStopRecording(rec, 'u1', 'c1', false, false)).toBe(false)
    expect(canStopRecording(rec, null, 'c1', true, false)).toBe(false)
  })
})

describe('recordings list', () => {
  it('names a recording by its title or channel', () => {
    expect(recordingTitle({ title: 'Folge 1', channel_name: 'Lounge' })).toBe('Folge 1')
    expect(recordingTitle({ title: null, channel_name: 'Lounge' })).toBe('Lounge')
  })
  it('adds up the file sizes', () => {
    expect(recordingSize({ archive: { url: '', size: 100 }, mix: { url: '', size: 50 } })).toBe(150)
    expect(recordingSize({ archive: null, mix: null })).toBe(0)
  })
})

describe('recordings section', () => {
  it('opens with the recordings app permission alone', () => {
    const none = () => false
    const recordings = (app: string, perm: string) => app === 'podcaster' && perm === 'recordings'
    expect(canOpenSection(0, 'recordings', none)).toBe(false)
    expect(canOpenSection(0, 'recordings', recordings)).toBe(true)
    expect(allowedSections(0, recordings).map((s) => s.id)).toEqual(['recordings'])
    expect(allowedSections(0).length).toBe(0)
  })
})

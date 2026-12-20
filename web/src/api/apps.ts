// Apps: the admin catalog (MANAGE_SERVER) and the member APIs of the apps.

import { request, upload } from './http'
import type { AppView, ISODate, UUID } from './types'

export interface AppPermission {
  key: string
}

/** An app of the catalog with its installation state. */
export interface AdminApp {
  id: string
  version: string
  permissions: AppPermission[]
  installed: boolean
  enabled: boolean
  /** App specific; null while not installed. */
  settings: unknown
  /** App permission → role ids (every permission is listed). */
  grants: Record<string, UUID[]>
  installed_by: UUID | null
  installed_at: ISODate | null
  updated_at: ISODate | null
}

export type AppUpdate = {
  enabled?: boolean
  settings?: unknown
  grants?: Record<string, UUID[]>
}

const appPath = (id: string) => `/api/admin/apps/${encodeURIComponent(id)}`

export async function listApps(): Promise<AppView[]> {
  const res = await request<{ apps: AppView[] }>('/api/apps')
  return res.apps
}

/** A role app permissions can be granted to (administrators hold them all). */
export interface GrantableRole {
  id: UUID
  name: string
  color: number | null
  position: number
}

export interface AdminApps {
  apps: AdminApp[]
  roles: GrantableRole[]
}

export function listAdminApps(): Promise<AdminApps> {
  return request<AdminApps>('/api/admin/apps')
}

export async function installApp(id: string): Promise<AdminApp> {
  const res = await request<{ app: AdminApp }>(`${appPath(id)}/install`, { method: 'POST' })
  return res.app
}

export async function updateApp(id: string, update: AppUpdate): Promise<AdminApp> {
  const res = await request<{ app: AdminApp }>(appPath(id), { method: 'PATCH', body: update })
  return res.app
}

export function uninstallApp(id: string): Promise<void> {
  return request(appPath(id), { method: 'DELETE' })
}

// ---------------------------------------------------------------------------
// Raid Voices
// ---------------------------------------------------------------------------

/** channel id → user id → raid role key */
export type RaidAssignments = Record<UUID, Record<UUID, string>>

export async function listRaidRoles(): Promise<RaidAssignments> {
  const res = await request<{ roles: RaidAssignments }>('/api/apps/raid-voices/roles')
  return res.roles
}

const raidPath = (channelId: UUID) => `/api/apps/raid-voices/channels/${encodeURIComponent(channelId)}/roles`

export function setRaidRole(channelId: UUID, userId: UUID, role: string | null): Promise<void> {
  const path = `${raidPath(channelId)}/${encodeURIComponent(userId)}`
  return role ? request(path, { method: 'PUT', body: { role } }) : request(path, { method: 'DELETE' })
}

export function clearRaidRoles(channelId: UUID): Promise<void> {
  return request(raidPath(channelId), { method: 'DELETE' })
}

// ---------------------------------------------------------------------------
// WoW Forever
// ---------------------------------------------------------------------------

/** A name in every locale Blizzard sent ("de_DE": "Krieger"); "" holds an unlocalised name. */
export type WoWLocalized = Record<string, string>

export interface WoWNamed {
  id: number
  name: WoWLocalized | null
}

export interface WoWProfession {
  id: number
  name: WoWLocalized | null
  skill: number
  max: number
  secondary: boolean
  specialization?: WoWLocalized | null
}

export interface WoWCharacter {
  id: UUID
  user_id: UUID
  region: string
  slug: string
  is_main: boolean
  character_id: number
  name: string
  surname: string
  level: number
  class: WoWNamed
  race: WoWNamed
  faction: { type: string; name: WoWLocalized | null }
  gender: { type: string; name: WoWLocalized | null }
  ruleset?: WoWNamed
  guild?: string
  achievement_points: number
  last_login?: ISODate
  professions: WoWProfession[]
  /** Signed link, valid for about an hour. */
  avatar_url: string | null
  fetched_at: ISODate
  checked_at: ISODate
  /** Why the last refresh failed. */
  error: 'not_found' | 'failed' | null
}

/** The main character shown next to a member's name. */
export interface WoWMain {
  id: UUID
  name: string
  surname: string
  level: number
  class: WoWNamed
  faction: string
}

const wowPath = '/api/apps/wow-forever'

export async function listWoWCharacters(userId?: UUID): Promise<WoWCharacter[]> {
  const query = userId ? `?user_id=${encodeURIComponent(userId)}` : ''
  const res = await request<{ characters: WoWCharacter[] }>(`${wowPath}/characters${query}`)
  return res.characters
}

export async function listWoWMains(): Promise<Record<UUID, WoWMain>> {
  const res = await request<{ mains: Record<UUID, WoWMain> }>(`${wowPath}/mains`)
  return res.mains
}

export async function addWoWCharacter(character: string, region: string): Promise<WoWCharacter> {
  const res = await request<{ character: WoWCharacter }>(`${wowPath}/characters`, { method: 'POST', body: { character, region } })
  return res.character
}

export async function refreshWoWCharacter(id: UUID): Promise<WoWCharacter> {
  const res = await request<{ character: WoWCharacter }>(`${wowPath}/characters/${encodeURIComponent(id)}/refresh`, { method: 'POST' })
  return res.character
}

export function setWoWMain(id: UUID): Promise<void> {
  return request(`${wowPath}/characters/${encodeURIComponent(id)}/main`, { method: 'PUT' })
}

export function removeWoWCharacter(id: UUID): Promise<void> {
  return request(`${wowPath}/characters/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

/** Public, cacheable class icon (404 until the server has fetched it). */
export function wowClassIconUrl(classId: number): string {
  return `${wowPath}/class-icons/${classId}`
}

// ---------------------------------------------------------------------------
// Soundboard
// ---------------------------------------------------------------------------

const soundPath = '/api/apps/soundboard/sounds'

/** A soundboard sound; url is a signed download link that expires. */
export interface Sound {
  id: UUID
  name: string
  emoji: string | null
  /** Playback volume in percent (1-100). */
  volume: number
  duration_ms: number
  url: string
  created_at: ISODate
  updated_at: ISODate
}

export interface SoundFields {
  name: string
  emoji: string | null
  volume: number
}

/** A sound played in a voice channel (event soundboard.play). */
export interface SoundPlay {
  channel_id: UUID
  user_id: UUID
  sound: Sound
}

export async function listSounds(): Promise<Sound[]> {
  const res = await request<{ sounds: Sound[] }>(soundPath)
  return res.sounds
}

/** Uploads a sound (manage permission). */
export async function createSound(fields: SoundFields, file: Blob, fileName: string, onProgress?: (loaded: number, total: number) => void): Promise<Sound> {
  const q = new URLSearchParams({ name: fields.name, volume: String(fields.volume) })
  if (fields.emoji) q.set('emoji', fields.emoji)
  const res = await upload<{ sound: Sound }>(`${soundPath}?${q.toString()}`, file, fileName, { onProgress })
  return res.sound
}

export async function updateSound(id: UUID, fields: SoundFields): Promise<Sound> {
  const res = await request<{ sound: Sound }>(`${soundPath}/${encodeURIComponent(id)}`, { method: 'PUT', body: { ...fields } })
  return res.sound
}

export function deleteSound(id: UUID): Promise<void> {
  return request(`${soundPath}/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

/** Plays a sound in the voice channel the member is connected to. */
export function playSound(id: UUID): Promise<void> {
  return request(`${soundPath}/${encodeURIComponent(id)}/play`, { method: 'POST' })
}

// ---------------------------------------------------------------------------
// Podcaster
// ---------------------------------------------------------------------------

const podcasterPath = '/api/apps/podcaster'

/** A running recording, as everyone who can see the channel sees it. */
export interface ActiveRecording {
  id: UUID
  channel_id: UUID
  title: string | null
  started_by: UUID | null
  started_at: ISODate
  /** The recording stops at this time at the latest. */
  ends_at: ISODate
}

/** podcaster.recording: a recording started (recording set) or ended. */
export interface RecordingEvent {
  channel_id: UUID
  recording: ActiveRecording | null
  reason?: RecordingStopReason
  stopped_by?: UUID | null
}

export type RecordingStopReason = 'stopped' | 'empty' | 'max_duration' | 'channel_deleted' | 'e2ee' | 'app_disabled' | 'error' | 'restart'

export type RecordingStatus = 'recording' | 'processing' | 'ready' | 'failed'

/** A downloadable file of a recording; url is a signed link that expires. */
export interface RecordingFile {
  url: string
  size: number
}

export interface RecordingTrack {
  position: number
  user_id: UUID | null
  /** Display name at the time of the recording. */
  name: string
  duration_ms: number
  size: number
}

export interface Recording {
  id: UUID
  channel_id: UUID | null
  channel_name: string
  title: string | null
  status: RecordingStatus
  started_by: UUID | null
  stopped_by: UUID | null
  stop_reason: RecordingStopReason | null
  started_at: ISODate
  ended_at: ISODate | null
  duration_ms: number
  audio_channels: 1 | 2
  tracks: RecordingTrack[]
  /** ZIP file with one Ogg Opus track per speaker. */
  archive: RecordingFile | null
  /** Mixed MP3 file. */
  mix: RecordingFile | null
  mix_error: 'unavailable' | 'failed' | null
}

export async function listActiveRecordings(): Promise<ActiveRecording[]> {
  const res = await request<{ recordings: ActiveRecording[] }>(`${podcasterPath}/active`)
  return res.recordings
}

export async function startRecording(channelId: UUID, title: string): Promise<ActiveRecording> {
  const res = await request<{ recording: ActiveRecording }>(`${podcasterPath}/recordings`, {
    method: 'POST',
    body: { channel_id: channelId, title: title.trim() || null },
  })
  return res.recording
}

export function stopRecording(id: UUID): Promise<void> {
  return request(`${podcasterPath}/recordings/${encodeURIComponent(id)}/stop`, { method: 'POST' })
}

export interface RecordingPage {
  recordings: Recording[]
  has_more: boolean
}

export function listRecordings(before?: UUID): Promise<RecordingPage> {
  const query = before ? `?before=${encodeURIComponent(before)}` : ''
  return request<RecordingPage>(`${podcasterPath}/recordings${query}`)
}

export async function renameRecording(id: UUID, title: string): Promise<Recording> {
  const res = await request<{ recording: Recording }>(`${podcasterPath}/recordings/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: { title: title.trim() || null },
  })
  return res.recording
}

export function deleteRecording(id: UUID): Promise<void> {
  return request(`${podcasterPath}/recordings/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

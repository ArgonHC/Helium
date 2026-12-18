// Form schema of the editable server settings (server/internal/settings).
// Values are kept in the server's units; `scale` converts for display
// (e.g. bit/s shown as kbit/s, bytes shown as MiB).

export type SettingField =
  | { key: string; kind: 'text'; max: number; multiline?: boolean; min?: number }
  | { key: string; kind: 'select'; options: string[] }
  | { key: string; kind: 'bool' }
  | { key: string; kind: 'int'; min: number; max: number; unit: SettingUnit; scale?: number }
  | { key: string; kind: 'list'; maxItems: number }
  | { key: string; kind: 'channel' }

export type SettingUnit = 'characters' | 'hours' | 'days' | 'minutes' | 'kbps' | 'fps' | 'mib' | 'count' | 'speakers'

export interface SettingGroup {
  id: 'general' | 'registration' | 'security' | 'moderation' | 'uploads' | 'retention' | 'voice' | 'video' | 'updates'
  fields: SettingField[]
}

const MIB = 1024 * 1024

export const SETTING_GROUPS: SettingGroup[] = [
  {
    id: 'general',
    fields: [
      { key: 'server.name', kind: 'text', min: 1, max: 64 },
      { key: 'server.description', kind: 'text', max: 512, multiline: true },
      { key: 'server.default_locale', kind: 'select', options: ['en', 'de'] },
      { key: 'link_previews.enabled', kind: 'bool' },
    ],
  },
  {
    id: 'registration',
    fields: [
      { key: 'registration.mode', kind: 'select', options: ['closed', 'invite', 'open'] },
      { key: 'registration.require_approval', kind: 'bool' },
      { key: 'registration.default_role', kind: 'select', options: ['user', 'guest'] },
      { key: 'guests.default_ttl_hours', kind: 'int', min: 1, max: 8760, unit: 'hours' },
    ],
  },
  {
    id: 'security',
    fields: [
      { key: 'security.mfa_required_for_admins', kind: 'bool' },
      { key: 'security.mfa_required_for_all', kind: 'bool' },
      { key: 'security.passkeys_enabled', kind: 'bool' },
      { key: 'security.password_min_length', kind: 'int', min: 12, max: 128, unit: 'characters' },
      { key: 'security.session_ttl_hours', kind: 'int', min: 1, max: 8760, unit: 'hours' },
      { key: 'security.session_idle_timeout_hours', kind: 'int', min: 1, max: 8760, unit: 'hours' },
      { key: 'security.ban_ip_on_ban', kind: 'bool' },
    ],
  },
  {
    id: 'moderation',
    fields: [
      { key: 'moderation.word_filter_enabled', kind: 'bool' },
      { key: 'moderation.blocked_words', kind: 'list', maxItems: 500 },
    ],
  },
  {
    id: 'uploads',
    fields: [
      { key: 'uploads.enabled', kind: 'bool' },
      { key: 'uploads.max_file_bytes', kind: 'int', min: 1, max: 10240, unit: 'mib', scale: MIB },
      { key: 'uploads.user_quota_bytes', kind: 'int', min: 0, max: 1024 * 1024 * 1024, unit: 'mib', scale: MIB },
      { key: 'uploads.server_quota_bytes', kind: 'int', min: 0, max: 1024 * 1024 * 1024, unit: 'mib', scale: MIB },
      { key: 'uploads.encrypt_at_rest', kind: 'bool' },
      { key: 'uploads.virus_scan', kind: 'bool' },
      { key: 'uploads.blocked_mime_types', kind: 'list', maxItems: 200 },
    ],
  },
  {
    id: 'retention',
    fields: [
      { key: 'retention.message_days', kind: 'int', min: 0, max: 36500, unit: 'days' },
      { key: 'retention.file_days', kind: 'int', min: 0, max: 36500, unit: 'days' },
    ],
  },
  {
    id: 'voice',
    fields: [
      { key: 'voice.default_bitrate', kind: 'int', min: 16, max: 320, unit: 'kbps', scale: 1000 },
      { key: 'voice.max_bitrate', kind: 'int', min: 16, max: 320, unit: 'kbps', scale: 1000 },
      { key: 'voice.active_speakers', kind: 'int', min: 3, max: 5, unit: 'speakers' },
      { key: 'voice.afk_channel_id', kind: 'channel' },
      { key: 'voice.afk_timeout_minutes', kind: 'int', min: 1, max: 1440, unit: 'minutes' },
      { key: 'voice.temp_channels_enabled', kind: 'bool' },
      { key: 'voice.max_temp_channels_per_user', kind: 'int', min: 0, max: 10, unit: 'count' },
    ],
  },
  {
    id: 'video',
    fields: [
      { key: 'video.max_bitrate', kind: 'int', min: 100, max: 10000, unit: 'kbps', scale: 1000 },
      { key: 'video.screen_share_max_fps', kind: 'int', min: 5, max: 60, unit: 'fps' },
    ],
  },
  {
    id: 'updates',
    fields: [
      { key: 'updates.check_enabled', kind: 'bool' },
      { key: 'updates.check_interval_hours', kind: 'int', min: 1, max: 168, unit: 'hours' },
    ],
  },
]

/** Translation id of a setting key ("server.name" → "server_name"). */
export function settingId(key: string): string {
  return key.replace(/\./g, '_')
}

function same(a: unknown, b: unknown): boolean {
  return JSON.stringify(a ?? null) === JSON.stringify(b ?? null)
}

/** The keys whose draft value differs from the saved value. */
export function settingsDiff(saved: Record<string, unknown>, draft: Record<string, unknown>): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const [key, value] of Object.entries(draft)) {
    if (!same(saved[key], value)) out[key] = value
  }
  return out
}

/** Parses a list text area (one entry per line or comma separated, lowercased). */
export function parseList(text: string): string[] {
  const seen = new Set<string>()
  for (const part of text.split(/[\n,]/)) {
    const v = part.trim().toLowerCase()
    if (v) seen.add(v)
  }
  return [...seen]
}

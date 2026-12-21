// Wire types of the Helium REST API and WebSocket protocol (docs/api.md).

import type { PnpCharacter, PnpSecretRoll, PnpTable, RecordingEvent, SoundPlay, WoWMain } from './apps'

export type UUID = string
export type ISODate = string

export type Presence = 'online' | 'idle' | 'dnd' | 'offline'
export type PresencePreference = 'online' | 'away' | 'dnd' | 'invisible'
export type Locale = 'en' | 'de'
export type RegistrationMode = 'closed' | 'invite' | 'open'
export type MfaMethod = 'totp' | 'passkey' | 'recovery_code'

/** The signed-in user's own account (GET /api/users/me). */
export interface SelfUser {
  id: UUID
  username: string
  display_name: string | null
  email?: string
  account_status: string
  is_guest: boolean
  guest_expires_at?: ISODate
  is_bot: boolean
  /** Set for users of a trusted Helium server (see api/federation.ts). */
  home_server_id?: UUID | null
  presence: PresencePreference
  status_text: string | null
  social_links: SocialLinks
  /** Shares and shows read positions in direct messages. */
  read_receipts: boolean
  avatar_file_id: string | null
  locale: Locale
  totp_enabled: boolean
  mfa_required: boolean
  has_password: boolean
  server_muted: boolean
  server_deafened: boolean
  last_login_at: ISODate | null
  last_seen_at: ISODate | null
  created_at: ISODate
  role_ids?: UUID[]
}

/** Platform key → account name or id (see features/users/social.ts). */
export type SocialLinks = Partial<Record<string, string>>

/** Public view of any user (directory, WebSocket events). */
export interface UserView {
  id: UUID
  username: string
  display_name: string | null
  avatar_url: string | null
  status_text: string | null
  social_links: SocialLinks
  is_guest: boolean
  /** Bot accounts use the REST API with a token and never come online. */
  is_bot: boolean
  /** Server id of the user's home server for users of a trusted Helium server. */
  home_server_id?: UUID | null
  /** An author from a shared channel of another server: no member of this server. */
  is_remote?: boolean
  role_ids: UUID[]
  presence: Presence
  /** Set while the user is timed out. */
  timeout_until?: ISODate | null
}

/** A custom server emoji (reaction key `c:<id>`, in text `<:name:id>`). */
export interface CustomEmoji {
  id: UUID
  name: string
  url: string
}

export type RSVPStatus = 'going' | 'maybe' | 'declined'

export interface EventView {
  id: UUID
  title: string
  description: string
  location: string | null
  channel_id: UUID | null
  starts_at: ISODate
  ends_at: ISODate | null
  remind_minutes: number
  created_by: UUID | null
  created_at: ISODate
  updated_at: ISODate
  rsvps: { user_id: UUID; status: RSVPStatus }[]
}

export interface RoleView {
  id: UUID
  name: string
  color: number | null
  position: number
  hoist: boolean
  mentionable: boolean
}

export interface AuthConfig {
  server_name: string
  server_description: string
  server_icon_url?: string | null
  default_locale: Locale
  registration_mode: RegistrationMode
  requires_approval: boolean
  passkeys_enabled: boolean
  password_min_length: number
  oidc: { name: string; auto_create: boolean } | null
  /** Trusted Helium servers whose users may sign in here. */
  federation?: { id: UUID; name: string; url: string }[]
  /** Set when the app was opened on the domain used before a domain change: the new address. */
  moved_to?: string
}

export interface SessionResponse {
  status: 'ok'
  access_token: string
  expires_at: ISODate
  mfa_enrollment_required: boolean
  user: SelfUser
}

export interface MfaChallengeResponse {
  status: 'mfa_required'
  challenge: string
  methods: MfaMethod[]
}

export type LoginResponse = SessionResponse | MfaChallengeResponse

export interface PendingApprovalResponse {
  status: 'pending_approval'
}

export interface InviteInfo {
  server_name: string
  role: string | null
  creates_guest: boolean
  expires_at: ISODate | null
}

export interface MeResponse {
  user: SelfUser
  permissions: number
  permission_names: string[]
  mfa_enrollment_required: boolean
}

export interface MfaStatus {
  required: boolean
  totp_enabled: boolean
  recovery_codes_remaining: number
  passkeys: number
  has_password: boolean
}

export interface TotpSetup {
  secret: string
  otpauth_uri: string
}

export interface Reauth {
  password?: string
  code?: string
}

export type ChannelKind = 'category' | 'text' | 'voice'

export interface ChannelView {
  id: UUID
  parent_id: UUID | null
  kind: ChannelKind
  name: string
  topic: string | null
  position: number
  is_temporary: boolean
  owner_id: UUID | null
  is_afk: boolean
  max_participants: number | null
  has_password: boolean
  audio_bitrate: number
  audio_stereo: boolean
  audio_music_mode: boolean
  video_enabled: boolean
  e2ee_enabled: boolean
  force_push_to_talk: boolean
  slowmode_seconds: number
  retention_days: number | null
  /** Hidden from everyone except allowed roles and members (itself or through a parent). */
  private?: boolean
  permissions: number
  /** Set for channels shared with other servers and for copies of their channels. */
  federation?: ChannelFederation | null
}

/** How a text channel takes part in federation. */
export interface ChannelFederation {
  /** The server that owns the channel (copies only). */
  host: { server_id: UUID; name: string } | null
  /** False once the owning server stopped sharing it: the copy is read-only. */
  available: boolean
  /** Servers that receive this server's channel. */
  servers: { server_id: UUID; name: string }[]
}

export interface AttachmentView {
  id: UUID
  name: string
  mime_type: string
  size: number
  width?: number
  height?: number
  url: string
}

export interface EmbedView {
  url: string
  title: string | null
  description: string | null
  site_name: string | null
  image_url: string | null
}

export type MessageKind = 'default' | 'system' | 'call'

export interface MessageView {
  id: UUID
  channel_id?: UUID
  dm_id?: UUID
  author_id: UUID | null
  /** Webhook messages have no author account but these two fields. */
  webhook_id?: UUID
  author_name?: string
  kind: MessageKind
  content: string
  reply_to_id: UUID | null
  mentions_everyone: boolean
  mentions: UUID[]
  /** Mentioned roles (<@&role-id>); the message mentions their members. */
  mention_roles: UUID[]
  attachments: AttachmentView[]
  embeds: EmbedView[]
  /** Ordered by the first use of each emoji; user ids oldest first. */
  reactions: ReactionView[]
  /** Number of visible replies to this message (its thread). */
  reply_count: number
  pinned_at: ISODate | null
  pinned_by: UUID | null
  created_at: ISODate
  edited_at: ISODate | null
  nonce?: string
  /** Set on messages an app created (dice rolls of the Pen & Paper app). */
  app?: MessageApp
}

/** Data an app attached to a message; content is its plain text form. */
export interface MessageApp {
  id: string
  data: unknown
}

/** A message with its replies (GET /api/messages/{id}/replies). */
export interface MessageThread {
  message: MessageView
  /** Oldest first. */
  replies: MessageView[]
}

/** An attachment of a conversation with the message it belongs to. */
export interface MediaItem {
  message_id: UUID
  author_id: UUID | null
  created_at: ISODate
  attachment: AttachmentView
}

export interface ReactionView {
  emoji: string
  user_ids: UUID[]
}

export interface ReactionEvent {
  message_id: UUID
  channel_id?: UUID
  dm_id?: UUID
  user_id: UUID
  emoji: string
}

export interface ReadState {
  channel_id?: UUID
  dm_id?: UUID
  last_read_message_id: UUID | null
  last_message_id: UUID | null
  unread_count: number
  mention_count: number
}

export interface DMView {
  id: UUID
  user_id: UUID
  last_message_at: ISODate | null
  /** How far the other participant has read (only while both share read receipts). */
  peer_last_read_message_id?: UUID
}

export interface DMReadEvent {
  dm_id: UUID
  user_id: UUID
  last_read_message_id: UUID
}

export interface UploadedFile {
  id: UUID
  name: string
  mime_type: string
  size: number
  width?: number
  height?: number
  url: string
  expires_at: ISODate
}

export interface VoiceState {
  user_id: UUID
  channel_id: UUID
  self_mute: boolean
  self_deaf: boolean
  server_mute: boolean
  server_deaf: boolean
  suppressed: boolean
  video: boolean
  screen: boolean
  priority_speaker: boolean
  joined_at: ISODate
}

export interface IceServer {
  urls: string[]
  username?: string
  credential?: string
}

export interface SlotMapping {
  slot: number
  track_id: string
  user_id: UUID | null
}

export type VideoQuality = 'low' | 'medium' | 'high'
export type PublishKind = 'mic' | 'camera' | 'screen' | 'screen_audio'
export type VideoKind = 'camera' | 'screen'

export interface VoiceJoinReply {
  channel_id: UUID
  ice_servers: IceServer[]
  ice_expires_at: ISODate
  slots: number
  slot_map: SlotMapping[]
  audio: { bitrate: number; stereo: boolean; music_mode: boolean }
  video_enabled: boolean
  e2ee: boolean
  force_push_to_talk: boolean
  can_speak: boolean
  can_video: boolean
  can_screen: boolean
  participants: VoiceState[]
  video_quality_levels: VideoQuality[]
}

export interface ServerInfo {
  name: string
  description: string
  default_locale: Locale
  version: string
  /** Own server icon that replaces the Helium logo (null = Helium logo). */
  icon_url: string | null
}

/** An image on the dashboard; several banners form a slider. */
export interface Banner {
  id: UUID
  /** Signed URL, renewed by reloading the list. */
  image_url: string
  width: number | null
  height: number | null
  title: string | null
  text: string | null
  /** An http(s) address or a path inside the app ("/events"). */
  link_url: string | null
}

export interface BannersView {
  banners: Banner[]
  /** Seconds between slides (0 = only manually). */
  interval_seconds: number
}

export interface Limits {
  max_message_length: number
  max_attachments: number
  uploads_enabled: boolean
  max_upload_bytes: number
  link_previews: boolean
  temp_channels: boolean
}

/** Which messages of a channel notify (DMs always use "default"). */
export type NotificationLevel = 'default' | 'all' | 'mentions' | 'none'

/** The user's notification setting for one channel or DM. */
export interface NotificationOverride {
  channel_id?: UUID
  dm_id?: UUID
  level: NotificationLevel
  muted: boolean
  /** End of the mute; null with muted = true mutes until turned off. */
  muted_until: ISODate | null
}

/** Daily quiet window in minutes after midnight in `timezone`; `days` bit 0 = Monday … bit 6 = Sunday. */
export interface QuietHours {
  enabled: boolean
  start: number
  end: number
  days: number
  timezone: string
}

export interface NotificationSettings {
  overrides: NotificationOverride[]
  quiet_hours: QuietHours
}

/** An enabled app as members see it (ready payload and apps.update). */
export interface AppView {
  id: string
  version: string
  /** App specific; see features/apps. */
  settings: unknown
  /** App permission → ids of the roles holding it. */
  grants: Record<string, UUID[]>
}

export interface ReadyPayload {
  user_id: UUID
  session_id: UUID
  heartbeat_interval_ms: number
  permissions: number
  server: ServerInfo
  limits: Limits
  channels: ChannelView[]
  roles: RoleView[]
  users: UserView[]
  voice_states: VoiceState[]
  read_states: ReadState[]
  dms: DMView[]
  emojis: CustomEmoji[]
  apps?: AppView[]
  notifications: NotificationSettings
}

export interface CallIncoming {
  call_id: UUID
  from: UUID
  dm_id: UUID
  video: boolean
  ice_servers: IceServer[]
  expires_in_ms: number
}

export interface CallInviteReply {
  call_id: UUID
  dm_id: UUID
  ice_servers: IceServer[]
}

/** Server → client events and their payloads. */
export interface ServerEvents {
  ready: ReadyPayload
  'presence.update': { user_id: UUID; presence: Presence }
  'typing.start': { user_id: UUID; channel_id?: UUID; dm_id?: UUID }
  'message.created': MessageView
  'message.updated': MessageView
  'message.deleted': { id: UUID; channel_id?: UUID; dm_id?: UUID }
  'reaction.added': ReactionEvent
  'reaction.removed': ReactionEvent
  'read_state.updated': { channel_id?: UUID; dm_id?: UUID; last_read_message_id: UUID; mention_count: number }
  'dm.created': DMView
  'dm.read': DMReadEvent
  'channels.update': { channels: ChannelView[]; permissions: number }
  'roles.update': { roles: RoleView[] }
  'emojis.update': { emojis: CustomEmoji[] }
  'server.update': ServerInfo
  'banners.update': BannersView
  'notifications.updated': { override?: NotificationOverride; quiet_hours?: QuietHours }
  'event.updated': EventView
  'event.deleted': { id: UUID }
  'event.reminder': EventView
  'user.updated': UserView
  'user.deleted': { id: UUID }
  'voice.state': VoiceState
  'voice.left': { user_id: UUID; channel_id: UUID; reason: string }
  'voice.levels': { channel_id: UUID; levels: { user_id: UUID; level: number }[] }
  'voice.slots': { slots: SlotMapping[] }
  'voice.priority': { channel_id: UUID; user_id: UUID; active: boolean }
  'voice.tracks': { channel_id: UUID; user_id: UUID; kinds: PublishKind[] }
  'voice.move': { channel_id: UUID; from_channel_id: UUID }
  'voice.kicked': { reason: string; channel_id?: UUID }
  'rtc.offer': { sdp: string }
  'rtc.candidate': { target: 'pub' | 'sub'; candidate: RTCIceCandidateInit }
  'rtc.failed': { channel_id: UUID }
  'e2ee.relay': { from: UUID; channel_id: UUID; data: unknown }
  'call.incoming': CallIncoming
  'call.accepted': { call_id: UUID }
  'call.signal': { call_id: UUID; from: UUID; data: unknown }
  'call.ended': { call_id: UUID; reason: string; status: string }
  'session.revoked': { reason: string }
  'apps.update': { apps: AppView[] }
  'raid.roles': { channel_id: UUID; roles: Record<UUID, string> }
  /** A member's WoW Forever characters changed; main is their main character now. */
  'wow.characters': { user_id: UUID; main: WoWMain | null }
  'soundboard.sounds': Record<string, never>
  'soundboard.play': SoundPlay
  'podcaster.recording': RecordingEvent
  'podcaster.recordings': Record<string, never>
  /** A character was created or changed (character), or deleted (deleted: its id). */
  'pnp.characters': { character?: PnpCharacter; deleted?: UUID }
  'pnp.table': { table: PnpTable }
  'pnp.secret_roll': { roll: PnpSecretRoll }
  'admin.update_available': { current: string; latest: string; url: string; published_at: ISODate }
}

export type ServerEventType = keyof ServerEvents

/** Client → server requests: payload and acknowledgement types. */
export interface ClientRequests {
  ping: { req: undefined; res: { ts: number } }
  'auth.refresh': { req: { token: string }; res: { expires_at: ISODate } }
  'presence.idle': { req: { idle: boolean }; res: undefined }
  typing: { req: { channel_id: UUID } | { dm_id: UUID }; res: undefined }
  'voice.join': {
    req: { channel_id: UUID; password?: string; self_mute?: boolean; self_deaf?: boolean }
    res: VoiceJoinReply
  }
  'voice.leave': { req: undefined; res: undefined }
  'voice.state': { req: { self_mute: boolean; self_deaf: boolean }; res: undefined }
  'voice.activity': { req: undefined; res: undefined }
  'rtc.publish': { req: { sdp: string; mids: Record<string, PublishKind> }; res: { sdp: string } }
  'rtc.answer': { req: { sdp: string }; res: undefined }
  'rtc.candidate': { req: { target: 'pub' | 'sub'; candidate: RTCIceCandidateInit }; res: undefined }
  'video.subscribe': { req: { user_id: UUID; kind: VideoKind; quality: VideoQuality }; res: undefined }
  'video.unsubscribe': { req: { user_id: UUID; kind: VideoKind }; res: undefined }
  'e2ee.relay': { req: { to?: UUID; data: unknown }; res: undefined }
  'call.invite': { req: { user_id: UUID; video: boolean }; res: CallInviteReply }
  'call.accept': { req: { call_id: UUID }; res: undefined }
  'call.decline': { req: { call_id: UUID }; res: undefined }
  'call.hangup': { req: { call_id: UUID; transport?: 'p2p' | 'relay' }; res: undefined }
  'call.signal': { req: { call_id: UUID; data: unknown }; res: undefined }
}

export type ClientRequestType = keyof ClientRequests

/** Push notification payload sent by the server (see server/internal/push). */
export interface PushPayload {
  title: string
  body: string
  url: string
  tag: string
  kind: 'dm' | 'mention' | 'missed_call' | 'event'
}

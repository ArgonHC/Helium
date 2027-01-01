# Helium REST API

All endpoints live below `/api` on the instance domain and exchange JSON
(`Content-Type: application/json`, UTF-8). Unknown JSON fields are rejected.
Times are RFC 3339 strings in UTC, ids are UUIDs.

## Conventions

### Authentication

- **Access token:** a short-lived JWT (10 minutes), sent as
  `Authorization: Bearer <token>`. The web app keeps it in memory only.
- **Refresh token:** an opaque token in the `helium_refresh` cookie
  (`HttpOnly; Secure; SameSite=Strict; Path=/api/auth`). It is rotated on
  every use; presenting an already rotated token revokes the whole session.
- `POST /api/auth/refresh` and `POST /api/auth/logout` are the only
  cookie-authenticated endpoints. They require the header
  `X-Helium-Request: 1`, and a cross-origin `Origin` header is rejected.
- Several tabs share one cookie: serialise refreshes (Web Locks API) so that
  two tabs never present the same refresh token.
- **Bot token:** bot accounts send `Authorization: Bot <token>` (see
  [Integrations](#integrations)).

### Session responses

Successful logins, MFA verification, registration and refresh return:

```json
{
  "status": "ok",
  "access_token": "eyJ...",
  "expires_at": "2026-12-16T15:20:00Z",
  "mfa_enrollment_required": false,
  "user": { "id": "…", "username": "alice", "display_name": null, "…": "…" }
}
```

If `mfa_enrollment_required` is `true` (administrators, or users who must use
2FA, without a second factor yet), the token only works for `GET
/api/users/me`, `/api/users/me/mfa/*` and `/api/users/me/passkeys*`. After
enrolling TOTP or a passkey, the response contains a fresh token.

When a second factor is configured, the login answers with a challenge:

```json
{ "status": "mfa_required", "challenge": "…", "methods": ["totp", "passkey", "recovery_code"] }
```

The challenge is valid for 5 minutes and 5 attempts.

### Re-authentication

Sensitive changes (enabling or disabling TOTP, new recovery codes, adding or
removing passkeys, linking or unlinking SSO identities) need a `reauth`
object in the request body:

```json
{ "reauth": { "password": "…" } }
```

Accounts without a password send `{ "code": "123456" }` (TOTP). Accounts with
neither (passkey or SSO only) are accepted when the session is younger than
10 minutes; otherwise the error `reauthentication_required` asks the user to
sign in again.

### Errors

Errors use RFC 9457 problem details (`Content-Type: application/problem+json`):

```json
{
  "type": "about:blank",
  "title": "Unprocessable Entity",
  "status": 422,
  "code": "validation_failed",
  "detail": "User names have 3-32 characters: letters, digits, '.', '_' and '-'.",
  "field": "username",
  "request_id": "Xy3…",
  "retry_after": 30
}
```

`code` is stable and meant for translations in the UI. Rate-limited
responses (429) also send a `Retry-After` header.

| Code | Status | Meaning |
|---|---|---|
| `invalid_credentials` | 401 | Wrong user name or password |
| `unauthenticated` | 401 | Missing or invalid access token |
| `session_invalid` | 401 | Session expired or revoked: sign in again |
| `mfa_invalid` | 401 | Wrong TOTP or recovery code |
| `mfa_challenge_expired` | 401 | Challenge expired or used up |
| `passkey_invalid` | 401 | Passkey assertion rejected |
| `account_pending` | 403 | Waiting for administrator approval |
| `account_disabled` / `guest_expired` / `banned` | 403 | Sign-in not allowed |
| `mfa_enrollment_required` | 403 | Set up 2FA first |
| `reauthentication_required` / `reauthentication_failed` | 403 | Confirm identity |
| `forbidden` / `hierarchy` / `self_action` | 403 | Missing permission or role hierarchy |
| `csrf` | 403 | Missing `X-Helium-Request` header or foreign origin |
| `registration_closed` / `invite_required` | 403 | Registration mode does not allow this |
| `invite_invalid` | 400 | Invite unknown, expired, revoked or used up |
| `not_found` | 404 | Resource does not exist |
| `username_taken` / `email_taken` / `role_name_taken` / `emoji_name_taken` | 409 | Uniqueness conflict |
| `last_administrator` / `last_login_method` | 409 | Change would lock the server or account out |
| `timed_out` | 403 | The caller is timed out (see Moderation) |
| `emoji_limit` | 400 | The server already has 200 custom emojis |
| `validation_failed` | 422 | Invalid field (see `field`) |
| `blocked_word` | 422 | The message contains a word from the word filter |
| `app_unknown` / `app_not_installed` / `app_disabled` | 404 | The app is not in the catalog, not installed or switched off |
| `app_installed` | 409 | The app is already installed |
| `raid_not_connected` | 400 | The member is not connected to this voice channel |
| `wow_not_configured` | 503 | WoW Forever: no Blizzard API client is set up |
| `wow_api_failed` / `wow_api_unreachable` | 502 | Blizzard / Battle.net could not be reached |
| `wow_credentials_invalid` | 422 | Battle.net rejected the API client ID or secret |
| `wow_character_not_found` | 404 | Blizzard does not serve this character |
| `wow_character_taken` / `wow_character_limit` | 409 | Character already linked / member has the maximum number |
| `sound_invalid` / `sound_too_long` | 422 | Soundboard: not an MP3, Ogg (Vorbis/Opus) or WAV file / longer than `max_duration_seconds` |
| `sound_name_taken` / `sound_limit` | 409 | Soundboard: name already used / the server has 100 sounds |
| `soundboard_not_in_voice` | 400 | Soundboard: the caller is not connected to a voice channel |
| `soundboard_muted` | 403 | Soundboard: the caller is server-muted or may not speak in the channel |
| `soundboard_cooldown` | 429 | Soundboard: the caller played a sound within the cooldown (`Retry-After`) |
| `podcaster_not_in_voice` / `podcaster_e2ee` | 400 | Podcaster: the caller is not connected to the voice channel / the channel uses end-to-end encryption |
| `podcaster_already_recording` / `podcaster_busy` | 409 | Podcaster: the channel is being recorded already / 10 channels are being recorded on the server |
| `podcaster_not_recording` / `podcaster_processing` | 409 | Podcaster: the recording has ended already / is still running or being processed |
| `podcaster_unavailable` | 503 | Podcaster: the voice server is not running |
| `dice_syntax` / `dice_limit` | 422 | Pen & Paper: the dice notation cannot be read / has too many dice or sides |
| `message_not_editable` | 403 | The message was created by an app (dice roll) |
| `app_shared_channel` / `pnp_shared_channel` / `pnp_not_text_channel` / `pnp_secret_dm` | 400 | Pen & Paper: not in copies of shared channels / only text channels / secret rolls only in channels |
| `pnp_secret_rolls_off` | 403 | Pen & Paper: secret rolls are reserved for game masters |
| `pnp_character_limit` / `pnp_character_seated` / `pnp_figure_limit` / `pnp_no_combat` / `pnp_no_map` | 409 | Pen & Paper: too many characters / already at the table / 50 figures / no combat running / no battle map |
| `pnp_character_unknown` / `pnp_figure_unknown` | 404 | Pen & Paper: the character or figure does not exist (any more) |
| `rate_limited` / `account_locked` | 429 | Too many attempts |
| `federation_*` / `federated_account` | various | Federation, see [Federation](#federation) |

## Health

| Method | Path | Description |
|---|---|---|
| GET | `/api/health` | `{status: "ok"\|"degraded", checks: {database, redis}}`; 503 when degraded. No version (anti-fingerprinting). |

### Metrics

`GET /metrics` (outside `/api`) serves the Prometheus text format (0.0.4).
It exists only when `HELIUM_METRICS_TOKEN` is set and needs
`Authorization: Bearer <token>`; without the variable it answers 404, with a
wrong token 401.

| Metric | Type | Description |
|---|---|---|
| `helium_build_info{version,commit,go_version}` | gauge | Always 1 |
| `process_start_time_seconds` | gauge | Server start (Unix time) |
| `helium_websocket_connections`, `helium_online_users` | gauge | Open sockets, users with at least one |
| `helium_users` | gauge | Registered accounts |
| `helium_messages_sent_total` | counter | Messages sent since start (webhooks included) |
| `helium_voice_rooms`, `helium_voice_participants`, `helium_video_tracks` | gauge | SFU load |
| `helium_media_received_bytes_total`, `helium_media_sent_bytes_total` | counter | SFU RTP traffic |
| `helium_http_requests_total{code="1xx".."5xx"}` | counter | Requests by status class |
| `helium_http_request_duration_seconds` | histogram | Request duration (WebSocket sessions excluded) |
| `helium_db_pool_connections{state="idle"\|"acquired"}`, `helium_db_pool_max_connections` | gauge | Database pool |
| `helium_db_pool_acquires_total` | counter | Pool acquisitions |
| `helium_uploads_bytes` | gauge | Size of uploaded files |
| `helium_disk_size_bytes`, `helium_disk_free_bytes` | gauge | Disk of the data directory |
| `helium_backup_last_success_timestamp_seconds` | gauge | Newest complete backup of any kind (0 if none) |
| `helium_backup_schedule_enabled`, `helium_backup_schedule_failing` | gauge | Automatic backups on; last run or upload failed |
| `helium_backup_last_upload_timestamp_seconds` | gauge | Last successful off-site copy (0 if none) |
| `helium_update_available` | gauge | A newer release exists |
| `go_goroutines`, `go_memstats_heap_alloc_bytes`, `go_memstats_sys_bytes` | gauge | Go runtime |
| `go_gc_cycles_total` | counter | Garbage collections |

## Authentication (`/api/auth`)

All endpoints are rate limited per IP.

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/config` | – | Server name, description, `server_icon_url` (null = Helium logo), default locale, registration mode, approval flag, passkeys enabled, password minimum length, `oidc: {name, auto_create} \| null`, `federation: [{id, name, url}]` (servers whose users may sign in here), `moved_to` (only when requested under the domain used before the last domain change: the new public URL, the web app redirects there) |
| POST | `/login` | `{login, password}` (user name or e-mail) | Session or MFA challenge |
| POST | `/mfa/verify` | `{challenge, method: "totp"\|"recovery_code", code}` | Session |
| POST | `/mfa/passkey/begin` | `{challenge}` | WebAuthn `PublicKeyCredentialRequestOptions` (`{publicKey: …}`) |
| POST | `/mfa/passkey/finish` | `{challenge, credential}` (browser `PublicKeyCredential` as JSON) | Session |
| POST | `/passkey/begin` | `{}` | `{ceremony_id, options}` for a passwordless login (discoverable credentials) |
| POST | `/passkey/finish` | `{ceremony_id, credential}` | Session |
| POST | `/register` | `{username, password, email?, display_name?, invite_code?, locale?}` | Session, or `202 {status: "pending_approval"}` |
| GET | `/invites/{code}` | – | `{server_name, role, creates_guest, expires_at}` |
| POST | `/refresh` | – (cookie, `X-Helium-Request: 1`) | Session (new cookie) |
| POST | `/logout` | – (cookie, `X-Helium-Request: 1`) | 204, cookie cleared |
| GET | `/oidc/start[?link=<token>]` | – | 302 to the identity provider |
| GET | `/oidc/callback` | – | 303 to the web app (see below) |
| GET | `/federation/start?server=<peer id>` | – | 302 to the consent page of the user's home server (see [Federation](#federation)) |
| GET | `/federation/callback` | – | 303 to the web app, like `/oidc/callback` |

**Registration modes:** `closed` (only administrators create accounts),
`invite` (an invite code is required) and `open` (anyone; with
`registration.require_approval` new accounts wait in `pending_approval`).
An invite always activates the account immediately and may assign a role or
create a guest account with an expiry.

**OIDC redirects:** results travel in the URL fragment, never in the query:

- `/#sso=1` – signed in; the web app calls `/api/auth/refresh`.
- `/login#mfa=<challenge>&methods=totp,passkey` – continue with
  `/api/auth/mfa/verify` or the passkey MFA endpoints.
- `/login#error=<code>` – failed (`oidc_invalid`, `oidc_denied`,
  `oidc_not_linked`, `oidc_unavailable`, `account_disabled`, …).
- `/settings/security#linked=1` – identity linked to the signed-in account.

SSO counts as the first factor; configured second factors are still
required. New accounts are created only when
`HELIUM_OIDC_AUTO_CREATE_USERS=true`, with a verified e-mail address only.
Members of `HELIUM_OIDC_ADMIN_GROUP` receive the Administrator role (it is
never removed automatically).

## Current user (`/api/users/me`)

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/` | – | `{user, permissions, permission_names, mfa_enrollment_required}` |
| PATCH | `/` | `{display_name?, status_text?, presence?: online\|away\|dnd\|invisible, locale?: en\|de, social_links?, read_receipts?}` | `{user}` |
| GET | `/permissions` | – | `{permissions, permission_names}` (server-wide) |
| POST | `/password` | `{current_password, new_password}` | Fresh token; all other sessions are signed out |
| GET | `/sessions` | – | `{sessions: [{id, device_label, ip_address, auth_method, created_at, last_seen_at, current, …}]}` |
| POST | `/sessions/revoke-others` | – | `{revoked}` |
| DELETE | `/sessions/{id}` | – | 204 |
| GET | `/mfa` | – | `{required, totp_enabled, recovery_codes_remaining, passkeys, has_password}` |
| POST | `/mfa/totp/setup` | `{}` | `{secret, otpauth_uri}` (render the URI as QR code; valid 15 minutes) |
| POST | `/mfa/totp/enable` | `{code, reauth}` | `{recovery_codes: [10 × "XXXXX-XXXXX"], token}` (codes are shown once) |
| POST | `/mfa/totp/disable` | `{reauth}` | 204 (refused while 2FA is required and no passkey remains) |
| POST | `/mfa/recovery-codes` | `{reauth}` | `{recovery_codes}` |
| GET | `/passkeys` | – | `{passkeys: [{id, name, backup_eligible, backup_state, clone_warning, created_at, last_used_at, …}]}` |
| POST | `/passkeys/begin` | `{reauth}` | WebAuthn `PublicKeyCredentialCreationOptions` |
| POST | `/passkeys/finish` | `{name?, credential}` | `201 {passkey, token}` |
| PATCH | `/passkeys/{id}` | `{name}` | 204 |
| DELETE | `/passkeys/{id}` | `{reauth}` | 204 (the last sign-in method cannot be removed) |
| GET | `/identities` | – | Linked SSO identities |
| POST | `/identities/link` | `{reauth}` | `{url}`: navigate the browser there (one-time, 5 minutes) |
| DELETE | `/identities/{id}` | `{reauth}` | 204 |
| GET / PUT | `/settings` | `{settings: {…}}` (JSON object, max 16 KiB) | Client preferences (audio devices, PTT key, VAD threshold, sound pack, …) |
| PUT | `/avatar` | multipart, field `file` (max 10 MiB, JPEG/PNG/GIF/WebP) | `{avatar_file_id, avatar_url}`; center-cropped to 256×256 WebP |
| DELETE | `/avatar` | – | 204 |
| GET | `/volumes` | – | `{volumes: [{user_id, volume, muted}]}` |
| PUT | `/volumes/{userId}` | `{volume: 0-200, muted}` | 204 (100 and unmuted removes the override) |
| GET | `/notifications` | – | `{overrides: [NotificationOverride], quiet_hours: QuietHours}` |
| PUT | `/quiet-hours` | QuietHours | QuietHours; publishes `notifications.updated` |

## Administration (`/api/admin`)

Each endpoint requires the listed permission (ADMINISTRATOR implies all).
Actions on users require a strictly higher role position than the target's
highest role (administrators may act on everyone); roles can only be
granted, edited or deleted if they are below the actor's highest role and
contain only permissions the actor has. Every change is written to the audit
log.

| Method | Path | Permission | Description |
|---|---|---|---|
| GET | `/users?q=&status=&role_id=&limit=&offset=` | MANAGE_USERS | `{users, total, limit, offset}` |
| POST | `/users` | MANAGE_USERS | `{username, password, email?, display_name?, role_ids?, is_guest?, guest_expires_at?, mfa_required?}` |
| GET | `/users/{id}` | MANAGE_USERS | `{user, sessions, passkeys}` |
| PATCH | `/users/{id}` | MANAGE_USERS | `{email?, display_name?, mfa_required?, guest_expires_at?}` |
| POST | `/users/{id}/approve` | MANAGE_USERS | `pending_approval` → `active` |
| POST | `/users/{id}/disable` / `enable` | MANAGE_USERS | Disabling revokes all sessions immediately |
| POST | `/users/{id}/password` | MANAGE_USERS | `{password}`; signs the user out everywhere |
| POST | `/users/{id}/revoke-sessions` | MANAGE_USERS | `{revoked}` |
| DELETE | `/users/{id}/mfa` | MANAGE_USERS | Removes TOTP, recovery codes and passkeys |
| PUT | `/users/{id}/roles` | MANAGE_USERS | `{role_ids}` (complete set, at least one) |
| DELETE | `/users/{id}` | MANAGE_USERS | Deletes the account |
| GET | `/roles` | MANAGE_ROLES, MANAGE_USERS or MANAGE_INVITES | `{roles, permissions: [{bit, value, name}]}` |
| POST | `/roles` | MANAGE_ROLES | `{name, description?, permissions, position, color?, hoist?, mentionable?}` |
| PATCH | `/roles/{id}` | MANAGE_ROLES | Same fields, all optional; `clear_color: true` removes the color |
| DELETE | `/roles/{id}` | MANAGE_ROLES | Built-in roles cannot be deleted |
| GET | `/channel-access` | MANAGE_ROLES | `{overwrites: {channel_id: [Overwrite]}}` for every channel the caller can see (access overview) |
| GET | `/invites[?all=1]` | MANAGE_INVITES | Active (or all) invites |
| POST | `/invites` | MANAGE_INVITES | `{label?, role_id?, creates_guest?, guest_ttl_hours?, max_uses?, expires_in_hours?}` → `201 {invite: {…, code, url}}` (code shown once; only its hash is stored) |
| DELETE | `/invites/{id}` | MANAGE_INVITES | Revoke |
| GET | `/settings` | MANAGE_SERVER | `{settings: {key: value}}` |
| PATCH | `/settings` | MANAGE_SERVER | `{key: value, …}` validated atomically |
| GET | `/audit?action=&actor_id=&target_id=&outcome=&ip=&q=&from=&to=&before=&limit=` | VIEW_AUDIT_LOG | `{entries, next_before}`; `action` ending in `.` matches a prefix (`auth.`), `ip` accepts CIDR ranges |
| GET | `/audit/verify` | VIEW_AUDIT_LOG | `{valid, entries, first_broken_id}` (hash chain check) |
| GET | `/updates` | MANAGE_UPDATES | `{current_version, latest_version, update_available, release: {tag, name, published_at, html_url, notes}, checked_at, error, check_enabled, update_command, repository}` |
| POST | `/updates/check` | MANAGE_UPDATES | Same, after checking GitHub now (max once per minute) |
| GET | `/system` | MANAGE_SERVER or MANAGE_UPDATES | Build info, uptime, user count, PostgreSQL version, memory, DB pool |
| GET | `/metrics` | MANAGE_SERVER | `{uptime_seconds, connections, online_users, media: {rooms, participants, video_tracks, bytes_in, bytes_out}, storage: {files_bytes, disk}, runtime, database}` |
| GET | `/status` | MANAGE_SERVER | `{status, checked_at, checks: [{name, status, ...}]}`: `name` database\|redis (`latency_ms`), disk (`total_bytes`, `free_bytes`; warning below 15 % free, error below 5 %), backups (`at` of the newest complete backup, `scheduled`, `error`; warning when older than twice the schedule interval or 48 h without schedule, error when the last scheduled run failed), updates (`version` when newer, `at`, `error`), metrics; `status` ok\|warning\|error\|off |
| GET | `/backups` | MANAGE_BACKUPS | `{backups: [{name, kind, created_at, version, commit, source: script\|admin-panel, includes_uploads, includes_config, database_bytes, total_bytes, complete}], job, available, disk: {free_bytes, total_bytes} \| null}`, newest first |
| POST | `/backups` | MANAGE_BACKUPS | Starts a database backup in the background → `202 {job: {name, running, started_at, finished_at?, error?}}`; `409 backup_running`, `503 backup_unavailable` |
| POST | `/backups/{name}/download` | MANAGE_BACKUPS | `{url, expires_at}`: signed link to the database dump, valid 5 minutes |
| DELETE | `/backups/{name}` | MANAGE_BACKUPS | Deletes the backup directory |
| GET | `/backup-schedule` | MANAGE_BACKUPS | ScheduleView (below) |
| PUT | `/backup-schedule` | MANAGE_BACKUPS | Schedule plus `s3_secret_key?`, `webdav_password?` → ScheduleView; `422 validation_failed` with `field` |
| POST | `/backup-schedule/test` | MANAGE_BACKUPS | Same body as PUT (not saved): writes, lists and deletes a test file at the target → 204; `422 backup_target_failed` with the storage error |
| POST | `/backup-schedule/run` | MANAGE_BACKUPS | Runs the schedule now (backup, pruning, upload) → 202; `409 backup_running` |
| GET | `/webhooks` | MANAGE_SERVER | `{webhooks: [Webhook]}`, newest first |
| POST | `/webhooks` | MANAGE_SERVER | `{channel_id, name}` → `201 {webhook, url}`; the URL is returned only here and on reset |
| PATCH | `/webhooks/{id}` | MANAGE_SERVER | `{channel_id?, name?}` → `{webhook}` |
| POST | `/webhooks/{id}/token` | MANAGE_SERVER | New secret → `{webhook, url}`; the old URL stops working |
| DELETE | `/webhooks/{id}` | MANAGE_SERVER | 204; its messages stay |
| GET | `/bots` | MANAGE_SERVER | `{bots: [Bot]}` by user name |
| POST | `/bots` | MANAGE_SERVER | `{username, display_name?}` → `201 {bot, token}`: a user with `is_bot`, the User role and no password |
| POST | `/bots/{id}/token` | MANAGE_SERVER (and above the bot's roles) | New token → `{bot, token}`; the old token stops working |
| DELETE | `/bots/{id}/token` | MANAGE_SERVER (and above the bot's roles) | Revokes the token → 204 |
| GET | `/apps` | MANAGE_SERVER | `{apps: [AdminApp], roles: [{id, name, color, position}]}`: every app of the catalog and the roles app permissions can be granted to (all but administrator roles) |
| POST | `/apps/{app}/install` | MANAGE_SERVER | → `201 {app: AdminApp}` with default settings; `409 app_installed` |
| PATCH | `/apps/{app}` | MANAGE_SERVER | `{enabled?, settings?, grants?: {permission: [role_id]}}` → `{app: AdminApp}`; `grants` replaces the roles of the listed permissions |
| DELETE | `/apps/{app}` | MANAGE_SERVER | Uninstalls the app and deletes its data → 204 |
| GET | `/federation` | MANAGE_SERVER | `{server: {server_id, name, url, fingerprint}, peers: [Peer]}` |
| POST | `/federation/preview` | MANAGE_SERVER | `{url}` → `{server_id, name, url, fingerprint}` of the other server (nothing is saved) |
| POST | `/federation/peers` | MANAGE_SERVER | `{url, fingerprint, trust_inbound, default_role_id?, require_approval}` → `201 Peer`; the fingerprint must match the preview |
| PATCH | `/federation/peers/{id}` | MANAGE_SERVER | `{trust_inbound, default_role_id, require_approval}` → Peer |
| POST | `/federation/peers/{id}/refresh` | MANAGE_SERVER | `{fingerprint}` (empty string or the new fingerprint) → `{peer, key_changed, fingerprint}` |
| DELETE | `/federation/peers/{id}` | MANAGE_SERVER | 204; signs out the peer's users |

Backups made in the admin panel contain the database dump (`pg_dump`
custom format, verified with `pg_restore --list`), `manifest.json` and
`SHA256SUMS` in the same layout as `scripts/backup.sh`; restoring stays a
CLI task (`scripts/restore.sh`). The signed dump link
(`GET /api/backups/{name}/dump?exp=&sig=`) needs no bearer token, like file
downloads.

Schedule: `{enabled, interval_hours: 1-168, hour: 0-23, keep: 1-100, target:
none|s3|webdav, remote_keep: 0-1000 (0 keeps all), s3: {endpoint, region,
bucket, prefix, access_key, path_style}, webdav: {url, username}, updated_at}`.
Runs are aligned to `hour` in the server's time zone (`TZ`): every
`interval_hours` from that hour, the first one after the schedule was saved.
A run creates a backup of kind `scheduled` (source `schedule`), deletes the
oldest scheduled backups beyond `keep`, uploads the new one as
`<prefix><name>.tar` (S3, signature V4, single PUT up to 5 GiB) or
`<url><name>.tar` (WebDAV, the folder is created if missing) and deletes
remote copies beyond `remote_keep`. The archive holds the backup directory
(`database.dump`, `manifest.json`, `SHA256SUMS`). The secret key and the
WebDAV password are encrypted with a key derived from `ENCRYPTION_KEY` and
never returned; omit them (or send null) to keep the stored values.

ScheduleView: `{schedule, has_s3_secret_key, has_webdav_password, state:
{last_run_at, last_backup?, last_success_at, last_error?, last_upload_at,
last_upload_error?}, running, next_run_at, time_zone, available}`.

### Server settings

| Key | Type | Default |
|---|---|---|
| `server.name`, `server.description`, `server.default_locale` | string | `Helium`, empty, `en` (changes publish `server.update`) |
| `registration.mode` | `closed` \| `invite` \| `open` | from `.env` |
| `registration.require_approval` | bool | `true` |
| `registration.default_role` | `user` \| `guest` | `user` |
| `security.mfa_required_for_admins` / `security.mfa_required_for_all` | bool | `true` / `false` |
| `security.passkeys_enabled` | bool | `true` |
| `security.password_min_length` | 12-128 | 12 |
| `security.session_ttl_hours` / `security.session_idle_timeout_hours` | int | 720 / 168 |
| `security.ban_ip_on_ban` | bool | `false` |
| `guests.default_ttl_hours` | int | 24 |
| `uploads.*`, `retention.*`, `link_previews.enabled`, `voice.*`, `video.*` | see migration 000002 | |
| `updates.check_enabled` / `updates.check_interval_hours` | bool / int | from `.env` |
| `moderation.word_filter_enabled` | bool | `false` |
| `moderation.blocked_words` | list of up to 500 words or phrases (1-64 characters each) | empty |
| `dashboard.banner_interval_seconds` | 0 (only by hand) or 3-120 | 6 |

Values from `.env` (registration mode, upload limit, encryption, ClamAV,
link previews, update checks) are copied into the database on the first
start only; afterwards the admin UI is authoritative.

## Domain and HTTPS certificate

The server obtains and renews the HTTPS certificates; Caddy fetches them
during the TLS handshake from the internal listener (`HELIUM_INTERNAL_ADDR`,
port 8081, `GET /internal/tls/certificate?server_name=` → PEM chain + key or
`204`; not reachable through Caddy). See the architecture document,
section 8.2, for the design.

| Method | Path | Permission | Description |
|---|---|---|---|
| GET | `/.well-known/acme-challenge/{token}` | none | HTTP-01 answers for Let's Encrypt (Caddy proxies only this path on port 80) |
| GET | `/api/admin/domain` | Administrator | `{status, env_domain, impact, oidc}` (below) |
| POST | `/api/admin/domain/certificates` | Administrator | `{domain, source: "letsencrypt"\|"self_signed"\|"custom", certificate?, private_key?}` (PEM, `custom` only; body up to 256 KiB) → Job. Let's Encrypt runs in the background: `202` with `state: "running"`, follow it via `GET /api/admin/domain` (`status.job`). Self-signed and custom finish at once (`200`) |
| DELETE | `/api/admin/domain/certificates/{domain}` | Administrator | `204`; deletes a prepared or previous domain's certificate (`409 tls_domain_in_use` for the current domain) |
| POST | `/api/admin/domain/switch` | Administrator | `{domain}` → `202 {domain, public_url, restarting: true}`. Needs a stored, unexpired certificate for the domain (`422 tls_certificate_missing`, `409 tls_domain_unchanged`). The server restarts about half a second later |

`status`: `{domain, public_url, previous_domain?, public_ip, mode (source
used for renewals), acme_directory, acme_test_ca, certificates: [Certificate],
renewal?: {last_attempt?, last_success?, last_error?: Problem, failures,
next_attempt?}, job?: Job}`. Certificate: `{domain, role: "current" |
"previous" | "prepared", source, issuer, names, not_before, not_after,
trusted (verifies against the system roots), fingerprint_sha256,
certificate_pem, created_at}`. `impact` counts what a domain change touches:
`{passkeys, passkey_users, federation_peers, webhooks, push_devices}`.
`env_domain` is `HELIUM_DOMAIN` from `.env`.

Job: `{id, domain, source, state: "running" | "succeeded" | "failed", step?:
"dns" | "proxy" | "account" | "challenge" | "finalize", error?: Problem,
warnings?: [{code, values?}], certificate?: Certificate, started_at,
finished_at?}`. Problem: `{code, detail?}` with codes `dns_no_record`,
`proxy_unreachable`, `acme_challenge_failed`, `acme_rate_limited`,
`acme_timeout`, `acme_unreachable`, `acme_failed`, `internal_error`;
`detail` is the CA's message. Warnings: `dns_mismatch` (values: the
addresses the name resolves to), `untrusted`, `expires_soon` (value: date).
Only one Let's Encrypt job runs at a time (`409 tls_busy`).

Errors: `422 validation_failed` (field `domain` or `source`), `422
tls_domain_not_public` (Let's Encrypt
for `localhost`, IP addresses or private names), `422
tls_certificate_invalid`, `tls_key_invalid`, `tls_key_mismatch`,
`tls_name_mismatch`, `tls_certificate_expired` (own certificate).

Audit: `tls.certificate.issued`, `tls.certificate.renewed` (system),
`tls.certificate.deleted`, `server.domain_changed`.

## Users

| Method | Path | Response |
|---|---|---|
| GET | `/api/users` | `{users: [UserView]}`: all active users |
| GET | `/api/users/{id}` | `{user: UserView, voice_channel_id}` (`voice_channel_id` only if the viewer can see that channel) |

`UserView` = `{id, username, display_name, avatar_url, status_text,
social_links, is_guest, role_ids, presence: online|idle|dnd|offline,
timeout_until?}`. Users with the `invisible` preference appear `offline`.
`timeout_until` is set while the user is timed out.

### Social links

`social_links` is an object that maps a platform to the account the user
entered. `PATCH /api/users/me` with `social_links` replaces all links; empty
values remove a platform. Values are validated and stored in canonical form
(`422 validation_failed` with `field: social_links.<platform>` otherwise):

| Key | Accepted input | Stored value | Link built by the client |
|---|---|---|---|
| `battlenet` | BattleTag `Name#1234` | as entered | – (copy) |
| `steam` | profile URL, SteamID64 or custom profile name | SteamID64 or custom name | `steamcommunity.com/profiles/<id>` or `/id/<name>` |
| `epic` | display name | as entered | – (copy) |
| `riot` | Riot ID `Name#TAG` | as entered | – (copy) |
| `ea` | EA ID | as entered | – (copy) |
| `ubisoft` | Ubisoft name | as entered | – (copy) |
| `xbox` | gamertag (optional `#1234` suffix) | as entered | – (copy) |
| `playstation` | online ID | as entered | – (copy) |
| `nintendo` | friend code, with or without `SW-` and separators | `SW-1234-5678-9012` | – (copy) |
| `discord` | user name, optional leading `@` | lower case | – (copy) |
| `twitch` | channel URL or name | channel name | `twitch.tv/<name>` |
| `youtube` | channel URL, `@handle` or handle | `@handle` | `youtube.com/@handle` |

## Channels (`/api/channels`)

Channels are `category`, `text` or `voice`. Categories are top level; other
channels can be nested below a category or another voice channel
(sub-channels, depth ≤ 8). A channel is visible if the user has VIEW_CHANNEL
in it and in all its parents. Every channel view carries the viewer's
effective `permissions` in that channel and `private: true` when the
"everyone" overwrites hide it (itself or through a parent), see
[architecture 8.4](architecture.md#84-authorization-rbac).

MANAGE_CHANNELS can be allowed per category or channel: such members create,
edit, sort and delete channels there, but not at the top level and not the
AFK flag (both need it server-wide).

| Method | Path | Permission | Body / Response |
|---|---|---|---|
| GET | `/api/channels` | – | `{channels: [ChannelView]}` (visible tree) |
| POST | `/api/channels` | MANAGE_CHANNELS (in the parent, or server-wide for top level and `is_afk`); temporary: CREATE_TEMP_CHANNELS | ChannelRequest → `201 ChannelView` |
| GET | `/api/channels/{id}` | visible | ChannelView |
| PATCH | `/api/channels/{id}` | MANAGE_CHANNELS, or owner of a temporary channel; a new parent needs MANAGE_CHANNELS there (server-wide for the top level); `is_afk` needs it server-wide | ChannelRequest (all optional) → ChannelView |
| DELETE | `/api/channels/{id}` | MANAGE_CHANNELS in the channel and every channel below it (`403 channel_subtree` otherwise), or owner of a temporary channel | 204; sub-channels are deleted too |
| PUT | `/api/channels/positions` | MANAGE_CHANNELS in every listed channel; a channel that changes its parent also needs it in the new parent (server-wide for the top level) | `{items: [{id, parent_id, position}]}` (drag and drop) → 204. Text channels cannot contain channels, categories cannot be nested (422) |
| GET | `/api/channels/{id}/overwrites` | MANAGE_CHANNELS in the channel | `{overwrites: [Overwrite], inherited: [{channel_id, name, kind, overwrites: [Overwrite]}]}`; `inherited` lists the parents, root first |
| PUT | `/api/channels/{id}/overwrites` | MANAGE_CHANNELS in the channel and MANAGE_ROLES | `{overwrites: [Overwrite]}` replaces all overwrites (max 100, one per target, empty ones are dropped) → 204. Only channel-scoped bits (17-30, MANAGE_CHANNELS and the moderation bits except BAN_MEMBERS) are accepted (422 otherwise). Non-administrators can only change bits they hold in the channel (`403 permission_escalation`) and cannot take VIEW_CHANNEL or MANAGE_CHANNELS away from themselves (`400 self_lockout`) |
| GET | `/api/channels/{id}/voice` | visible | `{voice_states: [VoiceState]}` |

Overwrite: `{role_id, allow, deny}`, `{user_id, allow, deny}` or
`{everyone: true, allow, deny}` (applies to every member before the role and
member overwrites of the same channel).

ChannelRequest: `{kind, name, parent_id?, topic?, position?, temporary?,
is_afk?, max_participants? (1-1000), password? ("" removes it), audio_bitrate?
(16000-voice.max_bitrate), audio_stereo?, audio_music_mode?, video_enabled?,
e2ee_enabled?, force_push_to_talk?, slowmode_seconds? (0-21600),
retention_days?, clear_parent?, clear_max_participants?,
clear_retention_days?}`. Voice options are only valid for voice channels.
Channel passwords are stored as Argon2id hashes; ChannelView only reports
`has_password`.

Temporary channels are voice channels created by members with
CREATE_TEMP_CHANNELS (`voice.temp_channels_enabled`, at most
`voice.max_temp_channels_per_user` per user). They are deleted 60 seconds
after the last participant left (or 60 seconds after creation if nobody
joined).

## Messages

| Method | Path | Body / Response |
|---|---|---|
| GET | `/api/channels/{id}/messages?before=&after=&around=&limit=` | `{messages: [MessageView]}`, newest first (max 100) |
| POST | `/api/channels/{id}/messages` | `{content, reply_to_id?, attachment_ids?, nonce?}` → `201 MessageView` |
| POST | `/api/channels/{id}/ack` | `{message_id}` → 204 (marks read, resets mentions) |
| GET | `/api/messages/{id}` | MessageView |
| PATCH | `/api/messages/{id}` | `{content}` (author only) → MessageView |
| DELETE | `/api/messages/{id}` | 204 (author, or MANAGE_MESSAGES in the channel; audited) |
| PUT | `/api/messages/{id}/reactions/{emoji}` | 204: adds the caller's reaction (emoji percent-encoded as UTF-8) |
| DELETE | `/api/messages/{id}/reactions/{emoji}` | 204: removes the caller's reaction |
| GET | `/api/messages/{id}/replies?after=&limit=` | `{message, replies: [MessageView]}`: the thread of a message, replies oldest first (max 100) |
| PUT / DELETE | `/api/messages/{id}/pin` | MessageView: pins or unpins (MANAGE_MESSAGES in channels, any participant in DMs; max 50 per conversation, `400 pin_limit`) |
| GET | `/api/channels/{id}/pins` | `{messages}`: pinned messages, latest pin first |
| GET | `/api/channels/{id}/media?before=&kind=all&limit=` | `{items: [{message_id, author_id, created_at, attachment}]}`: attachments of up to `limit` messages (default 30, max 50), newest first; images and videos only unless `kind=all`; `before` is a message id |
| GET | `/api/search?q=&channel_id=&author_id=&before=&limit=` | `{messages}`: full-text search over visible channels and own DMs |
| GET | `/api/read-states` | `{read_states: [{channel_id \| dm_id, last_read_message_id, last_message_id, unread_count (≤100), mention_count}]}` |
| GET | `/api/dms` | `{dms: [{id, user_id, last_message_at, peer_last_read_message_id?}]}` |
| POST | `/api/dms` | `{user_id}` → `201` (created) or `200 {id, user_id, last_message_at}` (needs DIRECT_MESSAGES) |
| GET / POST | `/api/dms/{id}/messages` | Same as channel messages |
| POST | `/api/dms/{id}/ack` | `{message_id}` → 204 |
| GET | `/api/dms/{id}/pins`, `/api/dms/{id}/media` | Same as for channels |

MessageView: `{id, channel_id | dm_id, author_id, webhook_id?, author_name?,
kind: default|system|call, content, reply_to_id, mentions_everyone, mentions: [user_id], mention_roles: [role_id], attachments:
[{id, name, mime_type, size, width?, height?, url}], embeds: [{url, title,
description, site_name, image_url}], reactions: [{emoji, user_ids}],
reply_count, pinned_at, pinned_by, created_at, edited_at, nonce?, app?}`.
`app` = `{id, data}` marks a message created by an app (Pen & Paper dice
rolls: `id` `pen-and-paper`, `data` RollData); its `content` is a Markdown
fallback text, and it cannot be edited (`403 message_not_editable`).
`reactions` are ordered by the first use of each emoji, `user_ids` by the time
of the reaction. `reply_count` counts the visible replies; sending or deleting
a reply publishes `message.updated` for the replied-to message. Pinning and
unpinning publish `message.updated` and are audited in channels; deleting a
message unpins it. Deleted messages are left out of all lists.

Read receipts: `read_receipts` (user, default on) shares how far the user has
read direct messages. Only while both participants have it on, `GET /api/dms`
and `ready` carry `peer_last_read_message_id`, and acks and sent messages
publish `dm.read` to the other participant.

Content rules: up to 4000 characters of Markdown (rendered and sanitised by
the client), control characters are removed. Mentions are written as
`<@user-id>`; `@everyone` requires MENTION_EVERYONE. Roles are mentioned as
`<@&role-id>`: roles with `mentionable` by every sender, other roles only with
MENTION_EVERYONE; `mention_roles` lists the roles a message really mentions
(none in direct messages and in copies of another server's channel). Members
of these roles who can see the channel count as mentioned (mention counter,
Web Push), except the author; clients highlight the message for them. Edits
update `mentions` and `mention_roles` but notify nobody. Mentions inside code
spans or blocks are ignored. Sending needs SEND_MESSAGES (and ATTACH_FILES for
attachments); slow mode applies unless the sender has BYPASS_CHANNEL_LIMITS
(`429 slowmode` with `retry_after`). Messages are rate limited per user.
Reactions are single Unicode emojis (pictographs with optional skin tone,
keycaps, flags and ZWJ sequences) or custom emojis written as `c:<emoji-id>`
(`422 validation_failed` with `field: emoji` otherwise). Custom emojis appear in
message content as `<:name:emoji-id>`; the client renders them as images. Adding one needs SEND_MESSAGES in channels or DIRECT_MESSAGES in
conversations; removing one's own reaction only needs access to the message.
A message holds at most 20 different emojis (`400 reaction_limit`); repeated
calls that change nothing return 204 without an event. Reactions are rate
limited per user.
Link previews are added asynchronously (`message.updated`) when
`link_previews.enabled` is on and the sender has EMBED_LINKS; URLs in angle
brackets (`<https://…>`) are not previewed. Offline recipients of DMs and
mentions (also through a role) receive a Web Push notification, and so do offline channel members
whose notification level for the channel is `all` (kind `message`).

### Notification settings

| Method | Path | Body | Response |
|---|---|---|---|
| PUT | `/api/channels/{id}/notifications` | `{level?: default\|all\|mentions\|none, muted, muted_until?}` | NotificationOverride |
| PUT | `/api/dms/{id}/notifications` | `{muted, muted_until?}` | NotificationOverride |

NotificationOverride is `{channel_id \| dm_id, level, muted, muted_until}`.
`level` decides which messages of a channel notify: `default` (mentions of
the user or their roles and `@everyone` in the app, mentions as Web Push), `all`
(every message), `mentions` (mentions of the user or their roles, no
`@everyone`) or `none`. `muted` silences the conversation
until `muted_until` (an RFC 3339 time in the future) or, without it, until the
user unmutes it. The default setting (`level: default`, not muted) removes the
override. Both calls need access to the conversation and publish
`notifications.updated` to the user's sessions.

QuietHours is `{enabled, start, end, days, timezone}`: a daily window in
minutes after midnight (0-1439, `start` ≠ `end`; the window may pass
midnight) on the weekdays in the `days` bit mask (bit 0 Monday … bit 6
Sunday, the day the window starts; 1-127) in an IANA `timezone`. Defaults:
disabled, 22:00-07:00, every day, UTC.

Web Push respects these settings on the server: nothing is sent while the
user is in do not disturb or within the quiet hours, nor for a muted
conversation or the level `none`. The client applies the same rules to
in-app sounds and desktop notifications.

Word filter: while `moderation.word_filter_enabled` is on, new and edited
messages that contain an entry of `moderation.blocked_words` are refused with
`422 blocked_word`. Entries match whole words or phrases, case-insensitively;
`*` at the start or end of an entry matches any word beginning or ending
(`spam*`). Members with MANAGE_MESSAGES server-wide or in the channel are not
filtered.

## Custom emojis (`/api/emojis`)

| Method | Path | Permission | Body / Response |
|---|---|---|---|
| GET | `/api/emojis` | any user | `{emojis: [{id, name, url}]}`, sorted by name |
| POST | `/api/emojis?name=` | MANAGE_SERVER | multipart, field `file` (PNG, JPEG, GIF or WebP, ≤ 2 MiB) → `201 {id, name, url}` |
| PATCH | `/api/emojis/{id}` | MANAGE_SERVER | `{name}` → `{id, name, url}` |
| DELETE | `/api/emojis/{id}` | MANAGE_SERVER | 204; also removes all reactions with this emoji |

Names have 2-32 lowercase letters, digits or underscores and are unique. The
image is scaled down to fit 128 × 128 pixels and stored as WebP (first frame
of animations). A server has at most 200 custom emojis. Every change is
audited and publishes `emojis.update`. The signed `url` is valid for at least
one hour; clients reload the list to renew it.

## Branding (server icon and dashboard banners)

| Method | Path | Permission | Body / Response |
|---|---|---|---|
| GET | `/api/branding/icon/{file_id}` | none | The server icon (WebP). Public, because the sign-in page and the browser tab show it; only the current icon is served. `Cache-Control: immutable`: a new icon gets a new path |
| PUT | `/api/admin/branding/icon` | MANAGE_SERVER | multipart, field `file` (PNG, JPEG, GIF or WebP, ≤ 5 MiB) → `{icon_url}`. Scaled to fit 512 × 512 pixels, stored as lossless WebP (first frame of animations); the previous icon is deleted |
| DELETE | `/api/admin/branding/icon` | MANAGE_SERVER | 204; the Helium logo is shown again |
| GET | `/api/banners` | any user | `{banners: [Banner], interval_seconds}` in display order |
| POST | `/api/admin/banners?title=&text=&link_url=` | MANAGE_SERVER | multipart, field `file` (PNG, JPEG, GIF or WebP, ≤ 15 MiB) → `201 Banner` |
| PATCH | `/api/admin/banners/{id}` | MANAGE_SERVER | `{title, text, link_url}` (all three are replaced; empty or null = none) → Banner |
| PUT | `/api/admin/banners/{id}/image` | MANAGE_SERVER | multipart, field `file` → Banner with the new image; the old image is deleted |
| PUT | `/api/admin/banners/order` | MANAGE_SERVER | `{ids}` (every banner exactly once) → `{banners, interval_seconds}` |
| DELETE | `/api/admin/banners/{id}` | MANAGE_SERVER | 204 |

Banner: `{id, image_url, width, height, title, text, link_url}`. The title has
at most 80 characters, the text at most 200 (line breaks allowed), the link is
an `http(s)` address without user info or a path inside the app that starts
with a single `/`. A dashboard has at most 10 banners (`400 banner_limit`).
Banners up to 2400 × 1200 pixels keep their format (animated GIFs stay
animated) without metadata; larger ones are scaled down and stored as JPEG, or
as lossless WebP when they have transparent pixels. The signed `image_url` is
valid for at least one hour; clients reload the list to renew it.

The server icon file id is kept in the internal setting `server.icon_file_id`.
Icon and banner uploads are stored even while `uploads.enabled` is off and do
not count against quotas. Every change is audited (`server.icon_changed`,
`server.icon_removed`, `banner.created`, `banner.updated`, `banner.reordered`,
`banner.deleted`) and publishes `server.update` or `banners.update`.

## Events (`/api/events`)

| Method | Path | Body / Response |
|---|---|---|
| GET | `/api/events?from=&to=` | `{events: [EventView]}`: events overlapping `[from, to)` (RFC 3339; default yesterday to 90 days ahead, at most 400 days), by start time |
| POST | `/api/events` | EventRequest → `201 EventView` (members with SEND_MESSAGES; not guests) |
| GET | `/api/events/{id}` | EventView |
| PUT | `/api/events/{id}` | EventRequest → EventView (creator, or MANAGE_CHANNELS) |
| DELETE | `/api/events/{id}` | 204 (creator, or MANAGE_CHANNELS) |
| PUT | `/api/events/{id}/rsvp` | `{status: going\|maybe\|declined}` → EventView |
| DELETE | `/api/events/{id}/rsvp` | EventView: removes the caller's answer |

EventRequest = `{title (1-100), description? (≤ 2000), location? (≤ 200),
channel_id?, starts_at, ends_at?, remind_minutes? (0-10080, default 15)}`.
Times are rounded down to the minute; `ends_at` lies after `starts_at` and at
most 14 days later. New events cannot start more than an hour in the past.
EventView = `{id, title, description, location, channel_id, starts_at,
ends_at, remind_minutes, created_by, created_at, updated_at, rsvps: [{user_id,
status}]}`.

An event with `channel_id` is visible to the viewers of that channel only;
other events are visible to everyone. The creator answers `going`
automatically. Creating, changing and deleting events is audited. Changes
publish `event.updated` (or `event.deleted`) to everyone who can see the
event. `remind_minutes` before the start (0: at the start), members who
answered `going` or `maybe` receive `event.reminder`, or a Web Push
notification while offline. Changing the start or the reminder time re-arms
the reminder.

## Integrations

Webhook: `{id, channel_id, name, created_by, created_at, last_used_at}`.
Bot: `{user_id, username, display_name, account_status, has_token,
created_by, created_at, last_used_at}`. Secrets are 256-bit random values,
stored as SHA-256 hashes and shown once; bot tokens start with `hlmb_`.

| Method | Path | Body / Response |
|---|---|---|
| POST | `/api/webhooks/{id}/{token}[?wait=true]` | `{content}` or `{text}` (Slack style), optional `username` (1-32 characters, replaces the webhook's name) → 204, or `200 MessageView` with `wait=true`. No bearer token; 404 for an unknown webhook or a wrong token, 30 messages per minute per webhook |

Webhook messages have `author_id: null`, `webhook_id` and `author_name`.
They may mention users (`<@user_id>`, who are notified as usual) and roles
that allow mentions (`<@&role_id>`) but not everyone, and the word filter does
not apply. They post only into text
channels.

Bot accounts are users with `is_bot: true` in the directory and in
`/api/users/me`. With `Authorization: Bot <token>` they may call:
`GET /api/users/me`, `GET /api/users[/{id}]`, `GET /api/channels[/{id}]`,
`GET`/`POST /api/channels/{id}/messages` and `/api/dms/{id}/messages`,
`GET /api/channels/{id}/pins` and `/api/dms/{id}/pins`, `GET`/`POST /api/dms`,
`GET`/`PATCH`/`DELETE /api/messages/{id}`, `GET /api/messages/{id}/replies`,
`PUT`/`DELETE /api/messages/{id}/reactions/{emoji}`, `POST /api/files` and
`GET /api/emojis`. Anything else answers `403 bot_forbidden`; the WebSocket
does not accept bot tokens. Roles, channel permissions and rate limits apply
as for people. Bots have no password (`400 invalid_bot` when one is set)
and cannot sign in interactively.

## Federation

Helium servers can trust each other like domains in a directory forest:
users of a trusted server sign in with their account there and get an
account of their own here. Server-to-server traffic uses HTTPS and Ed25519
signatures; the browser carries the sign-in between the servers.

**Connecting.** An administrator enters the other server's address
(`POST /api/admin/federation/preview`), compares the fingerprint with the
other administrator and adds the server. The connection stays `pending`
until the other side added this server as well; the first signed exchange
from either side activates it on both. Each side decides on its own whether
the other server's users may sign in here (`trust_inbound`): set on one side
it is a one-way trust, on both sides a two-way trust. Trust is not
transitive: only a server's own members (not guests, bots or users of
further servers) can sign in elsewhere.

Peer: `{id, server_id, name, url, fingerprint, status: pending|active,
trust_inbound, remote_trusts_us, trust: both|inbound|outbound|none,
default_role_id, require_approval, remote_version, reachable, online_users,
here_online, accounts, last_seen_at, last_error, activated_at, created_at}`.
`trust` is seen from this server (`inbound`: the peer's users sign in here).
`last_error` is null or `not_added` (the other side has not added this
server yet), `remote_removed` (it removed this server: the connection went
back to `pending` and the peer's users were signed out), `unreachable`,
`invalid_response` or `bad_signature`. A peer counts as `reachable` when the
last successful exchange is less than three minutes old.

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/api/federation/info` | – | `{protocol: 1, server_id, name, url, public_key}` (Ed25519, base64url) |
| GET | `/api/federation/servers` | Bearer | Active connections for the dashboard: `[{id, server_id, name, url, trust, reachable, online_users, here_online, last_seen_at}]` |
| GET | `/api/federation/authorize?server=&state=` | Bearer | Consent page data: `{server: {server_id, name, url}, trusts_us, user_allowed, cancel_url}` |
| POST | `/api/federation/authorize` | Bearer | `{server, state, nonce}` → `{redirect}`: the peer's callback with a one-time code |
| POST | `/api/federation/v1/sync` | Signed | `{name, trusts_you, online_users, version, user_ids}` → `{name, trusts_you, online_users, version, inactive_user_ids}` |
| POST | `/api/federation/v1/token` | Signed | `{code}` → `{audience, nonce, issued_at, mfa, user: {id, username, display_name, locale}}` |

**Sign-in.** The login page lists the servers whose users may sign in here
(`/api/auth/config` → `federation`). For a user of server B signing in on
server A:

1. `GET A/api/auth/federation/start?server=<peer id>` stores a state (Redis
   `fed:login:<state>`, 10 minutes) bound to the browser by the cookie
   `helium_fed` (HttpOnly, `SameSite=Lax`, path `/api/auth/federation`) and
   redirects to `B/federation/authorize?server=<A's server id>&state=&nonce=`.
2. The web app on B signs the user in if needed (password, passkey, SSO,
   second factor) and asks for consent. `POST B/api/federation/authorize`
   stores a one-time code (Redis, 2 minutes) for A and returns
   `A/api/auth/federation/callback?code=&state=`. Cancelling goes to the same
   callback with `error=access_denied`.
3. A checks state, cookie and nonce, redeems the code at
   `B/api/federation/v1/token` with a signed request and receives the
   identity. It finds the account by `(home_server_id, home_user_id)` or
   creates one (a free user name derived from the remote one, the peer's
   default role or User, `pending_approval` when the peer requires
   approval) and signs it in with `auth_method` `federation`.
4. When B confirmed a second factor in the session that gave consent, the
   new session on A counts as verified by a second factor. Otherwise A asks
   for its own second factor if the account has one; federated accounts
   cannot enroll one, use a password or passkey, or link SSO identities
   here (`federation_login_required`, `federated_account`).

Errors end on `/login#error=<code>`: `federation_unknown_server`,
`federation_untrusted`, `federation_login_expired`, `federation_denied`,
`federation_unreachable`, `federation_not_home_user`, `account_pending`,
`account_disabled`, … Users carry `home_server_id` (null for this server's
own members) in `/api/users/me`, the directory and admin user lists.

**Synchronisation.** Every minute (and right after a change) each server
sends `sync` to its peers: its name, its public `url`, whether it trusts the
peer, its online user count and version, and the ids of the peer's users that
have sessions here. When the `url` differs from the stored address (the peer
changed its domain), the receiver fetches `/api/federation/info` from the new
address and stores it only if the server ID and key are the same (audit
`federation.peer.url_changed`). The answer carries the same data of the peer and names the users that
may no longer sign in at home (deleted, disabled, banned, pending or now a guest);
their sessions here are revoked at once. Withdrawing trust or
removing a peer revokes the sessions of all its users immediately; a server
that was removed on the other side goes back to `pending` and does the same.
Accounts stay, so users keep their messages when trust is restored.

**Signed requests.** Each server derives an Ed25519 key from
`ENCRYPTION_KEY` (HKDF purpose `helium/v1/federation-ed25519`); its
fingerprint is the first 16 bytes of the SHA-256 of the public key in eight
groups of four hex digits. Requests carry `Helium-Server` (sender server
id), `Helium-Audience` (receiver server id), `Helium-Timestamp` (Unix
seconds, at most 5 minutes off), `Helium-Nonce` (single use, kept in Redis)
and `Helium-Signature` (base64url) over

```text
helium-federation-v1 request
{METHOD}
{path}
{sender server id}
{audience server id}
{timestamp}
{nonce}
{hex SHA-256 of the body}
```

Answers, errors included, are signed over `helium-federation-v1 response`,
the status code, the request nonce, the timestamp and the body hash, so a
sender only acts on answers of the peer it called. Redirects are never
followed, and the peer's address must match the `url` it reports.

## Shared channels

Text channels can be shared between connected servers (federation peers
with status `active`). Sharing does not depend on sign-in trust. The
server that owns a channel (the host) keeps the authoritative copy; a server
that accepts it (a subscriber) gets a local text channel of its own with the
same message ids.

- Members of the host write as usual. Every change of a message in a shared
  channel gets a change number (`messages.share_seq`, set by a database
  trigger under a per-channel advisory lock, so numbers follow commit
  order). The host sends the current state of changed messages, in batches
  of 50, to each subscriber that accepted the channel; a worker retries
  failed deliveries every 30 seconds.
- Members of a subscriber write in their copy. The subscriber checks its own
  permissions and slow mode, forwards the message (with a UUIDv7 id chosen
  by the subscriber) to the host, where the host's slow mode, word filter
  and timeouts apply too, and stores it once the host accepted it. Edits, deletions and reactions are forwarded the same way. Errors of
  the host (`timed_out`, `slowmode`, `rate_limited`, word filter, …) reach
  the member unchanged; `502 shared_channel_host_unreachable` when the host
  cannot be reached.
- Authors of other servers become accounts with `account_status: remote`
  (`is_remote: true` in the directory) that cannot sign in and are left out
  of member lists, user counts and DM pickers. They are identified by their
  home server and their id there, so every server maps a person to the same
  account; signing in with federation later turns that account into a
  normal one. Avatars and display names are copied.
- Exchanged: messages, replies, edits, deletions, Unicode reactions,
  attachments (copied as files of the receiving server) and mentions
  (mapped to the local accounts). Custom emojis of one server appear as
  `:name:` on the other; custom emoji reactions stay local and are refused
  in copies. Pins, read state and notification settings stay on each server.
- Moderation: moderators of the host delete any message and can time out
  authors of other servers (their requests are then refused with
  `timed_out`). Moderators of a subscriber delete messages of their own
  members everywhere; other messages they delete only in their copy, and
  those stay deleted there.
- When the host stops sharing (or the connection is removed), the copy stays
  readable but refuses new messages with `403 shared_channel_unavailable`.

Channel views carry `federation`: null, or `{host: {server_id, name} | null,
available, servers: [{server_id, name}]}`. `host` is set for copies;
`servers` lists the subscribers of a channel of this server.

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/api/admin/federation/peers/{id}/shares` | MANAGE_SERVER | `{channel_id}` → `201` share: offers a text channel of this server to the peer (`409 shared_channel_exists`, `409 federation_not_active`) |
| DELETE | `/api/admin/federation/shares/{id}` | MANAGE_SERVER | Stops sharing; the peer keeps its copy read-only |
| POST | `/api/admin/federation/links/{id}/accept` | MANAGE_SERVER | `{name, parent_id}` → link: creates the local copy with the host's latest 50 messages (`409 shared_channel_withdrawn`) |
| POST | `/api/admin/federation/links/{id}/leave` | MANAGE_SERVER | Deletes the local copy and its messages; the offer stays and can be accepted again |

`GET /api/admin/federation` also returns `shares: [{id, channel_id,
channel_name, peer_id, subscribed, last_delivered_at, last_error,
created_at}]` (`last_error`: a peer error state or an API error code) and
`links: [{id, server_id, server_name, remote_channel_id, remote_name,
remote_topic, offered, channel_id, accepted_at, created_at}]` (`offered:
false` once the host stopped sharing; links that were never accepted then
disappear).

**Protocol.** The minute `sync` carries `channels: {offered: [{id, name,
topic}], subscribed: [channel ids]}` in both directions: the channels a
server offers to the peer and the peer channels it has accepted, so offers
and subscriptions heal after lost requests. Users in messages are keys into
a `users` map of `{server_id, user_id, username, display_name, is_bot,
avatar}` (the home identity); a host only accepts authors whose `server_id`
is the sending server. Files are `{id, name, mime_type, size, width,
height, sha256}`.

| Method | Path | Body → answer |
|---|---|---|
| POST | `/api/federation/v1/channels/subscribe` | `{channel_id}` → `{name, topic, history}` (the latest 50 messages); delivery starts after them |
| POST | `/api/federation/v1/channels/unsubscribe` | `{channel_id}` |
| POST | `/api/federation/v1/channels/events` | Host → subscriber: `{channel_id, users, messages: [{id, seq, author, author_name, content, reply_to_id, mentions_everyone, created_at, edited_at, deleted_at, attachments, reactions: [{emoji, users}]}]}` → `{applied}` |
| POST | `/api/federation/v1/channels/send` | `{channel_id, id, author, users, content, reply_to_id, mentions_everyone, attachments}` → `{users, message}`; repeating an id returns the stored message |
| POST | `/api/federation/v1/channels/edit` | `{channel_id, id, author, users, content, mentions_everyone}` |
| POST | `/api/federation/v1/channels/delete` | `{channel_id, id, actor, users}`: only messages of the sender's own members |
| POST | `/api/federation/v1/channels/react` | `{channel_id, id, user, users, emoji, add}` |
| POST | `/api/federation/v1/files` | `{id}` → file content. Only attachments of channels shared with the caller, avatars of their authors and attachments the caller forwarded (10 minutes). The answer is signed over the file's SHA-256 instead of the body hash |

## Files

| Method | Path | Body / Response |
|---|---|---|
| POST | `/api/files` | multipart, field `file` → `201 {id, name, mime_type, size, width?, height?, url, expires_at}` (needs ATTACH_FILES) |
| GET | `/api/files/{id}?exp=&sig=` | File content (no bearer token; the signed URL is the capability). Supports range requests |

An upload must be attached to a message within 24 hours, otherwise it is
deleted. Errors: `413 file_too_large`, `413 quota_exceeded`,
`507 server_quota_exceeded`, `415 file_type_blocked`, `422 invalid_image`,
`422 file_infected`, `503 scan_unavailable` (ClamAV enabled but unreachable:
uploads fail closed).

## Voice and push

| Method | Path | Response |
|---|---|---|
| GET | `/api/voice/ice-servers` | `{ice_servers, expires_at}`: STUN/TURN with fresh credentials (for P2P calls) |
| GET | `/api/push/key` | `{public_key}`: VAPID application server key |
| POST | `/api/push/subscriptions` | Browser `PushSubscription` JSON `{endpoint, keys: {p256dh, auth}}` → 204 |
| DELETE | `/api/push/subscriptions` | `{endpoint}` → 204 |

Push payloads are JSON `{title, body, url, tag, kind: dm|mention|message|missed_call|event}`.
`url` is the app path to open, such as `/channels/{id}?message={id}` or
`/dms/{id}?message={id}`. See [Notification settings](#notification-settings)
for when a push is sent.

### Mobile and desktop apps

The apps in `clients/` load the server's own web app; these endpoints serve
their server picker and native push (FCM for Android, APNs for iOS). Native
push follows the same rules as Web Push: only users without a live
connection get notifications.

| Method | Path | Response |
|---|---|---|
| GET | `/api/client` | `{app: "helium", server_name, url}` (`url` = the server's public URL, so an app can notice a domain change); no authentication, `Access-Control-Allow-Origin: *` (the picker runs on the app's own origin) |
| GET | `/api/client/downloads` | `{releases_url, downloads: [{platform: windows\|macos\|linux\|android, version, file_name, size_bytes, url, test_build, published_at}]}`; no authentication. The newest installer of each platform among the last 30 stable GitHub releases; `url` points to the release asset on GitHub. The list is refreshed with every update check and empty before the first one |
| GET | `/api/push/native` | `{android, ios}`: whether the server has push credentials for the platform |
| POST | `/api/push/devices` | `{platform: android\|ios, token, sandbox?}` → 204. Registers the app installation for the current session (deleted with the session). Android tokens are FCM registration tokens, iOS tokens hex APNs device tokens; `sandbox` selects the APNs development environment |
| DELETE | `/api/push/devices` | `{token}` → 204 |
| GET | `/api/admin/push` | MANAGE_SERVER. `{fcm: {project_id, client_email}\|null, apns: {key_id, team_id, bundle_id}\|null, devices: {android, ios}}`; secrets are never returned |
| PUT | `/api/admin/push` | MANAGE_SERVER. `{fcm_service_account?, apns?: {key_id, team_id, bundle_id, private_key}, remove_apns?}`: the Firebase service account JSON (`""` removes it) and the APNs `.p8` key (an empty `private_key` keeps the stored key). Secrets are stored encrypted. Returns the admin view; audit `push.native_updated` |
| POST | `/api/admin/push/test` | MANAGE_SERVER. `{title?, body?}` → `{devices, sent, errors}`: a test notification to the caller's own app installations |

Devices that the provider reports as unregistered are removed, as are
devices after ten failed deliveries in a row.

## Moderation (`/api/moderation`)

Actions on users need a strictly higher role than the target (administrators
may act on everyone) and are written to the audit log.

| Method | Path | Permission | Body / Effect |
|---|---|---|---|
| POST | `/users/{id}/voice-kick` | KICK_MEMBERS in the target's voice channel | Disconnects from voice |
| POST | `/users/{id}/move` | MOVE_MEMBERS in source and destination | `{channel_id}`; the client re-joins automatically (password and limit bypassed) |
| PUT | `/users/{id}/voice` | MUTE_MEMBERS / DEAFEN_MEMBERS (server-wide or in the target's channel) | `{server_mute?, server_deaf?}`; persists across reconnects |
| PUT | `/users/{id}/timeout` | MUTE_MEMBERS | `{duration_seconds (60-2419200), reason?}` → `{timeout_until}` |
| DELETE | `/users/{id}/timeout` | MUTE_MEMBERS | → `{timeout_until: null}`: lifts the timeout |
| POST | `/users/{id}/kick` | KICK_MEMBERS | `{reason?}`; signs the user out everywhere |
| POST | `/users/{id}/ban` | BAN_MEMBERS | `{reason?, duration_hours?, ban_ip?}` (default for `ban_ip`: `security.ban_ip_on_ban`; IPv4 /32 and IPv6 /64 of the user's active sessions) |
| POST | `/bans/ip` | BAN_MEMBERS | `{ip_range, reason?, duration_hours?}` (at most /16 for IPv4, /32 for IPv6; your own address is refused) |
| GET | `/bans[?all=true]` | BAN_MEMBERS | `{bans}` |
| DELETE | `/bans/{id}` | BAN_MEMBERS | Lift a ban |

A timeout (at most 28 days; administrators cannot be timed out) takes away
writing, reacting, uploading, direct messages, calls, joining voice and the
other participation permissions until it expires; the member can still read.
Members in voice are disconnected. Timed-out users are refused with
`403 timed_out` and carry `timeout_until` in UserView; when the timeout ends,
`user.updated` and `channels.update` restore their permissions.

## Apps (`/api/apps`)

Apps are optional features that ship with the server. An administrator with
MANAGE_SERVER installs, configures, switches off and uninstalls them under
`/api/admin/apps`; nothing is loaded from outside the binary. Switching an
app off keeps its settings and data, uninstalling deletes both.

AppView (members) = `{id, version, settings, grants: {permission: [role_id]}}`
for every installed and enabled app. AdminApp = `{id, version, permissions:
[{key}], installed, enabled, settings, grants, installed_by, installed_at,
updated_at}`. Each app defines its own permissions; they are granted to roles
in `grants`. Administrators hold every app permission, timed-out members none.
On installation a permission is granted to the roles that already hold the
matching server permission (see below), administrator roles excluded.
Installing, changing, switching and uninstalling apps is audited
(`app.installed`, `app.configured`, `app.enabled`, `app.disabled`,
`app.uninstalled`) and publishes `apps.update` to everyone.

| Method | Path | Response |
|---|---|---|
| GET | `/api/apps` | `{apps: [AppView]}` (also in `ready`) |

### Raid Voices (`raid-voices`)

Members in a voice channel get a raid role such as raid leader, tank or
healer. The role is shown next to their name; members with a priority role
are priority speakers while they may speak in the channel: everyone else is
ducked by `ducking_db` while they talk (same `voice.priority` mechanism as
PRIORITY_SPEAKER).

Settings: `{roles: [{key, name, icon, color, priority}], ducking_db,
self_assign}`. 1-12 roles; `key` 1-24 lowercase letters, digits or `-`
(unique); `name` up to 24 characters (empty: the client shows its
translation of the built-in keys `leader`, `tank`, `healer`, `damage`,
`support`); `icon` one of `crown`, `shield`, `cross`, `sword`, `star`,
`flag`, `target`, `bolt`; `color` `#rrggbb`; `ducking_db` 6-40 (default 12).
Defaults: leader (priority), tank, healer, damage, support (priority),
`self_assign: true`. Removing a role from the settings removes it from every
member who had it.

Permission `assign` (seeded from MOVE_MEMBERS): give and take raid roles in
any voice channel the caller can see. Without it, members can only pick or
clear their own role, only roles without priority and only with
`self_assign`.

| Method | Path | Body / Response |
|---|---|---|
| GET | `/api/apps/raid-voices/roles` | `{roles: {channel_id: {user_id: role_key}}}` for the channels the caller can see |
| PUT | `/api/apps/raid-voices/channels/{id}/roles/{userId}` | `{role}` → 204; the member must be connected to that voice channel (`400 raid_not_connected`) |
| DELETE | `/api/apps/raid-voices/channels/{id}/roles/{userId}` | 204: removes the member's role |
| DELETE | `/api/apps/raid-voices/channels/{id}/roles` | 204: removes all roles in the channel (`assign`) |

Roles stay assigned when a member leaves the channel, so a raid group can
reconnect; they only take effect while the member is connected. Every change
publishes `raid.roles` to the viewers of the channel.

### WoW Forever (`wow-forever`)

Members link their World of Warcraft: Forever characters; the server reads
them from the Blizzard API and refreshes them every 6 hours. The main
character is shown next to the member's name in voice channels.

Settings (admin): `{region: eu|us|kr|tw, client_id, client_secret?,
max_characters: 1-20 (default 10), show_in_voice}`. `client_secret` is
write-only: omit it or send null to keep the stored one; an empty
`client_id` removes both. New credentials are checked with Battle.net
(`422 wow_credentials_invalid`, `502 wow_api_unreachable`). The admin view
returns `has_client_secret` instead of the secret; members see `{region,
max_characters, show_in_voice, configured}`.

Permission `manage` (seeded from MANAGE_USERS): remove characters of other
members (audited as `app.wow_forever.character_removed`).

CharacterView = `{id, user_id, region, slug, is_main, character_id, name,
surname, level, class: {id, name}, race: {id, name}, faction: {type, name},
gender: {type, name}, ruleset?: {id, name}, guild?, achievement_points,
last_login?, professions: [{id, name, skill, max, secondary,
specialization?}], avatar_url, fetched_at, checked_at, error:
not_found|failed|null}`. Names are objects with one entry per Blizzard
locale (`{"en_US": "Warrior", "de_DE": "Krieger", …}`). MainView = `{id,
name, surname, level, class: {id, name}, faction}`.

| Method | Path | Body / Response |
|---|---|---|
| GET | `/api/apps/wow-forever/characters[?user_id=]` | `{characters: [CharacterView]}` of the caller or any member, main first |
| POST | `/api/apps/wow-forever/characters` | `{character, region?}` → `201 {character}`. `character` is an armory link (`…/forever/<region>/armory/character/<name>-<surname>`, which also sets the region) or `Name Surname`; `region` defaults to the setting. The first character becomes the main |
| POST | `/api/apps/wow-forever/characters/{id}/refresh` | `{character}`: reads an own character again (at most every 2 minutes; otherwise the stored data) |
| PUT | `/api/apps/wow-forever/characters/{id}/main` | 204: makes an own character the main |
| DELETE | `/api/apps/wow-forever/characters/{id}` | 204: own characters, or any with `manage`; the oldest remaining character becomes the main |
| GET | `/api/apps/wow-forever/mains` | `{mains: {user_id: MainView}}` |
| GET | `/api/apps/wow-forever/class-icons/{class_id}` | Class icon image, no bearer token (public game asset, cached for a day); 404 until the server has fetched it |

Blizzard serves characters from level 10 after they logged out once, and not
when the player turned off "Community Sites and Apps" in the Battle.net
privacy settings (`404 wow_character_not_found`). A character that
disappears later keeps its last data with `error: not_found`.

### Soundboard (`soundboard`)

Short sounds are stored once for the whole server (files with purpose
`sound`). Members with `play` play them to everyone connected to their voice
channel: the server sends `soundboard.play` with a signed download URL to
the participants, and each client downloads, caches and plays the sound
itself with its own soundboard volume (silent while deafened). The server
does not mix the sound into the voice stream.

Settings: `{cooldown_seconds: 1-60 (default 3), max_duration_seconds: 1-30
(default 10)}`; members see the same values.

Permissions: `play` (seeded from MUTE_MEMBERS, so moderators) and `manage`
(seeded from MANAGE_SERVER): upload, edit and delete sounds. Listing needs
either. Changes are audited as `app.soundboard.sound_created`,
`app.soundboard.sound_updated` and `app.soundboard.sound_deleted`.

SoundView = `{id, name, emoji, volume, duration_ms, url, created_at,
updated_at}`: `name` 1-32 characters (unique, case-insensitive), `emoji` a
Unicode emoji or null, `volume` 1-100 (%), `url` a signed file URL.

| Method | Path | Body / Response |
|---|---|---|
| GET | `/api/apps/soundboard/sounds` | `{sounds: [SoundView]}` sorted by name |
| POST | `/api/apps/soundboard/sounds?name=&emoji=&volume=` | multipart field `file` (at most 4 MiB) → `201 {sound}`. MP3 (layer III), Ogg Vorbis, Ogg Opus or PCM/float WAV; the server measures the duration from the file (MP3 frames, Ogg granule positions, WAV data size). `volume` defaults to 100. At most 100 sounds |
| PUT | `/api/apps/soundboard/sounds/{id}` | `{name, emoji, volume}` → `{sound}` |
| DELETE | `/api/apps/soundboard/sounds/{id}` | 204 |
| POST | `/api/apps/soundboard/sounds/{id}/play` | 204: plays the sound in the caller's voice channel. The caller must be connected (`400 soundboard_not_in_voice`), not server-muted and allowed to speak (`403 soundboard_muted`), and outside the cooldown (`429 soundboard_cooldown`) |

Uploads follow the server upload settings (disabled uploads, blocked types,
virus scan, encryption at rest) but do not count against user quotas.

### Podcaster (`podcaster`)

Members with `record` record the voice channel they are connected to. The
server records in the SFU: one track per speaker from the audio it already
receives, so the recording goes on when the member who started it leaves. It
ends when someone stops it, when the channel has been empty for 30 seconds,
after `max_duration_minutes`, or when the channel is deleted, switches to
end-to-end encryption or the app is switched off. Channels with end-to-end
encryption cannot be recorded (the server cannot read their audio). Muted
members and members who may not speak are not recorded.

While a channel is recorded, every member who can see it gets
`podcaster.recording`; clients mark the channel and play a start tone to
everyone in it, also to members who join later. After the recording ends the
server packs the tracks (one Ogg Opus file per speaker in a ZIP) and mixes
them into one MP3; both are stored as files with purpose `recording`
(encrypted at rest when upload encryption is on, not counted against quotas,
not bound to the other upload settings).

Settings: `{max_duration_minutes: 10-720 (default 240), retention_days:
0-365 (default 30, 0 keeps recordings until they are deleted by hand)}`;
members see the same values. The server deletes finished recordings older
than `retention_days` every hour.

Permissions: `record` (seeded from MUTE_MEMBERS, so moderators): start
recordings and stop those of the own voice channel or started by oneself;
`recordings` (seeded from MUTE_MEMBERS): list, play, download, rename and
delete recordings and stop any recording (the admin section "Recordings"). At
most 10 channels are recorded at once; a member can start 6 recordings a
minute. Starting, stopping and deleting are audited as
`app.podcaster.recording_started`, `app.podcaster.recording_stopped` and
`app.podcaster.recording_deleted`.

ActiveView = `{id, channel_id, title, started_by, started_at, ends_at}`
(`ends_at` = start + `max_duration_minutes`). RecordingView = `{id,
channel_id, channel_name, title, status: recording|processing|ready|failed,
started_by, stopped_by, stop_reason, started_at, ended_at, duration_ms,
audio_channels: 1|2, tracks: [{position, user_id, name, duration_ms,
size}], archive: {url, size} | null, mix: {url, size} | null, mix_error:
unavailable|failed|null}`. `title` is 1-100 characters or null;
`channel_id`, `started_by`, `stopped_by` and a track's `user_id` become null
when the channel or member is deleted (`channel_name` and the track `name`
keep the names from the time of the recording). `stop_reason` is
`stopped|empty|max_duration|channel_deleted|e2ee|app_disabled|error|restart`;
`restart` marks a recording the server finished after a restart from the
tracks written so far. Stereo channels (stereo or music mode) are mixed in
stereo at 160 kbit/s, others in mono at 96 kbit/s. `mix_error` is
`unavailable` when the server has no `opusdec`/`lame` (the ZIP is still
there). `url` values are signed file URLs.

| Method | Path | Body / Response |
|---|---|---|
| GET | `/api/apps/podcaster/active` | `{recordings: [ActiveView]}`: running recordings of the channels the caller can see (any member) |
| POST | `/api/apps/podcaster/recordings` | `{channel_id, title?}` → `201 {recording: ActiveView}`. The caller must be connected to that voice channel (`400 podcaster_not_in_voice`) |
| POST | `/api/apps/podcaster/recordings/{id}/stop` | 204: stops a running recording (`409 podcaster_not_recording` when it has ended) |
| GET | `/api/apps/podcaster/recordings[?before=&limit=]` | `{recordings: [RecordingView], has_more}` newest first; `before` is the id of the last recording of the previous page, `limit` 1-100 (default 50) |
| PATCH | `/api/apps/podcaster/recordings/{id}` | `{title}` (null or "" removes it) → `{recording: RecordingView}` |
| DELETE | `/api/apps/podcaster/recordings/{id}` | 204: deletes a finished recording and its files (`409 podcaster_processing` while it runs or is processed) |

### Pen & Paper (`pen-and-paper`)

Tabletop role-playing (D&D 5e) in text channels. The server rolls every die
(crypto/rand) and keeps the character sheets and the game table of each text
channel of this server (not in copies of another server's shared channels:
`400 pnp_shared_channel`; not in voice channels: `400
pnp_not_text_channel`). Rolling, sheets and tables need SEND_MESSAGES in the
channel and are rate limited per member (60 actions per 10 seconds).

Settings: `{max_characters: 1-20 (default 5), secret_rolls: bool (default
true; false reserves secret rolls for game masters), reveal_npcs: bool
(default false; true shows hit points and armor class of NPCs to players)}`;
members see the same values.

Permission: `gm` (game master, seeded from MANAGE_MESSAGES, so moderators):
add NPCs and hidden figures, run combat, change every figure and character,
upload battle maps, clear tables and see every secret roll. Deleting another
member's character is audited as `app.pen_and_paper.character_deleted`.

**Dice notation** (the `input` of a roll, also `/roll` in the client): terms
joined by `+` or `-`; a term is `NdX` (N 1-100, X 2-1000), `d%`, a number,
or `adv` / `dis` (2d20kh1 / 2d20kl1). A lone number `N` alone is `1dN`.
Modifiers per dice term: `kh`/`kl`/`dh`/`dl` + count (keep or drop the
highest or lowest; `k` = `kh`), `!` (explode on the highest side, at most 100
extra dice per roll), `r` / `ro` + value or `<value` (reroll that value or up
to it, repeatedly / once). `Nx` in front repeats the roll (2-10 times, e.g.
`6x4d6kh3`). At most 200 dice and 20 terms per roll and 100 characters.
Spaces are allowed around `+`/`-` and after `Nx`; the text after the notation
(or after `#`) is the label. Errors: `422 dice_syntax`, `422 dice_limit`.

RollData (the `app.data` of a roll message and the `roll` of a secret roll) =
`{type: "roll", notation, label?, character?: {id, name}, kind?:
check|save|skill|initiative|death|attack, name?, mode?: adv|dis, results:
[Result], damage?: [Result], crit?, secret?}`; Result = `{notation, terms:
[{sign: 1|-1, notation, sides?, dice?: [{value, dropped?, rerolled?,
exploded?}], value}], total, natural?}`. `results` has one entry per repeat;
`natural` is the kept die of the first d20 term (critical 20 and 1). `name`
is the ability key, skill key or attack name.

CharacterView = `{id, owner_id, name, sheet, created_at, updated_at}`; Sheet
= `{species, class, level 1-20, background, alignment (each ≤40
characters), abilities: {str, dex, con, int, wis, cha: 1-30}, saves:
[ability], skills: {skill: 1 proficient | 2 expertise}, ac 0-40, speed
(text), hp_max 1-999, hp, hp_temp, hit_dice (text), initiative_bonus -10..20,
inspiration, death_saves: {successes, failures: 0-3}, conditions:
[condition], attacks: [{id, name, bonus -20..30, damage (dice), note}] (≤12),
resources: [{id, name, current, max 0-999}] (≤12), notes (≤4000), color
"#rrggbb"}`. Skills are the 18 skills of the 2014/2024 rules in snake case
(`animal_handling`, `sleight_of_hand`, ...); conditions are the 14 conditions
plus `exhaustion` and `concentrating`. Ids of attacks and resources are 8 hex
characters; the server assigns new ones when they are missing.

Checks (`check` of a roll): `ability:<ability>`, `save:<ability>`,
`skill:<skill>`, `initiative`, `death` and `attack:<id>` (attack roll plus
damage; a natural 20 doubles the damage dice). They need the character's
owner or a game master (`403 forbidden`).

TableView = `{channel_id, figures: [FigureView] (initiative order), combat:
{round, turn: figure_id} | null, map: MapView | null}`; FigureView = `{id (8
hex), character_id, owner_id, name, hp, hp_max, hp_temp, ac, health:
unhurt|injured|bloodied|down, init_bonus, initiative, conditions, color,
hidden, pos: {x, y} | null, size: 1-4}`. Players do not get hidden figures
at all, and NPC numbers (`hp`, `hp_max`, `hp_temp`, `ac`) are null for them
unless `reveal_npcs`. Character figures take name, numbers and conditions
from the sheet. MapView = `{url, width, height, grid 10-400, offset_x,
offset_y, show_grid, cols, rows}` (squares of `grid` pixels starting at the
offset; partial squares at the edges count). At most 50 figures per table.

| Method | Path | Body / Response |
|---|---|---|
| POST | `/api/apps/pen-and-paper/rolls` | `{channel_id \| dm_id, input? \| check?, character_id?, mode?: adv\|dis, extra?, label?, secret?, reply_to_id?}` → `201 {message: MessageView}` (a message of the caller with `app`), or `201 {secret_roll}` with `secret: true` (text channels only, `400 pnp_secret_dm`; `403 pnp_secret_rolls_off`). `extra` is dice added to a check (`+1d4`). Not in copies of shared channels (`400 app_shared_channel`) |
| GET | `/api/apps/pen-and-paper/characters` | `{characters: [CharacterView]}`: all characters of the server |
| POST | `/api/apps/pen-and-paper/characters` | `{name, sheet}` → `201 {character}` (`409 pnp_character_limit`) |
| PUT | `/api/apps/pen-and-paper/characters/{id}` | `{name, sheet}` → `{character}` (owner or game master) |
| PATCH | `/api/apps/pen-and-paper/characters/{id}` | `{hp?, hp_temp?, hp_delta?, conditions?, resources?: {id: current}, death_saves?, inspiration?}` → `{character}`: values that change during play. Damage (`hp_delta` < 0) uses temporary hit points first; healing above 0 resets the death saves |
| DELETE | `/api/apps/pen-and-paper/characters/{id}` | 204; the character also leaves every table |
| GET | `/api/apps/pen-and-paper/tables/{channel_id}` | `{table: TableView}` |
| DELETE | `/api/apps/pen-and-paper/tables/{channel_id}` | 204: removes figures, combat and map (game masters) |
| POST | `/api/apps/pen-and-paper/tables/{channel_id}/figures` | `{character_id}` (own character, game masters any; `409 pnp_character_seated`) or an NPC `{name, hp_max, ac, init_bonus?, color?, hidden?, size?, count?: 1-10}` (game masters; several are numbered) → `201 {figure_ids}` (`409 pnp_figure_limit`) |
| PATCH | `/api/apps/pen-and-paper/tables/{channel_id}/figures/{figure_id}` | `{name?, hp?, hp_max?, hp_temp?, hp_delta?, ac?, init_bonus?, color?, conditions?, hidden?, size?, initiative?, clear_initiative?, pos?, off_map?}` → 204. Players change only their own characters' figures (no `hidden`); character values go to the sheet |
| DELETE | `/api/apps/pen-and-paper/tables/{channel_id}/figures/{figure_id}` | 204 (game masters, or the owner of a character figure) |
| POST | `/api/apps/pen-and-paper/tables/{channel_id}/initiative` | `{figure_ids}` → 204: rolls initiative (d20 + bonus) for these figures, or with an empty list for all of the caller's figures without one (game masters: all figures without one) |
| POST | `/api/apps/pen-and-paper/tables/{channel_id}/combat` | `{action: start\|next\|previous\|end}` → 204 (game masters; the owner of the current figure may `next`). `409 pnp_no_combat` |
| PUT | `/api/apps/pen-and-paper/tables/{channel_id}/map` | multipart field `file` (JPEG, PNG, GIF or WebP, at most 25 MiB; game masters) → 204. Stored as a file with purpose `pnp_map`, not counted against quotas |
| PATCH | `/api/apps/pen-and-paper/tables/{channel_id}/map` | `{grid?, offset_x?, offset_y?, show_grid?}` → 204 (`409 pnp_no_map`) |
| DELETE | `/api/apps/pen-and-paper/tables/{channel_id}/map` | 204 |
| GET | `/api/apps/pen-and-paper/tables/{channel_id}/secret-rolls` | `{rolls: [{id, channel_id, user_id, roll: RollData, created_at}]}`: the newest 50 (game masters: everyone's; players: their own). The server keeps 100 per channel |

Unknown figures and characters answer `404 pnp_figure_unknown` /
`404 pnp_character_unknown`. Tables and characters are removed with the app
(uninstall), tables also with their channel.

## WebSocket (`/ws`)

Connect to `wss://<domain>/ws` with subprotocol `helium.v1`. The first frame
must authenticate within 10 seconds:

```json
{"t": "auth", "d": {"token": "<access token>"}}
```

The server answers with `ready` (or closes with 4001/4002). Frames are JSON
`{t, id?, d?}`. A request with an `id` is answered with `{"t": "ack", "id",
"d"}` or `{"t": "error", "id", "d": {code, message, retry_after?}}`. Server
events carry an increasing `seq`. Renew the token with `auth.refresh` before
it expires (connections are closed 60 s after expiry).

Close codes: 4001 authentication failed, 4002 authentication timeout, 4003
session revoked, 4004 token expired, 4005 too slow, 4008 rate limited, 4009
protocol error, 4010 server shutdown.

### Client → server

| Type | Payload | Reply |
|---|---|---|
| `ping` | – | `{ts}` |
| `auth.refresh` | `{token}` (same session) | `{expires_at}` |
| `presence.idle` | `{idle}` | – |
| `typing` | `{channel_id}` or `{dm_id}` | – (throttled to one event per 3 s) |
| `voice.join` | `{channel_id, password?, self_mute?, self_deaf?}` | `{channel_id, ice_servers, ice_expires_at, slots, slot_map, audio: {bitrate, stereo, music_mode}, video_enabled, e2ee, force_push_to_talk, can_speak, can_video, can_screen, participants}`; followed by `rtc.offer` |
| `voice.leave` | – | – |
| `voice.state` | `{self_mute, self_deaf}` | – |
| `voice.activity` | – | – (user input; resets the AFK timer) |
| `rtc.publish` | `{sdp, mids: {mid: mic\|camera\|screen\|screen_audio}}` | `{sdp}` (answer) |
| `rtc.answer` | `{sdp}` (answer to `rtc.offer`) | – |
| `rtc.candidate` | `{target: pub\|sub, candidate}` | – |
| `video.subscribe` | `{user_id, kind: camera\|screen, quality: low\|medium\|high}` | – (server renegotiates) |
| `video.unsubscribe` | `{user_id, kind}` | – |
| `e2ee.relay` | `{to?, data}` (opaque, ≤ 8 KiB) | – |
| `call.invite` | `{user_id, video}` | `{call_id, dm_id, ice_servers}`; `410 user_offline` records a missed call |
| `call.accept` / `call.decline` | `{call_id}` | – |
| `call.hangup` | `{call_id, transport?: p2p\|relay}` | – |
| `call.signal` | `{call_id, data}` (SDP/ICE, ≤ 64 KiB) | – |

### Server → client

| Type | Payload |
|---|---|
| `ready` | `{user_id, session_id, heartbeat_interval_ms, permissions, server, limits, channels, roles, users, voice_states, read_states, dms, emojis, notifications: {overrides, quiet_hours}, apps}` |
| `presence.update` | `{user_id, presence}` |
| `typing.start` | `{user_id, channel_id \| dm_id}` |
| `message.created` / `message.updated` | MessageView |
| `message.deleted` | `{id, channel_id \| dm_id}` |
| `reaction.added` / `reaction.removed` | `{message_id, channel_id \| dm_id, user_id, emoji}` |
| `read_state.updated` | `{channel_id \| dm_id, last_read_message_id, mention_count}` (other tabs of the same user) |
| `dm.created` | `{id, user_id, last_message_at}` |
| `dm.read` | `{dm_id, user_id, last_read_message_id}`: the other participant has read up to this message (read receipts) |
| `channels.update` | `{channels, permissions}`: complete visible tree after any change |
| `roles.update` | `{roles}` |
| `emojis.update` | `{emojis}`: complete custom emoji list after any change |
| `server.update` | `{name, description, default_locale, version, icon_url}`: after a change of the server settings `server.*` or of the server icon (same shape as `server` in `ready`) |
| `banners.update` | `{banners, interval_seconds}`: dashboard banners after any change, including the slide interval |
| `apps.update` | `{apps: [AppView]}`: installed and enabled apps after any change |
| `raid.roles` | `{channel_id, roles: {user_id: role_key}}`: raid roles of a voice channel after any change |
| `wow.characters` | `{user_id, main: MainView \| null}`: a member's WoW Forever characters changed |
| `soundboard.sounds` | `{}`: the soundboard's sounds changed (members who may play or manage reload them) |
| `soundboard.play` | `{channel_id, user_id, sound: SoundView}`: to the participants of a voice channel when someone plays a sound |
| `podcaster.recording` | `{channel_id, recording: ActiveView \| null, reason?, stopped_by?}`: to the members who can see the channel when a recording starts, is renamed (`recording` set) or ends (`recording` null, `reason` = stop reason) |
| `podcaster.recordings` | `{}`: the list of recordings changed (members with `recordings` reload it) |
| `pnp.characters` | `{character: CharacterView}` or `{deleted: id}`: a Pen & Paper character was created, changed or deleted (all members) |
| `pnp.table` | `{table: TableView}`: the game table of a channel changed; each member who can see the channel gets the view for their role (game master or player) |
| `pnp.secret_roll` | `{roll}`: a secret roll in a channel, to the roller and the game masters who can see the channel |
| `notifications.updated` | `{override}` or `{quiet_hours}`: the user changed a notification setting in another session |
| `event.updated` / `event.deleted` | EventView / `{id}` |
| `event.reminder` | EventView: an event the user answered `going` or `maybe` starts soon |
| `user.updated` / `user.deleted` | UserView (profile, roles, new accounts) / `{id}`: the account left the directory (deleted, disabled or expired guest) |
| `voice.state` | VoiceState `{user_id, channel_id, self_mute, self_deaf, server_mute, server_deaf, suppressed, video, screen, priority_speaker, joined_at}` |
| `voice.left` | `{user_id, channel_id, reason}` |
| `voice.levels` | `{channel_id, levels: [{user_id, level 1-100}]}` (room participants, ≤ 10/s) |
| `voice.slots` | `{slots: [{slot, track_id, user_id}]}`: which user each audio slot (`slot-N` track) carries |
| `voice.priority` | `{channel_id, user_id, active}`: duck other speakers while active |
| `voice.tracks` | `{channel_id, user_id, kinds}`: published camera/screen tracks |
| `voice.move` | `{channel_id, from_channel_id}`: join this channel now |
| `voice.kicked` | `{reason, channel_id?}` |
| `rtc.offer` | `{sdp}` (subscriber connection) |
| `rtc.candidate` | `{target, candidate}` |
| `rtc.failed` | `{channel_id}`: media connection failed, re-join |
| `e2ee.relay` | `{from, channel_id, data}` |
| `call.incoming` | `{call_id, from, dm_id, video, ice_servers, expires_in_ms}` |
| `call.accepted` | `{call_id}` |
| `call.signal` | `{call_id, from, data}` |
| `call.ended` | `{call_id, reason, status}` |
| `session.revoked` | `{reason}` (followed by close 4003) |
| `admin.update_available` | `{current, latest, url, published_at}` (MANAGE_UPDATES only) |

Received audio arrives on the subscriber connection as tracks `slot-0` …
`slot-N` (stream `helium-slots`); video tracks use the publisher's user id as
stream id and the kind (`camera`, `screen`, `screen_audio`) as track id.

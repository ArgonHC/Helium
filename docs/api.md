# Helium REST API

All endpoints live below `/api` on the instance domain and exchange JSON
(`Content-Type: application/json`, UTF-8). Unknown JSON fields are rejected.
Times are RFC 3339 strings in UTC, ids are UUIDs.

The WebSocket protocol and the channel, chat and file endpoints are added in
stage 3 and documented there.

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
| `username_taken` / `email_taken` / `role_name_taken` | 409 | Uniqueness conflict |
| `last_administrator` / `last_login_method` | 409 | Change would lock the server or account out |
| `validation_failed` | 422 | Invalid field (see `field`) |
| `rate_limited` / `account_locked` | 429 | Too many attempts |

## Health

| Method | Path | Description |
|---|---|---|
| GET | `/api/health` | `{status: "ok"\|"degraded", checks: {database, redis}}`; 503 when degraded. No version (anti-fingerprinting). |

## Authentication (`/api/auth`)

All endpoints are rate limited per IP.

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/config` | – | Server name, description, default locale, registration mode, approval flag, passkeys enabled, password minimum length, `oidc: {name, auto_create} \| null` |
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
| PATCH | `/` | `{display_name?, status_text?, presence?: online\|away\|dnd\|invisible, locale?: en\|de}` | `{user}` |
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
| GET | `/volumes` | – | `{volumes: [{user_id, volume, muted}]}` |
| PUT | `/volumes/{userId}` | `{volume: 0-200, muted}` | 204 (100 and unmuted removes the override) |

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

### Server settings

| Key | Type | Default |
|---|---|---|
| `server.name`, `server.description`, `server.default_locale` | string | `Helium`, empty, `en` |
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

Values from `.env` (registration mode, upload limit, encryption, ClamAV,
link previews, update checks) are copied into the database on the first
start only; afterwards the admin UI is authoritative.

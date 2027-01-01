# Helium architecture

This document describes the system and security architecture of Helium, a
self-hosted, browser-first voice, video and chat platform. It is the reference
for all implementation stages; where code and this document disagree, open an
issue.

- [1. Goals and design principles](#1-goals-and-design-principles)
- [2. System overview](#2-system-overview)
- [3. Network and ports](#3-network-and-ports)
- [4. Data flows](#4-data-flows)
- [5. Real-time media (SFU)](#5-real-time-media-sfu)
- [6. Backend architecture](#6-backend-architecture)
- [7. Frontend architecture](#7-frontend-architecture)
- [8. Security architecture](#8-security-architecture)
- [9. Data model](#9-data-model)
- [10. Scalability and capacity planning](#10-scalability-and-capacity-planning)
- [11. Versioning, update checker and updates](#11-versioning-update-checker-and-updates)
- [12. Backup and restore](#12-backup-and-restore)
- [13. Repository structure](#13-repository-structure)
- [14. Implementation stages](#14-implementation-stages)

---

## 1. Goals and design principles

| Goal | Target |
|---|---|
| Security | Secure defaults, least privilege everywhere, no third-party requests from clients, tamper-evident audit log |
| Audio quality | Opus 16-320 kbit/s per channel, stereo/music mode, browser-side noise suppression, AEC, AGC |
| Latency | SFU in the same process as signaling, UDP first, TURN only as fallback, no transcoding |
| Scale | 500 concurrent users per instance, 50+ active participants in one voice channel |
| Operations | One command install on all major Linux distributions, automatic TLS, one command updates with backup and rollback |
| Clientless | Everything runs in the browser; installable as a PWA on desktop and mobile |

Principles:

1. **Single, boring deployment unit.** One Go binary (API, signaling, SFU,
   workers, migrations, admin CLI), one PostgreSQL, one Redis, Caddy and
   coturn, all in Docker Compose. No Kubernetes, no cloud services.
2. **PostgreSQL is the source of truth.** Redis holds only ephemeral state
   (rate limits, MFA challenges, revocation and permission caches) and may be
   flushed at any time; presence and voice state live in the server process.
3. **Defense in depth.** Every boundary validates its input: Caddy (sizes,
   headers), backend (schemas, permissions), database (constraints, privileges,
   append-only triggers).
4. **No placeholders in production paths.** Optional features (OIDC, ClamAV,
   link previews, upload encryption) are off by default and fully implemented
   when enabled.

## 2. System overview

```mermaid
flowchart LR
    subgraph Clients
        B1[Browser / PWA<br/>React + WebRTC]
        B2[Browser / PWA]
        HK[Optional desktop<br/>hotkey companion]
    end

    subgraph Host["Linux host (Docker Compose project 'helium')"]
        direction LR
        C[Caddy<br/>TLS 1.3, HTTP/2, HTTP/3<br/>static web app]
        subgraph edge["network: edge"]
            S[helium server (Go)<br/>REST API - WebSocket signaling<br/>Pion SFU - workers]
        end
        subgraph internal["network: internal (no internet)"]
            P[(PostgreSQL 18)]
            R[(Redis 8)]
            AV[ClamAV<br/>optional]
        end
        T[coturn<br/>STUN/TURN<br/>host network]
        V[(volume: uploads)]
        BK[(./backups)]
    end

    GH[(GitHub Releases API)]
    IDP[(OIDC provider<br/>optional)]
    LE[(Let's Encrypt)]
    PUSH[(Web Push services)]

    B1 -- "HTTPS / WSS :443" --> C
    B2 -- "HTTPS / WSS :443" --> C
    C -- "HTTP :8080" --> S
    C -- "certificates :8081" --> S
    B1 -- "SRTP over UDP :50000" --> S
    B2 -- "TURN :3478 (UDP/TCP)" --> T
    T -- "relayed UDP" --> S
    B1 <-. "P2P call media (direct or via TURN)" .-> B2
    HK -. "ws://127.0.0.1 (local)" .-> B1
    S --> P
    S --> R
    S --> AV
    S --> V
    S --> BK
    S -- "ETag-cached" --> GH
    S --> IDP
    S --> PUSH
    S -- "ACME HTTP-01" --> LE
```

The same picture as ASCII, for terminals:

```
                     Internet
   ┌──────────────┬──────────────┬───────────────────────────┐
   │ 80/443 tcp   │ 443 udp (h3) │ 3478 tcp+udp  50000-50200 udp
   ▼              ▼              ▼                    ▼
┌──────────────────────┐   ┌───────────────┐   ┌──────────────────────┐
│ caddy                │   │ coturn        │   │ server :50000/udp    │
│ TLS (certs: server)  │   │ host network  │──▶│ Pion SFU (ICE UDPMux)│
│ /      -> web app    │   │ relay 50001-  │   │                      │
│ /api/* -> server     │   │       50200   │   │ REST  /api/*         │
│ /ws    -> server     │──────────────────────▶│ WS    /ws            │
└──────────────────────┘   └───────────────┘   │ workers, CLI         │
                                               └───┬──────┬──────┬────┘
                                 network:internal  │      │      │ volume
                                         ┌─────────▼┐ ┌───▼───┐ ┌▼───────┐
                                         │PostgreSQL│ │ Redis │ │uploads │
                                         └──────────┘ └───────┘ └────────┘
```

| Service | Image | Role | Exposure |
|---|---|---|---|
| `caddy` | `ghcr.io/argonhc/helium-caddy:<version>` for releases, otherwise `helium/caddy:local` (built: `caddy:2.11-alpine` + web app) | TLS termination with certificates from `server`, HTTP/3, security headers, static SPA | 80/tcp, 443/tcp, 443/udp |
| `server` | `ghcr.io/argonhc/helium-server:<version>` for releases, otherwise `helium/server:local` (built: Go binary on Alpine) | API, signaling, SFU, workers, HTTPS certificates (ACME client) | 50000/udp (media) |
| `migrate` | same image as `server` | One-shot `helium migrate up` before `server` starts | none |
| `postgres` | `postgres:18-alpine` | Persistent data | internal network only |
| `redis` | `redis:8-alpine` | Ephemeral state (rate limits, caches, MFA challenges) | internal network only |
| `coturn` | `coturn/coturn:4.9-alpine` | STUN/TURN with time-limited credentials | 3478/tcp+udp, 50001-50200/udp |
| `clamav` | `clamav/clamav:stable` (profile `clamav`) | Virus scanning of uploads | internal network only |

## 3. Network and ports

| Port | Protocol | Service | Purpose |
|---|---|---|---|
| 80 | TCP | caddy | ACME HTTP-01 challenge (proxied to the server), redirect to HTTPS |
| 443 | TCP | caddy | HTTPS (HTTP/1.1, HTTP/2), WebSocket (WSS) |
| 443 | UDP | caddy | HTTP/3 (QUIC), optional but recommended |
| 3478 | TCP + UDP | coturn | STUN and TURN (clients behind strict NAT/firewalls) |
| 50000 | UDP | server | WebRTC media to/from the SFU (all peers multiplexed on one port) |
| 50001-50200 | UDP | coturn | TURN relay allocations |

Docker networks:

- `edge`: Caddy and the server. The server needs outbound internet for GitHub
  release checks, OIDC discovery, Web Push, (optional) link previews and the
  WoW Forever app (`oauth.battle.net`, `<region>.api.blizzard.com`,
  `render.worldofwarcraft.com`).
- `internal` (`internal: true`): PostgreSQL, Redis, ClamAV and the server. No
  published ports and no route to the internet.
- coturn uses the host network: it needs the real client addresses and would
  otherwise require one `docker-proxy` process per relay port.

The SFU uses a single UDP port with ICE UDP multiplexing (Pion `UDPMux`)
instead of one port per peer connection. Its ICE candidates announce
`HELIUM_PUBLIC_IP` (NAT 1:1 mapping), so the server works behind Docker NAT
and behind a router with port forwarding.

## 4. Data flows

### 4.1 Request path and trust boundaries

```mermaid
flowchart TB
    U[Browser] -->|TLS 1.3| C[Caddy]
    C -->|request size limits<br/>security headers<br/>X-Forwarded-For| M1
    subgraph server[helium server]
        M1[Middleware: real IP from trusted proxy,<br/>request ID, panic recovery, timeouts] --> M2[Rate limiter<br/>Redis token buckets]
        M2 --> M3[Authentication<br/>access token or refresh cookie]
        M3 --> M4[CSRF check for cookie-authenticated<br/>state-changing requests]
        M4 --> M5[Authorization<br/>RBAC + channel overwrites]
        M5 --> H[Handler: JSON schema validation]
        H --> SVC[Service layer]
        SVC --> DB[(PostgreSQL as helium_app)]
        SVC --> RD[(Redis)]
        SVC --> AL[Audit log writer]
    end
```

### 4.2 Login with MFA

```mermaid
sequenceDiagram
    autonumber
    participant B as Browser
    participant S as Server
    participant R as Redis
    participant D as PostgreSQL
    B->>S: POST /api/auth/login {login, password}
    S->>R: rate limit (IP, account)
    S->>D: load user, Argon2id verify (bounded worker pool)
    alt wrong password or locked
        S->>D: audit auth.login.failure
        S-->>B: 401 (generic message, constant-time path)
    else MFA enabled or required
        S->>R: store mfa challenge (5 min, single use)
        S-->>B: 200 {mfa_required, methods: [totp, passkey, recovery], challenge}
        B->>S: POST /api/auth/mfa {challenge, code | assertion}
        S->>R: TOTP replay guard (user, time step)
    end
    S->>D: insert session (refresh token hash, UA, IP)
    S->>D: audit auth.login.success
    S-->>B: Set-Cookie helium_refresh (HttpOnly, Secure, SameSite=Strict, Path=/api/auth)<br/>body: access token (10 min, kept in memory only)
    B->>S: GET /ws (Sec-WebSocket-Protocol: helium.v1, access token)
```

### 4.3 Joining a voice channel

```mermaid
sequenceDiagram
    autonumber
    participant B as Browser
    participant W as WS hub
    participant P as Permission service
    participant F as SFU room
    participant T as coturn
    B->>W: voice.join {channel_id, password?}
    W->>P: VIEW_CHANNEL + CONNECT, participant limit, password (Argon2id)
    P-->>W: ok + effective permissions (SPEAK, VIDEO, PRIORITY_SPEAKER, USE_VOICE_ACTIVITY)
    W->>F: create participant (publisher + subscriber peer connection)
    W-->>B: ack {participants, slot_map, ice_servers (TURN credentials), audio config}
    F-->>B: rtc.offer (subscriber: N send-only audio slots)
    B->>F: rtc.answer
    B->>F: rtc.publish {sdp offer, mids → kind}
    F-->>B: ack {sdp answer} (publisher)
    B->>F: rtc.candidate {target: pub|sub} (trickle ICE in both directions)
    Note over B,F: UDP to :50000, else TURN over UDP/TCP 3478
    B-->>F: DTLS handshake, then SRTP (Opus + RFC 6464 audio level)
    F-->>B: voice.levels, voice.slots, voice.priority, voice.tracks
    W-->>B: voice.state / voice.left / voice.move / voice.kicked
```

### 4.4 Direct (P2P) calls

1. Caller sends `call.invite {user_id, video}` over WebSocket. The server checks
   `P2P_CALLS`, blocks and bans, creates a `calls` row (`ringing`) and notifies
   the callee over all their WebSocket sessions plus Web Push (for a closed or
   backgrounded PWA).
2. Callee accepts with `call.accept`; both browsers receive ICE servers with
   fresh TURN credentials.
3. SDP offer/answer and trickle ICE are relayed by the server
   (`call.signal`), which never sees media. ICE prefers host/srflx pairs and
   falls back to TURN relay automatically. `iceTransportPolicy: "relay"` can be
   enforced per user to hide their IP from the other party.
4. On hang-up, timeout (45 s ringing) or ICE failure, the server records the
   end state (`ended`, `missed`, `declined`, `failed`) and transport (`p2p` or
   `relay`), and posts a `call` system message into the DM.

### 4.5 Chat messages and file uploads

```mermaid
flowchart LR
    A[Browser: drag & drop] -->|multipart, Caddy max_size| B[POST /api/files]
    B --> C{size, quota,<br/>rate limit}
    C -->|ok| D[stream to temp file<br/>SHA-256 on the fly]
    D --> E[magic-byte detection<br/>MIME allow/deny list<br/>extension ignored]
    E --> F{image?}
    F -->|yes| G[strip EXIF/GPS/XMP/comments losslessly<br/>re-encode only for EXIF rotation<br/>pixel limits against decompression bombs]
    F -->|no| H[stored as is]
    G --> I{ClamAV enabled?}
    H --> I
    I -->|yes| J[INSTREAM scan]
    I -->|no| K
    J -->|clean| K[optional AES-256-GCM<br/>per-file data key]
    K --> L[write to /data/xx/yy/uuid<br/>insert files row]
    L --> M[return file id]
    M --> N[POST message with attachment ids]
    N --> O[insert message, mentions, read states]
    O --> P[in-process hub fan-out]
    P --> Q[WS: message.created to users who can view the channel]
```

Downloads go through `GET /api/files/{id}?exp=…&sig=…`. The server only hands
out these signed links (HMAC over file id and expiry, valid 1-2 hours and
stable within an hour so browsers can cache them) inside message and profile
payloads of users who may see them, which lets `<img>` and `<video>` tags load
files without a bearer token. Responses use `Content-Disposition: attachment`
(images, audio and video inline), `X-Content-Type-Options: nosniff` and a
`sandbox` CSP. Storage paths are derived from the UUID only (`xx/yy/<uuid>`
below an `os.Root`), so user-supplied names never reach the filesystem.

### 4.6 Update check

```mermaid
sequenceDiagram
    participant W as Update worker (every 6 h + jitter)
    participant A as Admin (button "Check now")
    participant D as PostgreSQL (server_settings.updates.state)
    participant G as api.github.com
    W->>D: load etag, last result
    A->>W: POST /api/admin/updates/check (MANAGE_UPDATES, rate limited)
    W->>G: GET /repos/ArgonHC/Helium/releases/latest<br/>If-None-Match: etag
    alt 304 Not Modified
        G-->>W: 304 (does not count against the rate limit)
    else 200
        G-->>W: release JSON + ETag
        W->>D: store tag, published_at, body (sanitised markdown), html_url, etag
    end
    W->>W: compare semver(latest) > semver(embedded version)
    W-->>A: WS admin.update_available (to admins only)
```

## 5. Real-time media (SFU)

The SFU is built on **Pion WebRTC v4** and runs in the server process. Each
voice channel with at least one participant is a `Room`; each participant has
two `PeerConnection`s:

- **publisher**: the browser is the offerer (`rtc.publish`) and tells the
  server which transceiver `mid` carries which kind (`mic`, `camera`,
  `screen`, `screen_audio`). Publishing a camera or screen share is a normal
  browser-side renegotiation.
- **subscriber**: the server is the offerer (`rtc.offer`). It carries the N
  audio slots plus the video tracks the client subscribed to, and is
  renegotiated by the server when subscriptions change.

All participants share one UDP port through Pion's ICE UDP mux; the
configured public IP is announced as host candidate.

### 5.1 Active-speaker routing

Forwarding every audio stream to every participant scales as O(n²): 50
participants would mean 2,450 forwarded streams. Helium forwards only the
loudest speakers.

1. Clients send Opus with the **RFC 6464 audio-level header extension** and
   DTX. The SFU reads the level from the RTP header without decoding audio
   (this also works with E2EE, because headers are not encrypted).
2. Every 50 ms, the room computes a smoothed loudness score per publisher
   (exponential moving average over 300 ms, voice activity threshold
   -50 dBov, minimum hold of 500 ms to avoid flapping).
3. The top **N** publishers (`voice.active_speakers`, 3 by default, max 5) are
   assigned to N **audio slots**. Each subscriber has exactly N receive-only
   audio transceivers, negotiated once on join.
4. When the speaker set changes, the SFU re-maps a slot to another publisher.
   RTP sequence numbers and timestamps are rewritten per slot so the
   subscriber's jitter buffer sees one continuous stream; no SDP
   renegotiation is needed.
5. A subscriber never receives its own audio. A participant with
   `PRIORITY_SPEAKER` who is speaking always holds a slot.
6. Speaking indicators for **all** speaking participants (not only the
   forwarded ones) are sent to the room's participants over WebSocket as
   compact level updates (`voice.levels`, max 10 per second), so the UI shows
   who is talking even beyond the forwarded set.
7. The slot → user mapping is sent as `voice.slots`, so clients can apply
   per-user volume and mute to the slot that currently carries a user.

### 5.2 Audio quality

| Setting | Range | Default |
|---|---|---|
| Opus bitrate (`channels.audio_bitrate`) | 16-320 kbit/s | 64 kbit/s |
| Stereo (`audio_stereo`) | on/off | off |
| Music mode (`audio_music_mode`) | disables echo cancellation, noise suppression, AGC, VAD gating and DTX; enables stereo, `maxaveragebitrate` set from the channel bitrate | off |
| Packet time | 20 ms (10 ms optional for low latency) | 20 ms |
| FEC | Opus in-band FEC on, adapts to reported packet loss | on |

The server writes `maxaveragebitrate`, `stereo`, `sprop-stereo`, `useinbandfec`
and `usedtx` into the SDP fmtp line; clients additionally set
`RTCRtpSender.setParameters({encodings: [{maxBitrate}]})`.

### 5.3 Video and screen sharing

- Cameras publish **simulcast** (up to 3 layers, rids `q`/`h`/`f` or
  `l`/`m`/`h`, VP8 or H.264). Screen shares publish one high-resolution layer
  at up to `video.screen_share_max_fps` with `contentHint: "detail"` (or
  `"motion"`).
- Each subscriber requests a quality (`low`, `medium`, `high`) per tile with
  `video.subscribe`, derived from the tile size and its own bandwidth
  estimate. The SFU switches layers on the next keyframe (requesting one with
  a rate-limited PLI) and rewrites sequence numbers and timestamps so the
  decoder sees one continuous stream. Automatic server-side layer selection
  from TWCC estimates is not implemented; clients downgrade on
  `qualitylimitationreason` / packet loss instead.
- Video is forwarded only to subscribers that have the tile visible
  (`video.subscribe` / `video.unsubscribe`), keeping large rooms cheap.
- Tab/system audio from screen sharing is a second audio track routed outside
  the active-speaker slots.

### 5.4 Priority speaker (audio ducking)

When a participant with `PRIORITY_SPEAKER` speaks, the server broadcasts
`voice.priority {user_id, active}`. Clients apply ducking locally: all other
slot `GainNode`s ramp to -12 dB within 100 ms and back within 400 ms after
the priority speaker stops. Ducking is client-side so that it combines with
per-user volume and works with E2EE.

The Raid Voices app (section 6.5) makes members with a priority raid role
priority speakers as well, as long as they have `SPEAK` in the channel. Its
setting `ducking_db` (6-40 dB) replaces the default -12 dB for them; when
several priority speakers talk at once, the strongest ducking applies.

### 5.5 End-to-end encryption (optional, per channel)

- Enabled with `channels.e2ee_enabled`. Uses WebRTC Encoded Transform
  (`RTCRtpScriptTransform`; Insertable Streams fallback for Chromium) to
  encrypt frame payloads with AES-GCM before they reach the SFU.
- Each participant creates an ephemeral ECDH P-256 key pair per join. The
  current key holder (longest-present member) generates a random 256-bit media
  key, encrypts it for every member (ECDH + HKDF + AES-GCM) and distributes it
  through the server, which only relays ciphertext. Keys rotate whenever a
  member leaves and every 10 minutes.
- Members can compare a short **safety code** (derived from all public keys)
  to detect a malicious server injecting keys.
- Key exchange details (`web/src/rtc/e2ee`): the pairwise wrapping key is
  derived with HKDF-SHA-256 from the ECDH secret (salt
  `helium-e2ee:<channel id>`, info `helium-e2ee-wrap:<both user ids, sorted>`)
  and wraps the media key with AES-GCM (AAD `key:<index>`). The key holder is
  the member who joined first; it rotates the key when members join or leave,
  when it takes over from a previous holder, and every 10 minutes. Senders
  switch to a new key one second after it was distributed so that receivers
  have it in time; receivers keep the last four keys.
- Frame format: `header | ciphertext and tag | IV (12 bytes) | key index
  (1 byte)`. The header stays in clear text so that the SFU and the
  depacketizer keep working (Opus: 1 byte, VP8 key frame: 10 bytes, VP8 delta
  frame: 3 bytes) and is authenticated as AES-GCM additional data. Without a
  key, outgoing frames are dropped instead of being sent unencrypted.
- The safety code is 6 groups of 5 digits taken from SHA-256 over the sorted
  `user id:public key` lines of all members.
- Limitations, shown in the UI: browsers without Encoded Transform cannot join
  an E2EE channel; the server still sees metadata (who talks when, audio
  levels).

### 5.6 TURN credentials

The server issues TURN REST API credentials per WebSocket session:

```
username   = "<unix expiry>:<user id>"
credential = base64(HMAC-SHA1(TURN_SECRET, username))
ttl        = TURN_CREDENTIAL_TTL (12 h by default, refreshed on reconnect)
```

coturn validates them with the same shared secret (`use-auth-secret`), refuses
relaying to private, loopback and link-local networks (`denied-peer-ip`) and
only allows the server's own public IP (`allowed-peer-ip`), so TURN cannot be
abused to scan internal networks.

## 6. Backend architecture

### 6.1 Binary and CLI

`helium` is a single static binary (CGO disabled) with subcommands:

| Command | Purpose |
|---|---|
| `helium serve` | Run API, WebSocket hub, SFU and background workers |
| `helium migrate up \| down N \| version` | Apply embedded SQL migrations (golang-migrate) |
| `helium healthcheck` | Container health check: `GET http://127.0.0.1:8080/api/health`, exit 0/1 |
| `helium admin create --username U [--email E] --role administrator --password-stdin` | Create a user (exit code 3 if it exists) |
| `helium admin reset-password --username U --password-stdin` | Reset a password, revoke all sessions |
| `helium admin disable-mfa --username U` | Recovery for administrators who lost their second factor |
| `helium audit verify` | Verify the audit log hash chain |

### 6.2 Packages (`server/internal`)

| Package | Responsibility |
|---|---|
| `config` | Environment parsing and validation, derived keys (HKDF) |
| `version` | Version, commit and build date injected with `-ldflags` |
| `db` | `pgx/v5` pool, migrations runner |
| `store` | Hand-written, parameterised `pgx` queries per aggregate (users, sessions, roles, credentials, invites, settings, audit), transactions |
| `migrations` (`server/migrations`) | Embedded SQL files (`go:embed`) |
| `httpapi` | `chi` router, middleware, JSON helpers, error model (RFC 9457 problem details) |
| `auth` | Argon2id, sessions, access tokens, login/MFA state machine, registration |
| `keys` | HKDF key derivation, AES-256-GCM sealing, random tokens |
| `ratelimit` | GCRA rate limiter in Redis |
| `settings` | Validated server settings with cache and first-start bootstrap from `.env` |
| `mfa` | TOTP (RFC 6238), recovery codes |
| `passkeys` | Passkeys via `go-webauthn/webauthn` |
| `oidc` | OpenID Connect login via `coreos/go-oidc` + `x/oauth2` (PKCE) |
| `federation` | Trust between Helium servers: Ed25519-signed server-to-server protocol, peer sync, sign-in with an account of a trusted server |
| `fedchat` | Shared channels: offers and subscriptions, forwarding of subscribers' changes to the host, delivery of the host's changes, users and files of other servers |
| `rbac` | Permission bits, effective permission calculation, role hierarchy |
| `audit` | Audit log writer and query API |
| `channels` | In-memory channel tree, effective permissions per channel (overwrites), client views |
| `chat` | Messages, mentions, slow mode, word filter, timeouts, custom emoji reactions, threads and pins, read states and receipts, DMs, search, push and preview triggers |
| `files` | Upload pipeline, storage below `os.Root`, quotas, metadata stripping, avatars and custom emojis (WebP), ClamAV client, chunked AES-256-GCM encryption, signed URLs |
| `linkpreview` | OpenGraph fetcher, preview images re-hosted as files |
| `netguard` | HTTP client that refuses non-public addresses at connect time (SSRF protection) |
| `realtime` | WebSocket hub: authentication, presence, typing, event fan-out, emoji and event updates, event reminders, voice signaling, moves, AFK mover, temporary channel cleanup, P2P call signaling, E2EE key relay |
| `sfu` | Pion rooms, active-speaker routing, simulcast layer switching |
| `turn` | TURN credential issuing |
| `push` | Web Push (VAPID key derived from `ENCRYPTION_KEY`); skips users in do not disturb, in their quiet hours, or who muted the conversation |
| `updates` | GitHub release checker |
| `backups` | Database backups from the admin panel and on a schedule, retention, off-site copies to S3 (SigV4) or WebDAV |
| `metrics` | Prometheus text format writer and HTTP request counters for `/metrics` |
| `apps` | App catalog and manager: installation, enabled state, settings and app permissions granted to roles (`apps`, `app_grants`) |
| `apps/raidvoices` | Raid Voices app: raid roles per voice channel and member, priority speakers |
| `apps/wowforever` | WoW Forever app: Blizzard API client, linked characters, background refresh, re-hosted avatars and class icons |
| `apps/soundboard` | Soundboard app: sound library, audio format and duration check, play events to voice channels, cooldown |
| `apps/podcaster` | Podcaster app: voice channel recording from the SFU (one Ogg Opus track per speaker), ZIP and MP3 mix, recovery after restarts, retention |
| `workers` | Message retention, file expiry and blob purge, link preview purge, guest expiry, session cleanup, timeout expiry, event reminders, backup schedule, federation sync, shared channel delivery, WoW character refresh, recording retention |

### 6.3 WebSocket protocol

One WebSocket per browser tab at `wss://<domain>/ws`, subprotocol `helium.v1`.
The full message catalogue is in [`docs/api.md`](api.md#websocket-ws).
Messages are JSON envelopes:

```json
{ "t": "voice.join", "id": "c-42", "d": { "channel_id": "0193...", "password": null } }
```

- `t` type, `id` optional client correlation id (answered by `ack` / `error`
  with the same id), `d` payload. Server events carry a monotonically
  increasing `seq` per connection so clients can detect gaps and resync.
- Authentication: the first frame must be `auth` with the access token
  (within 10 s); tokens never appear in URLs. Clients renew with
  `auth.refresh` before the token expires; the connection is closed 60 s
  after expiry otherwise.
- Heartbeat: WebSocket ping every 25 s.
- Back-pressure: bounded send queue per connection (512 frames); slow
  consumers are disconnected with close code 4005 rather than stalling the hub.
- Message families: `presence.*`, `typing.*`, `message.*`, `channels.*`,
  `voice.*`, `rtc.*` (SDP/ICE with the SFU), `video.*`, `call.*` (P2P),
  `e2ee.*`, `user.*`, `session.*`, `admin.*`, `apps.*` and app events such
  as `raid.*`.
- Single node: the hub holds presence and voice state in memory and fans out
  events in-process. Redis is used for rate limits, caches and short-lived
  authentication state, not for event distribution.

### 6.4 REST API (overview)

| Prefix | Content |
|---|---|
| `/api/health` | Liveness/readiness: `{status, checks: {database, redis}}` (no version, to avoid fingerprinting) |
| `/api/auth/*` | login, logout, refresh, MFA, passkeys, OIDC, registration, invites |
| `/api/users/*` | profile, avatar, settings, volume overrides, sessions, MFA management |
| `/api/channels/*` | tree, CRUD, permission overwrites, messages, read states |
| `/api/dms/*` | DM conversations and messages |
| `/api/files/*` | upload, download, delete |
| `/api/admin/*` | users, roles, invites, settings, audit log, metrics, status, updates, backups and their schedule, webhooks, bots, apps |
| `/api/apps/*` | installed apps and the member endpoints of each app (`/api/apps/raid-voices/*`, `/api/apps/wow-forever/*`, `/api/apps/soundboard/*`, `/api/apps/podcaster/*`) |
| `/api/push/*` | Web Push subscriptions |
| `/api/webhooks/{id}/{token}` | Incoming webhooks (the token in the URL authenticates) |
| `/metrics` | Prometheus metrics, only with `HELIUM_METRICS_TOKEN` |

Bot accounts send `Authorization: Bot <token>` instead of an access token.
They may only read channels, users and messages, post, edit and delete their
own messages, react and upload files; every other endpoint and the WebSocket
answer `403 bot_forbidden` or refuse the token.

### 6.5 Apps

Apps are optional features that ship inside the server binary and the web
app. There is no runtime loading of third-party code: the catalog is the
set of apps compiled in, and an administrator with `MANAGE_SERVER` decides
which of them run on a server.

- Lifecycle: installing an app adds a row to `apps` with the app's default
  settings; switching it off keeps settings and data but hides the app and
  rejects its endpoints (`404 app_disabled`); uninstalling deletes the row,
  its grants and every row of the app's own tables in one transaction. The
  tables of all bundled apps are created by migrations whether the app is
  installed or not.
- Settings are one JSON object per app, validated and normalised by the app
  before they are stored. Members receive the installed and enabled apps
  with their settings in `ready` and `apps.update`.
- Permissions: each app defines its own permission keys (for example
  `raid-voices`/`assign`) instead of using new bits in the 31-bit server
  permission mask. Grants map a key to role ids (`app_grants`); a member
  holds the permission if one of their roles is granted it. Administrators
  always hold every app permission, timed-out members none. On installation
  each key is granted to the roles that hold a matching server permission
  (for example raid `assign`: `MOVE_MEMBERS`, soundboard `play` and
  podcaster `record`: `MUTE_MEMBERS`), except administrator roles. Clients
  compute their app permissions from the grants and their own role ids.
- Server side, an app implements `apps.App` (definition, default settings,
  validation, purge, change hook) and is registered with `apps.Manager` at
  start-up. Hooks into the realtime hub go through narrow interfaces
  (`realtime.AppHooks`), so the hub does not depend on any app.
- Web side, `features/apps` holds the app helpers and one folder per app;
  the admin page `/admin/apps` lists the catalog and renders each app's
  settings form.

Raid Voices (`raid-voices`) stores one raid role per voice channel and
member (`raid_role_assignments`). Roles are defined in the app settings
(key, name, icon, colour, priority); removing a role from the settings
removes it from all members. A priority role makes the member a priority
speaker (section 5.4). Assignments stay when a member leaves, so a raid can
reconnect, and the channel's role list is published as `raid.roles` to the
channel's viewers after every change.

WoW Forever (`wow-forever`) links World of Warcraft: Forever characters to
members (`wow_characters`, unique per region and slug `name-surname`; one
main per member). The server reads them with the client credentials flow
of an API client that the administrator creates on develop.battle.net; the
client secret is sealed with a key derived from `ENCRYPTION_KEY`
(`helium/v1/app-secrets`) and checked with Battle.net when it is saved.
Requests carry no locale, so names arrive in every locale and the client
picks the interface language. Profile and professions are stored as one
normalised JSON document; the avatar and the class icons are copied into the
file storage (purpose `wow_media`; class icons are served publicly at
`/api/apps/wow-forever/class-icons/{id}`), so browsers never contact
Blizzard and the CSP stays `'self'`. A worker refreshes characters every
6 hours (30 per 10-minute run) and removes unused images; a character that
Blizzard stops serving (below level 10, hidden by its player) keeps its last
data and is marked `not_found`. Changes publish `wow.characters` with the
member's main, which clients show next to the name in voice channels.

Soundboard (`soundboard`) keeps short sounds for the whole server
(`soundboard_sounds`, files with purpose `sound`, at most 100 sounds of up
to 4 MiB). The server accepts MP3 (layer III), Ogg Vorbis, Ogg Opus and WAV
and measures the duration without decoding (MP3 frames, Ogg granule
positions, WAV data size) to enforce the configured maximum. Playing a
sound does not touch the SFU: the hub sends `soundboard.play` with a signed
file URL to the participants of the player's voice channel, and every
client downloads the sound once, decodes it with `decodeAudioData` and plays
it through the master bus of its audio engine (own output volume, silent
while deafened, scaled by the listener's soundboard volume). The player must
be connected and audible (not server-muted, SPEAK allowed); a per-member
cooldown (1-60 s) is kept in memory.

Podcaster (`podcaster`) records voice channels on the server. Starting a
recording attaches an audio tap to the channel's SFU room: the room hands
every microphone RTP packet it forwards (so nothing from muted members or
members without SPEAK) to the recorder, which writes one Ogg Opus file per
speaker under `<data>/recordings/<id>/` without decoding. Packets are placed
on the recording's timeline by their RTP timestamp, anchored to the arrival
time of the first packet (again after an SSRC change or more than 2 s of
drift), gaps are filled with Opus silence frames, so all tracks start at the
recording's start and stay in sync. Channels with end-to-end encryption are
not recorded because the SFU only sees encrypted frames. A supervisor stops
the recording when the channel has been empty for 30 s, after the maximum
duration, or when the channel is deleted, gets E2EE or the app is switched
off. The hub publishes `podcaster.recording` to the channel's viewers;
clients show a red REC mark at the channel and play a start tone (also to
members who join later).

After the recording ends, the server packs the tracks into a ZIP (stored,
not compressed: Opus does not compress further) and mixes them into one MP3:
one `opusdec` process per track decodes to 48 kHz float PCM, the server sums
the streams with a soft limiter and pipes 16-bit PCM into `lame` (mono
96 kbit/s, stereo 160 kbit/s for stereo and music-mode channels). The server
image ships `opus-tools` and `lame`; without them the ZIP is still stored and
the recording is marked `mix_error: unavailable`. Both results are files with
purpose `recording` (encrypted at rest when upload encryption is on, not
counted against quotas). Recordings are processed one at a time. A recording that was running when the
server stopped is finished at the next start from the tracks written so far
(an Ogg page is written per second of audio and synced to disk every 5 s; a
cut last page is dropped) with `stop_reason: restart`. A worker deletes finished recordings
after the configured retention (default 30 days) every hour.

## 7. Frontend architecture

- **Stack:** React, TypeScript, Vite, Tailwind CSS, Zustand stores,
  TanStack Query for REST, React Router, i18next (English and German),
  `vite-plugin-pwa` (Workbox, `injectManifest`) for the service worker.
- **Layers (`web/src`):**

| Directory | Content |
|---|---|
| `api/` | REST client (`http.ts`), WebSocket client (`ws.ts`), typed wire format (`types.ts`), WebAuthn conversion, permission bits |
| `stores/` | Zustand stores: session, real-time state (pure reducer over server events), message history with optimistic sends, voice, calls, preferences, toasts |
| `audio/` | Audio engine, gate (VAD/PTT) worklet, RNNoise, devices, push-to-talk, companion client, interface sounds, mixer math |
| `rtc/` | SFU session, P2P call session, connection statistics, quality governor, SDP helpers, E2EE worker and key management |
| `app/` | Router with route guards, connection wiring between the socket and the stores |
| `components/` | Shared UI: dialogs, menus, tabs, tables, form controls, Markdown renderer, level meter |
| `features/` | Channels (tree, drag and drop, channel dialog), chat (composer, attachments, search), voice stage, users and moderation, settings dialog, admin helpers, apps (`features/apps/<app>`) |
| `pages/` | Sign-in, registration, MFA enrollment, application shell, admin dashboard incl. the apps page (lazy-loaded) |
| `i18n/` | English and German texts; German is type-checked against the English keys |
| `pwa/` | Service worker (precache, navigation fallback, Web Push), registration and update prompt |

- **Session:** the access token lives in memory only. On start the app calls
  `/api/auth/refresh` (HttpOnly cookie, header `X-Helium-Request: 1`); a
  token is renewed 60 s before it expires, and a request that fails with
  `401 unauthenticated` is refreshed and retried once. Refreshes are
  serialised across tabs with the Web Locks API because refresh tokens rotate
  and a reused one revokes the session. Session-ending errors
  (`session_invalid`, `account_disabled`, `banned`, ...) sign the tab out.
  OIDC results arrive as URL fragments (`/#sso=1`, `/login#mfa=...`,
  `/login#error=...`) and are removed from the address bar immediately.
- **WebSocket:** one connection per tab (`helium.v1`). The client sends the
  token as first frame, correlates requests with `ack`/`error` by id, pings
  every 30 s, and reconnects with full-jitter backoff (1 s base, 30 s cap;
  at least 10 s after close code 4008 and 1 s after 4010). Close codes 4001
  and 4004 refresh the token before reconnecting, 4003 signs the tab out. A
  new `ready` replaces the whole real-time state; loaded message histories
  are marked stale and reloaded. Voice sessions are rejoined automatically
  after a reconnect.
- **Audio engine (per tab, one 48 kHz `AudioContext`):**

```
getUserMedia (echoCancellation, autoGainControl, noiseSuppression*)
   │
   ▼
MediaStreamSource ─▶ RNNoise AudioWorklet (WASM, optional) ─▶ GainNode (mic gain)
   │                                                               │
   │                                                               ▼
   │                  gate AudioWorklet (level meter, VAD / PTT / mute) ─▶ MediaStreamDestination ─▶ RTCRtpSender (Opus)
   ▼
loopback self-test (local only)

RTCRtpReceiver slot k ─▶ GainNode (per-user volume 0-200 %, ducking) ─▶ master GainNode (output volume, deafen) ─▶ destination (setSinkId)
```

  `*` browser noise suppression is disabled when RNNoise is active, so the two
  do not fight each other.
  - The gate runs in an AudioWorklet so that background tabs are not
    throttled. Voice activity uses the RMS level with a threshold (default
    -50 dBFS), 6 dB hysteresis and a hold time (default 300 ms); the gain
    ramps with 5 ms attack and 60 ms release to avoid clicks.
  - The send track of the `MediaStreamDestination` survives device changes,
    so switching microphones needs no renegotiation.
  - Remote audio is routed through Web Audio; Chromium additionally needs the
    stream attached to a muted media element before Web Audio receives it.
  - Per-user volume and mute are stored on the server
    (`/api/users/me/volumes`). While a priority speaker talks, everybody else
    is ducked by 12 dB (100 ms down, 400 ms up).
  - Interface sounds (join, leave, mute, message, call) are synthesised with
    Web Audio; packs: classic, soft, off.
- **Voice (SFU) session:** two `RTCPeerConnection`s per channel as described
  in section 5. The subscriber offer comes from the server after
  `voice.join`; the client maps its audio slots to users through the
  `voice.slots` events and `a=msid` lines, asks for `stereo=1` in its answer
  and publishes microphone, camera (simulcast `q`/`h`/`f`) and screen through
  the publisher connection. Codec order prefers VP8 (VP8 only with E2EE). A
  quality governor lowers the requested video layer when packet loss exceeds
  8 % or the available bandwidth per video falls below 300 kbit/s, and raises
  it again after 10 good seconds.
- **Calls:** 1:1 calls use "perfect negotiation" (the callee is the polite
  peer) over `call.signal`; the caller restarts ICE once if the connection
  fails. Starting or accepting a call leaves the voice channel.
- **Push-to-talk:** a configurable key or mouse button in the focused tab
  (ignored while typing in text fields), with a configurable release delay.
  The desktop app reads global hotkeys itself (see *App shells* below); in
  a browser an optional local companion can forward them because browsers
  cannot capture keys in the background. Companion protocol
  (WebSocket `ws://127.0.0.1:47321`, subprotocol `helium-companion.v1`): the
  app sends `{"t":"hello","token":"<pairing token>"}`; the companion checks
  the token and the `Origin` header and answers `{"t":"ok"}` (or closes with
  4001), then sends `{"t":"ptt","active":true|false}` and
  `{"t":"action","action":"toggle_mute"|"toggle_deafen"}`.
- **Preferences:** account-wide audio settings are stored on the server
  (`/api/users/me/settings`, key `audio`) and cached in `localStorage`;
  device choices and the companion token stay on the device. Stored values
  are validated against the schema before use.
- **Connection HUD:** `RTCPeerConnection.getStats()` every second: RTT,
  jitter, packet loss, bitrate, codec, candidate type (host/srflx/relay).
- **PWA:** the service worker precaches the build (including the RNNoise
  WASM files), serves the app shell for navigations except `/api` and `/ws`,
  shows Web Push notifications (only same-origin paths are opened on click)
  and re-registers expired push subscriptions. New versions are announced in
  the app and activated on request.
- **Security:** access token kept in memory only; refresh via HttpOnly
  cookie; no `dangerouslySetInnerHTML` (enforced by ESLint; Markdown is
  rendered to React elements with an allow-list); no inline scripts; all
  assets self-hosted (no CDNs, no external fonts). The end-to-end tests run
  under the production Content Security Policy.
- **App shells (`clients/`):** the Android and iOS apps (Capacitor) and the
  desktop apps (Tauri on Windows and macOS, Electron on Linux) bundle only a
  server picker (`clients/connect`, checks `GET /api/client`) and then load the chosen
  server's own web app, so the app always matches the server version. The
  web app detects the shell (`src/native/shell.ts`) and lazy-loads its
  integration (`src/native/mobile.ts`, `src/native/desktop.ts`):
  - *Mobile:* a foreground service (Android, types microphone and media
    playback, wake and Wi-Fi locks) or background audio (iOS) keeps voice
    channels and calls running with the screen off; the ongoing Android
    notification offers mute and leave. Native push (FCM/APNs, credentials
    entered under Admin › Integrations) replaces Web Push; the WebSocket is
    closed 30 seconds after the app went to the background unless voice or
    a call is active, so the server treats the user as offline and pushes.
    Notifications while connected are local notifications.
  - *Desktop:* closing the window keeps Helium in the tray. A polling thread
    reads the push-to-talk, mute and deafen keys (Windows
    `GetAsyncKeyState`, macOS Core Graphics with Input Monitoring) only while the web app asks for them, i.e. during a voice channel or
    call; binding changes are rate limited. The server's origin gets a
    runtime capability for the app's commands only.
  - *Linux (`clients/linux`):* Tauri uses the web view of the system, and
    WebKitGTK has no WebRTC, so the Linux app brings Chromium with Electron.
    Its preload script offers the part of Tauri's interface that the picker
    and `src/native/desktop.ts` use, and the main process checks the origin
    of every call. Wayland gives no program access to the keyboard of
    others; the keys are registered with the `GlobalShortcuts` desktop portal
    (`src/portal.js`, `src/hotkeys.js`), which reports press and release.
    The user picks them in a dialog of the system; `hotkey_status` returns
    them as `system`, and the web app shows them instead of its own key
    fields. The system withholds such a key from all other programs, so the
    shortcuts are registered only during voice. Shipped as a Flatpak, which
    installs on image-based systems such as Bazzite without layering.
  - *All:* other sites open in the system browser. A sign-in with an
    identity provider or another Helium server first calls
    `beforeExternalNavigation()`, which lets other https sites load in the
    app for 15 minutes or until the server's origin is back. Signed file
    links (`/api/files/…`) open in the system browser.
  - *Downloads:* the update checker (`internal/updates`) also stores the
    newest installer of each platform from the GitHub releases. Platforms
    are looked up separately, because a new release has no installers until
    its builds are done. The web app offers them on the dashboard, in the
    settings and on the public page `/download`; browsers download directly
    from GitHub.

## 8. Security architecture

### 8.1 Threat model

| Asset | Threat | Main controls |
|---|---|---|
| Accounts | Credential stuffing, brute force, phishing | Argon2id, rate limits, lockout, TOTP, passkeys (phishing resistant), audit log |
| Sessions | Token theft (XSS), CSRF, replay | Strict CSP, in-memory access tokens, HttpOnly SameSite=Strict refresh cookie, CSRF header, refresh rotation with reuse detection |
| Conversations | Eavesdropping, server compromise | TLS 1.3, DTLS-SRTP, optional E2EE for voice/video, retention policies |
| Server | Malicious uploads, SSRF, injection, DoS | Magic-byte validation, re-encoding, ClamAV, SSRF-safe fetcher, parameterised SQL, size limits, rate limits, bounded queues |
| Infrastructure | Lateral movement after container compromise | Non-root containers, `cap_drop: ALL`, read-only root FS, internal network without internet, least-privilege DB role |
| Audit trail | Covering tracks | Append-only table (privileges + triggers), SHA-256 hash chain, verification endpoint |
| Privacy | IP leaks to third parties, metadata in images | Server-side link preview proxy, no third-party assets, EXIF/GPS stripping, optional relay-only calls |

### 8.2 Transport security

- Caddy: TLS 1.2+ with TLS 1.3 preferred (Caddy defaults: modern AEAD
  ciphers only), HSTS (2 years), HTTP/3. Caddy does not obtain certificates
  itself: it fetches them from the server during the handshake (see
  [HTTPS certificates and the domain](#https-certificates-and-the-domain)).
- The server gets Let's Encrypt certificates via HTTP-01 for public names and
  creates self-signed ones for `localhost`, `*.local`, `*.lan`, IP addresses
  and other private names (`HELIUM_TLS_MODE` overrides the detection).
  Administrators can also import their own certificate.

#### HTTPS certificates and the domain

Since 0.5.0 the Go server owns the HTTPS certificates, so administrators can
manage them and change the domain from the admin panel (`/admin/domain`,
Administrator only) without touching Caddy:

- **Storage.** Table `tls_certificates` (migration 000021): one row per
  domain with source (`letsencrypt`, `self_signed`, `custom`), the PEM chain
  and the private key sealed with AES-GCM (key purpose `helium/v1/tls-keys`,
  domain as associated data). Internal settings: `server.domain` (domain set
  in the admin panel), `tls.mode`, `tls.acme_account` (sealed account key),
  `tls.renewal` (last attempt, failures, next attempt).
- **Serving.** The Caddyfile has a catch-all `https://` site with
  `tls { get_certificate http http://server:8081/internal/tls/certificate }`.
  The internal listener (`HELIUM_INTERNAL_ADDR`, default port 8081, not
  routed by Caddy) answers with chain + key for the current domain, the
  previous domain (until its certificate expires) and prepared domains, and
  `204` for anything else. Caddy does not cache these certificates, so a
  renewal or domain change applies to the next handshake. A deny-all
  `on_demand_tls` permission keeps Caddy from requesting certificates for
  unknown names.
- **ACME.** HTTP-01 only. Caddy's `http://` site proxies
  `/.well-known/acme-challenge/*` to the server and redirects everything else
  to HTTPS. Before contacting the CA the server checks the DNS record against
  `HELIUM_PUBLIC_IP` (a mismatch is only a warning) and sends a request
  through Caddy (`HELIUM_PROXY_HTTP_ADDR`, default `caddy:80`) to make sure the
  challenge path reaches it. The account is registered on first use; an
  e-mail address is optional.
- **Renewal.** A background loop renews Let's Encrypt certificates when less
  than a third of their lifetime (at most 30 days) is left, with backoff after
  failures (2 min, 10 min, 30 min, 1 h, 3 h, then every 6 h), renews
  self-signed certificates yearly, warns about expiring imported ones, and
  deletes expired certificates of unused domains. Without any certificate it
  creates a self-signed one so HTTPS works from the first start.
- **Domain change.** An administrator first gets a certificate for the new
  domain (Let's Encrypt job with step-by-step progress, self-signed, or
  import), then switches. The switch stores `server.domain`, writes an audit
  entry `server.domain_changed` and restarts the process in place
  (graceful shutdown, then `exec` of the same binary). At startup the
  stored domain wins while `HELIUM_DOMAIN` still names it or the domain the
  switch came from; any other value means someone edited `.env`, and that
  value wins. `scripts/update.sh` and `restore.sh` write the
  effective domain back into `.env` (`helium domain`).
- **Old address.** The previous domain keeps its certificate until it
  expires; `/api/auth/config` returns `moved_to` when requested under it and
  the web app redirects there. Passkeys are bound to the old domain (WebAuthn
  RP ID) and must be set up again; federation peers learn the new URL in the
  next sync (`url` in sync requests and responses, verified via
  `/api/federation/info` with the same server ID and key).
- WebRTC media: DTLS 1.2 + SRTP (AES-GCM or AES-CM profiles) is mandatory in
  WebRTC; the SFU terminates DTLS per participant.
- Internal traffic (Caddy to server, server to PostgreSQL/Redis) stays on
  isolated Docker bridge networks on the same host.

### 8.3 Authentication

**Passwords:** Argon2id (`golang.org/x/crypto/argon2`) with m = 64 MiB,
t = 3, p = 2, 16-byte salt, 32-byte key, encoded in PHC string format. A
bounded worker pool (4 concurrent hashes) protects memory during login bursts.
Parameters are upgraded transparently on the next successful login. Minimum
length 12, maximum 256, checked against a list of common passwords.

**Tokens:**

| Token | Format | Lifetime | Storage |
|---|---|---|---|
| Access token | JWT HS256 signed with a key derived from `JWT_SECRET`; claims `sub`, `sid`, `stm` (security stamp), `iat`, `exp`, `aud` | 10 min | Browser memory |
| Refresh token | 256-bit random, SHA-256 hashed in `sessions` | `security.session_ttl_hours` (30 days), idle timeout 7 days | HttpOnly, Secure, SameSite=Strict cookie, path `/api/auth` |
| MFA challenge | 256-bit random, single use | 5 min | Redis |

Refresh tokens rotate on every use; presenting the previous token again revokes
the whole session (`token_reuse`). Changing the password, "log out
everywhere", disabling the account or a ban rotates the user's
`security_stamp`, which invalidates outstanding access tokens immediately
(the stamp is cached in Redis for the check).

**CSRF:** API requests are authenticated with the `Authorization: Bearer`
header, which browsers never attach automatically, so they are not exposed to
CSRF. The only cookie-authenticated endpoints are `POST /api/auth/refresh`
and `POST /api/auth/logout`; they additionally require the custom header
`X-Helium-Request: 1` (cross-site forms cannot set it and cross-origin
scripts would need a CORS preflight, which is never granted) and reject a
foreign `Origin`. Together with the SameSite=Strict cookie this blocks
cross-site requests. Several browser tabs share one refresh cookie; the web
app serialises refreshes with the Web Locks API so a rotated token is never
presented twice (which would trigger reuse detection).

**MFA:**

- TOTP per RFC 6238 (SHA-1, 6 digits, 30 s, ±1 step), secrets encrypted at
  rest, replay protection per time step, QR code generated client-side from
  the `otpauth://` URI.
- 10 single-use recovery codes (80 bits each), stored as HMAC-SHA-256.
- Enforcement: `security.mfa_required_for_admins` (default on) and
  `security.mfa_required_for_all`; affected users must enrol before they get
  a full session.

**Passkeys / WebAuthn:** RP ID = `HELIUM_DOMAIN`, user verification required,
resident keys preferred (passwordless sign-in), also usable as second factor.
Sign counters and backup flags are stored and checked.

**OIDC:** authorization code flow with PKCE (S256), `state` and `nonce`,
issuer and audience validation, optional group-to-role mapping
(`HELIUM_OIDC_ADMIN_GROUP`). Accounts are linked by `(provider, subject)`,
never by e-mail alone.

**Federation:** Helium servers can trust each other, similar to trusts
between directory domains. Administrators add the other server's address and
confirm the fingerprint of its Ed25519 key (derived from `ENCRYPTION_KEY`);
the connection becomes active once both sides added each other. Each side
decides whether the other server's users may sign in (one-way or two-way
trust); trust is not transitive. A sign-in works like an OIDC authorization
code flow between the servers: the user signs in and agrees on the home
server, which hands a one-time code (2 minutes, bound to the target server
and a nonce) to the browser; the target server redeems it with a signed
request and binds the state to the browser with a `SameSite=Lax` cookie.
All server-to-server requests and answers are signed (sender, audience,
timestamp ±5 minutes, single-use nonce, body hash), redirects are not
followed, and changed keys must be confirmed by an administrator. Accounts
of other servers' users are linked by `(home_server_id, home_user_id)`,
never get a role with the Administrator permission automatically, and have
no local password, passkey, second factor or SSO link: their home server
stays responsible for them. A minute sync revokes their sessions when the
home server disables them, and withdrawing trust or removing a peer revokes
all sessions of its users at once. Peer addresses are entered by
administrators with MANAGE_SERVER; they must use HTTPS and may point to
private addresses, so servers in one LAN or VPN can be connected. See
[the API documentation](api.md#federation) for the protocol.

**Shared channels:** connected servers can share text channels, independent
of sign-in trust. The owning server (host) is authoritative: subscribers keep
a local copy with the host's message ids, forward their members' messages,
edits, deletions and reactions to the host and store them once it accepted
them; the host numbers every change of a shared channel's messages
(`messages.share_seq`, trigger with a per-channel advisory lock) and pushes
the full state of changed messages to each subscriber, retried by a worker.
Authors of other servers are accounts with status `remote` (no sign-in, not
listed as members), identified by their home server and id there. A host
only accepts authors of the requesting server, and a subscriber never lets a
host change its own members' messages or create messages in their name that
it did not forward (unless the host lets its members sign in there).
Attachments are copied over a signed file endpoint whose answer is signed
over the file's hash. See [the API documentation](api.md#shared-channels).

**Registration modes:** `closed` (admins create users), `invite` (invite
link required) and `open`; open registration can require admin approval
(`account_status = pending_approval`). Invite codes are 128-bit random values
stored as SHA-256 hashes with expiry, use limit and target role; guest invites
create temporary accounts that expire automatically.

### 8.4 Authorization (RBAC)

Permissions are bits in a 64-bit integer:

| Bit | Permission | Admin | Mod | User | Guest |
|---|---|:-:|:-:|:-:|:-:|
| 0 | `ADMINISTRATOR` (implies all) | ✓ | | | |
| 1 | `MANAGE_SERVER` | ✓ | | | |
| 2 | `MANAGE_ROLES` | ✓ | | | |
| 3 | `MANAGE_CHANNELS` | ✓ | | | |
| 4 | `MANAGE_USERS` | ✓ | | | |
| 5 | `VIEW_AUDIT_LOG` | ✓ | | | |
| 6 | `MANAGE_INVITES` | ✓ | | | |
| 7 | `MANAGE_UPDATES` | ✓ | | | |
| 8 | `MANAGE_BACKUPS` | ✓ | | | |
| 9 | `KICK_MEMBERS` | ✓ | ✓ | | |
| 10 | `BAN_MEMBERS` | ✓ | ✓ | | |
| 11 | `MUTE_MEMBERS` (server mute) | ✓ | ✓ | | |
| 12 | `DEAFEN_MEMBERS` | ✓ | ✓ | | |
| 13 | `MOVE_MEMBERS` | ✓ | ✓ | | |
| 14 | `MANAGE_MESSAGES` | ✓ | ✓ | | |
| 15 | `PRIORITY_SPEAKER` | ✓ | ✓ | | |
| 16 | `BYPASS_CHANNEL_LIMITS` (full channels, passwords, slow mode) | ✓ | ✓ | | |
| 17 | `VIEW_CHANNEL` | ✓ | ✓ | ✓ | ✓ |
| 18 | `CONNECT` | ✓ | ✓ | ✓ | ✓ |
| 19 | `SPEAK` | ✓ | ✓ | ✓ | ✓ |
| 20 | `USE_VOICE_ACTIVITY` (otherwise push-to-talk only) | ✓ | ✓ | ✓ | ✓ |
| 21 | `VIDEO` | ✓ | ✓ | ✓ | |
| 22 | `SCREEN_SHARE` | ✓ | ✓ | ✓ | |
| 23 | `SEND_MESSAGES` | ✓ | ✓ | ✓ | ✓ |
| 24 | `ATTACH_FILES` | ✓ | ✓ | ✓ | |
| 25 | `EMBED_LINKS` | ✓ | ✓ | ✓ | |
| 26 | `MENTION_EVERYONE` (also roles that do not allow mentions) | ✓ | ✓ | | |
| 27 | `CREATE_TEMP_CHANNELS` | ✓ | ✓ | ✓ | |
| 28 | `DIRECT_MESSAGES` | ✓ | ✓ | ✓ | |
| 29 | `P2P_CALLS` | ✓ | ✓ | ✓ | |
| 30 | `CHANGE_NICKNAME` | ✓ | ✓ | ✓ | |

Effective permissions in a channel:

```
base       = OR(permissions of all roles of the user)
if base has ADMINISTRATOR: return ALL
perms      = base
for each ancestor and the channel itself (root first):
    perms = (perms & ~everyone_overwrite.deny) | everyone_overwrite.allow
    deny  = OR(deny_bits  of role overwrites for the user's roles)
    allow = OR(allow_bits of role overwrites for the user's roles)
    perms = (perms & ~deny) | allow
    perms = (perms & ~user_overwrite.deny) | user_overwrite.allow
perms = (perms & CHANNEL_SCOPED) | (base & ~CHANNEL_SCOPED)
if guest: perms &= ~GUEST_FORBIDDEN ; if server-muted: perms &= ~(SPEAK|VIDEO|SCREEN_SHARE)
if timed out: perms &= ~TIMEOUT_DENIED
if not VIEW_CHANNEL: perms = 0
```

`CHANNEL_SCOPED` are the bits overwrites can change: bits 17-30 plus
`MANAGE_CHANNELS` and the moderation bits except `BAN_MEMBERS`. All other
management bits are server-wide and come from the roles only. Allowing
`MANAGE_CHANNELS` on a category delegates its channels (create, edit, sort,
delete inside it); the top level and the AFK channel need it server-wide.

An overwrite without role and user is the "everyone" overwrite (migration
000015). A private channel or category is `everyone: deny VIEW_CHANNEL`
plus `allow VIEW_CHANNEL` for the roles or members that may see it; roles
created later stay locked out. Channel views carry `private` when the
everyone overwrites hide the channel or one of its parents. Members can only
change overwrite bits they hold in the channel and cannot remove their own
VIEW_CHANNEL or MANAGE_CHANNELS there (administrators are exempt).

Role hierarchy: a member can only kick/ban/mute/move users whose highest role
position is lower than their own, and can only assign roles below their own.
System roles cannot be deleted; the last administrator cannot be demoted.

### 8.5 Abuse protection and rate limits

Token buckets in Redis (key: IP and/or user):

| Action | Limit |
|---|---|
| Login (per IP) | 10/min, burst 20 |
| Login (per account) | 5 failures/15 min, then exponential lockout (max 1 h) |
| MFA verification | 5/5 min per challenge and per account |
| Registration / invite redemption | 5/h per IP |
| Password reset | 3/h per account and per IP |
| Messages | 10/10 s per user (plus channel slowmode) |
| Reactions | 30/10 s per user, burst 20 |
| Uploads | 20/10 min per user, quotas per user and server |
| Update check button | 1/min |
| WebSocket messages | 50/s per connection, signaling 20/s |
| API (general) | 300/min per user (bot accounts included) |
| Incoming webhooks | 30/min per webhook, plus 120/min per IP |

Bans are checked at login, refresh, WebSocket connect and voice join; IP bans
use `inet` containment (`<<=`) on CIDR ranges.

### 8.6 HTTP security headers

Set by Caddy for every response: `Strict-Transport-Security`,
`Content-Security-Policy` (`default-src 'self'`, no inline scripts, `wasm-unsafe-eval`
only for RNNoise, `frame-ancestors 'none'`, `connect-src 'self' wss://<host> ws://127.0.0.1:47321`
(the loopback address is the optional push-to-talk companion)),
`X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`,
`Referrer-Policy: no-referrer`, `Cross-Origin-Opener-Policy: same-origin`,
`Cross-Origin-Resource-Policy: same-origin` and a `Permissions-Policy` that
allows microphone, camera and display capture only for the app itself. API
responses add `Cache-Control: no-store`.

### 8.7 Uploads, link previews and SSRF

- Uploads: see [4.5](#45-chat-messages-and-file-uploads). The type is
  detected from the content (magic bytes) and checked against
  `uploads.blocked_mime_types` including parent types. JPEG, PNG, GIF and
  WebP are checked for dimension limits (max 50 megapixels, 20,000 px per
  side) and their metadata is removed without re-encoding: JPEG APP1-APP15
  segments (EXIF, XMP, IPTC) and comments (ICC profiles are kept), PNG
  `tEXt`/`zTXt`/`iTXt`/`eXIf`/`tIME`, GIF comments and application
  extensions, WebP `EXIF`/`XMP ` chunks. JPEGs with an EXIF orientation are
  rotated and re-encoded. Avatars are center-cropped to 256×256 and encoded
  as WebP. SVG and HTML are blocked by default and never served inline.
  Metadata in audio, video and documents is not modified.
- Link previews (off by default): only `http`/`https` on ports 80/443; every
  connection (including redirects, max 3) is checked at dial time, so
  private, loopback, link-local, CGNAT, documentation and multicast ranges
  are refused even after DNS rebinding; no proxy is used; 8 s timeout, 1 MiB
  HTML limit; preview images (JPEG/PNG/GIF/WebP, max 5 MiB) go through the
  upload pipeline and are served from Helium, so clients never contact the
  linked site. Web Push endpoints use the same client (HTTPS on 443 only).

### 8.8 Encryption at rest and key management

`ENCRYPTION_KEY` (32 random bytes) is the root key. Purpose-specific keys are
derived with HKDF-SHA-256:

| Info string | Use |
|---|---|
| `helium/v1/totp` | AES-256-GCM encryption of TOTP secrets |
| `helium/v1/recovery-hmac` | HMAC key for recovery codes |
| `helium/v1/files-kek` | Wraps per-file data keys (AES-256-GCM) when upload encryption is on |
| `helium/v1/vapid` | Seed of the Web Push VAPID P-256 key pair |
| `helium/v1/token-hmac` | Signatures of file download links |
| `helium/v1/backup-secrets` | AES-256-GCM encryption of the S3 secret key and WebDAV password of the backup schedule |
| `helium/v1/federation-ed25519` | Seed of the Ed25519 key that signs federation requests and answers |
| `helium/v1/jwt` (from `JWT_SECRET`) | Access token signatures |

Ciphertexts carry a key version byte so keys can be rotated with
`helium admin rotate-keys`. Losing `ENCRYPTION_KEY` makes TOTP secrets and
encrypted files unrecoverable; the installer reminds the operator to back up
`.env`, and every backup contains a copy (root-only).

### 8.9 Audit log

Append-only table `audit_log`:

- The runtime role `helium_app` has only `INSERT` and `SELECT` on it; `UPDATE`,
  `DELETE` and `TRUNCATE` are revoked, and triggers reject them even for the
  owner.
- Each row stores `prev_hash` and `hash = SHA-256(prev_hash || canonical(row))`,
  computed by a database trigger under an advisory lock, so the chain is
  linear even with concurrent writers. `helium_audit_verify()` returns the
  first broken row; the admin panel shows the result.
- Recorded events (non-exhaustive): `auth.login.success|failure`,
  `auth.logout`, `auth.mfa.enabled|disabled|failure`,
  `auth.passkey.added|removed`, `auth.session.revoked`,
  `user.created|updated|approved|disabled|deleted`, `user.role.assigned|removed`,
  `role.created|updated|deleted`, `channel.created|updated|deleted`,
  `moderation.kick|ban|unban|mute|deafen|move`, `message.deleted_by_moderator`,
  `invite.created|revoked|used`, `settings.updated`,
  `system.update.available|started|completed|rolled_back`,
  `system.backup.created|deleted`, `system.started`,
  `federation.peer.added|updated|removed|connected|disconnected|key_changed`,
  `federation.login.authorized`, `federation.user_created`,
  `federation.users.revoked`,
  `federation.channel.shared|unshared|accepted|left`,
  `app.installed|configured|enabled|disabled|uninstalled`,
  `app.wow_forever.character_removed` (a character removed by someone else),
  `app.soundboard.sound_created|updated|deleted`,
  `app.podcaster.recording_started|stopped|deleted`.
- Passwords, tokens, codes and message contents are never logged.

### 8.10 Container and host hardening

| Measure | caddy | server | postgres | redis | coturn |
|---|:-:|:-:|:-:|:-:|:-:|
| Non-root process | root + `NET_BIND_SERVICE` only | ✓ (uid 10001) | ✓ (after init) | ✓ | ✓ |
| `cap_drop: ALL` | ✓ | ✓ | | ✓ (+CHOWN/SETUID/SETGID for entrypoint) | ✓ |
| `no-new-privileges` | ✓ | ✓ | ✓ | ✓ | ✓ |
| Read-only root FS | ✓ | ✓ | | ✓ | ✓ |
| No internet access | | | ✓ | ✓ | |
| Published ports | 80, 443 | 50000/udp | none | none | host network |

Secrets live only in `.env` (mode 0600) and are generated from
`/dev/urandom` by the installer. Redis disables dangerous commands
(`FLUSHALL`, `FLUSHDB`, `CONFIG`, `DEBUG`). PostgreSQL uses SCRAM-SHA-256 and
data checksums.

### 8.11 Privacy

- No analytics, no external fonts or CDNs, STUN/TURN only on the own server.
- Retention policies (`retention.message_days`, `retention.file_days`, per
  channel `retention_days`) delete old messages hourly and old attachments
  every 10 minutes; unattached uploads expire after 24 hours.
- Guests and deleted accounts: messages are kept as "deleted user" unless an
  admin purges them; files are deleted with the account.
- Users can choose relay-only P2P calls so peers never learn their IP.

## 9. Data model

The schema is defined in [`server/migrations`](../server/migrations).

```mermaid
erDiagram
    users ||--o{ user_roles : has
    roles ||--o{ user_roles : grants
    users ||--o{ sessions : owns
    users ||--o{ mfa_recovery_codes : owns
    users ||--o{ webauthn_credentials : owns
    users ||--o{ oidc_identities : links
    users ||--o{ push_subscriptions : owns
    users ||--o{ notification_overrides : sets
    users ||--o| notification_prefs : has
    users ||--o| user_settings : has
    users ||--o{ user_volume_overrides : sets
    invites ||--o{ invite_uses : "used by"
    roles ||--o{ invites : assigns
    channels ||--o{ channels : parent
    channels ||--o{ channel_permission_overwrites : has
    channels ||--o{ messages : contains
    dm_conversations ||--o{ messages : contains
    dm_conversations ||--o{ calls : has
    messages ||--o{ message_attachments : has
    files ||--o{ message_attachments : "attached as"
    messages ||--o{ message_mentions : mentions
    messages ||--o{ message_link_previews : has
    link_previews ||--o{ message_link_previews : "shown in"
    users ||--o{ read_states : tracks
    users ||--o{ bans : "banned by"
    users ||--o{ files : uploads
    users ||--o| bot_tokens : "signs in with"
    channels ||--o{ webhooks : "posted into by"
    webhooks ||--o{ messages : posts
    apps ||--o{ app_grants : grants
    roles ||--o{ app_grants : "holds app permission"
    channels ||--o{ raid_role_assignments : has
    users ||--o{ raid_role_assignments : "plays as"
    federation_peers ||--o{ users : "home server of"
    channels ||--o{ channel_shares : "shared as"
    federation_peers ||--o{ channel_shares : receives
    channels ||--o| channel_links : "copy of"
    users ||--o{ wow_characters : links
    files ||--o| wow_characters : "avatar of"
    files ||--o| wow_class_icons : "icon of"
    files ||--|| soundboard_sounds : "audio of"
    channels ||--o{ podcaster_recordings : "recorded in"
    users ||--o{ podcaster_recordings : "started by"
    podcaster_recordings ||--o{ podcaster_tracks : has
    users ||--o{ podcaster_tracks : "speaker of"
    files ||--o| podcaster_recordings : "ZIP and MP3 of"
```

| Table | Purpose |
|---|---|
| `server_settings` | Runtime configuration (key/value JSON), editable in the admin panel |
| `roles`, `user_roles` | RBAC roles with permission bits and hierarchy position |
| `users` | Accounts, status, presence preference, MFA state, server mute/deafen |
| `sessions` | Refresh token hashes, device info, revocation |
| `mfa_recovery_codes`, `webauthn_credentials`, `oidc_identities` | Additional authentication factors and SSO links |
| `invites`, `invite_uses` | Invite links with expiry, use limits and roles |
| `channels`, `channel_permission_overwrites` | Category/voice/text tree with audio settings, limits, passwords, temporary/AFK flags |
| `dm_conversations`, `calls` | Direct messages and P2P call history |
| `messages`, `message_mentions`, `message_attachments` | Chat with full-text index (`search_vector`); `messages.mention_roles` holds mentioned roles |
| `message_reactions`, `custom_emojis` | Emoji reactions and the server's own emojis |
| `events`, `event_rsvps` | Scheduled events with answers and reminder state |
| `link_previews`, `message_link_previews` | Cached, proxied OpenGraph data |
| `read_states` | Unread markers and mention counters |
| `files` | Uploaded file metadata, scan status, encryption metadata |
| `bans` | Account and IP range bans (temporary or permanent) |
| `user_settings`, `user_volume_overrides` | Client preferences and per-user volume (0-200 %) |
| `push_subscriptions` | Web Push endpoints |
| `notification_overrides`, `notification_prefs` | Notification level and mute per channel or DM, quiet hours |
| `webhooks`, `bot_tokens` | Incoming webhooks per channel and tokens of bot accounts (`users.is_bot`), both stored as SHA-256 hashes |
| `apps`, `app_grants` | Installed apps with enabled state and settings, app permissions granted to roles |
| `raid_role_assignments` | Raid Voices: raid role per voice channel and member |
| `federation_peers` | Connected Helium servers: address, public key, status, trust, default role for their users, last sync; `users.home_server_id`/`home_user_id` mark accounts of their users |
| `channel_shares`, `channel_links`, `federation_files` | Shared channels: this server's channels offered to peers (with delivery position), peers' channels offered here and their local copies, and copied files of other servers |
| `wow_characters`, `wow_class_icons` | WoW Forever: linked characters with their normalised Blizzard data, main flag and refresh state; cached class icons |
| `soundboard_sounds` | Soundboard: name, emoji, volume, duration and audio file of each sound |
| `podcaster_recordings`, `podcaster_tracks` | Podcaster: recordings with channel, title, status, stop reason, ZIP and MP3 file; one track per speaker |
| `audit_log` | Append-only, hash-chained security log |

Database roles: `POSTGRES_USER` (default `helium`) owns the schema and runs
migrations and backups; `helium_app` is the runtime login role with DML-only
rights.

## 10. Scalability and capacity planning

**Voice bandwidth (one channel, 50 participants, 3 forwarded speakers,
Opus 64 kbit/s + ~16 kbit/s RTP/UDP/IP overhead):**

- Ingress: only speaking participants send full-rate audio (DTX reduces
  silence to ~1 kbit/s): ~3 × 80 + 47 × 1 ≈ 0.3 Mbit/s.
- Egress: 50 subscribers × 3 slots × 80 kbit/s = 12 Mbit/s.
- At 128 kbit/s stereo: ~22 Mbit/s egress. At 320 kbit/s music mode:
  ~50 Mbit/s.

**Server sizing (500 connected users, several busy channels, little video):**
2 vCPU, 2-4 GB RAM, 100 Mbit/s uplink. Video and screen sharing dominate
bandwidth: budget 1-2.5 Mbit/s per forwarded video layer and viewer.

**Process model:** one reader, one writer and one heartbeat goroutine per
WebSocket, one goroutine per RTP track reader, one 50 ms evaluation loop per
room, lock-free route lookup (atomic pointers). Helium is a single-node
design: presence, voice state and event fan-out live in the server process.
Scaling beyond one host would add a pub/sub bridge between hubs and sticky
voice rooms per instance; the WebSocket protocol does not need to change for
that.

## 11. Versioning, update checker and updates

- The version lives in [`VERSION`](../VERSION) (Semantic Versioning, without
  the `v`). Release tags are `vX.Y.Z`. Dockerfiles read `VERSION` and embed it
  into the Go binary (`-ldflags -X`) and the web build (`HELIUM_VERSION`
  environment variable for Vite; also written to `/version.json`).
- `GET /api/admin/system` returns the running server version (authenticated;
  `/api/health` deliberately omits it). The web app polls `/version.json`
  and asks to reload when a newer bundle was deployed.
- The update worker checks
  `https://api.github.com/repos/ArgonHC/Helium/releases/latest` every
  `HELIUM_UPDATE_CHECK_INTERVAL` (6 h, ±10 % jitter) with `If-None-Match`, and
  on demand via the "Check now" button. Draft and pre-releases are ignored.
- When a newer version exists, admins (`MANAGE_UPDATES`) see a banner with
  installed vs. latest version, release date, release notes (Markdown rendered
  with the same safe renderer as chat) and a copyable
  `sudo ./scripts/update.sh` command.
- [`scripts/update.sh`](../scripts/update.sh): backup → checkout release →
  pull base images → rebuild → start (migrations run in the `migrate` job) →
  health checks (container health and `https://<domain>/api/health` through
  Caddy) → automatic rollback (previous commit, snapshot images, database
  restore) on failure → `docker image prune -f`. `--rollback` undoes the last
  successful update manually.

## 12. Backup and restore

- [`scripts/backup.sh`](../scripts/backup.sh) creates
  `backups/<kind>-<timestamp>/` with `database.dump` (`pg_dump -Fc`, verified
  with `pg_restore --list`), `env`, `config/`, optional `uploads.tar.gz`,
  `manifest.json` and `SHA256SUMS`. Kinds: `manual`, `scheduled` (cron),
  `pre-update` (update.sh). Old backups are pruned per kind
  (`HELIUM_BACKUP_KEEP`).
- The admin panel (`MANAGE_BACKUPS`) lists backups from the shared
  `./backups` directory, creates database backups (the server image contains
  `pg_dump` 18), downloads database dumps and deletes backups. The `env`
  file of a backup is root-only and never readable by the server.
- Restoring is deliberately CLI-only
  ([`scripts/restore.sh`](../scripts/restore.sh)), because it stops the
  server and replaces the database. It creates a safety backup first.

## 13. Repository structure

Legend: ✅ delivered (stages 1-5), 🔜 later stage (number).

```
Helium/
├── .github/
│   ├── workflows/
│   │   ├── ci.yml                       ✅ shellcheck, compose/Caddyfile validation, migrations, Go server, web app, end-to-end tests
│   │   ├── apps.yml                     ✅ Android, iOS (simulator), desktop and Linux builds; release assets
│   │   └── release.yml                  🔜 2  build check + GitHub release from tag
│   ├── ISSUE_TEMPLATE/                  ✅ bug report and feature request forms
│   ├── pull_request_template.md         ✅
│   ├── release.yml                      ✅ categories for generated release notes
│   └── dependabot.yml                   ✅
├── clients/                             ✅ app shells around the web app (clients/README.md)
│   ├── connect/                         ✅ server picker bundled into every app
│   ├── mobile/                          ✅ Android and iOS (Capacitor)
│   ├── desktop/                         ✅ Windows and macOS (Tauri)
│   └── linux/                           ✅ Linux (Electron), packaged as a Flatpak
├── deploy/
│   ├── caddy/
│   │   ├── Dockerfile                   ✅ web build + Caddy runtime image
│   │   └── entrypoint.sh                ✅ HTTPS port suffix for redirects (certificates come from the server)
│   ├── coturn/
│   │   └── turnserver.conf              ✅
│   └── postgres/
│       └── initdb/
│           └── 10-helium-app-role.sh    ✅ least-privileged runtime role
├── docs/
│   ├── architecture.md                  ✅ this document
│   ├── development.md                   ✅ local setup, checks, end-to-end tests
│   ├── operations.md                    ✅ configuration, firewall, updates, backups, admin CLI, troubleshooting
│   ├── api.md                           ✅ REST and WebSocket reference
│   ├── brand/                           ✅ logo, app icon sources, social preview, usage guide
│   └── screenshots/                     ✅ README screenshots
├── scripts/
│   ├── install.sh                       ✅ cross-distro installer
│   ├── update.sh                        ✅ updater with backup and rollback
│   ├── backup.sh                        ✅
│   ├── restore.sh                       ✅
│   └── lib/common.sh                    ✅ shared helpers
├── server/                              Go module github.com/ArgonHC/Helium/server
│   ├── Dockerfile                       ✅
│   ├── go.mod / go.sum                  ✅
│   ├── cmd/helium/main.go               ✅ CLI: serve, migrate, healthcheck, admin, audit
│   ├── migrations/
│   │   ├── 000001_init.{up,down}.sql            ✅
│   │   ├── 000002_seed_defaults.{up,down}.sql   ✅
│   │   ├── 000003_auth_refinements.{up,down}.sql ✅ passkey records, revocation reasons
│   │   ├── 000004_default_channels.{up,down}.sql ✅ "general" and "Lounge" on fresh installs
│   │   └── embed.go                     ✅
│   └── internal/
│       ├── app/ config/ version/ db/ store/ httpapi/        ✅
│       ├── auth/ keys/ mfa/ passkeys/ oidc/ rbac/ audit/    ✅
│       ├── ratelimit/ settings/ updates/ workers/ apperr/   ✅
│       ├── realtime/ sfu/ turn/ chat/ files/                ✅
│       ├── channels/ linkpreview/ push/ netguard/ rdb/      ✅
│       ├── backups/                                         ✅ on-demand database backups for the dashboard
├── web/                                 React + TypeScript + Vite + Tailwind
│   ├── package.json / package-lock.json ✅
│   ├── vite.config.ts, tsconfig*.json, eslint.config.js ✅ (Tailwind 4 is configured in src/index.css)
│   ├── index.html                       ✅
│   ├── playwright.config.ts, e2e/      ✅ end-to-end tests
│   ├── public/                          ✅ favicon, PWA icons (sounds are synthesised; RNNoise WASM is bundled from npm)
│   ├── scripts/export-brand.mjs         ✅ exports raster icons and the social preview from docs/brand
│   └── src/
│       ├── app/ (router, providers)     ✅
│       ├── api/ (REST client, WS client)✅
│       ├── stores/                      ✅
│       ├── audio/ (engine, VAD, PTT, RNNoise worklet, ducking) ✅
│       ├── rtc/ (SFU + P2P sessions, E2EE worker, stats)       ✅
│       ├── i18n/ (en, de)               ✅
│       ├── pwa/ (service worker, push)  ✅
│       ├── pages/ (auth flows, app shell, admin dashboard) ✅
│       └── components/ features/        ✅ sidebar, voice stage, video grid, chat, settings, admin
├── .dockerignore                        ✅
├── .env.example                         ✅
├── .gitignore                           ✅
├── Caddyfile                            ✅
├── CODE_OF_CONDUCT.md                   ✅
├── CONTRIBUTING.md                      ✅
├── docker-compose.yml                   ✅
├── LICENSE                              ✅ Apache-2.0
├── README.md                            ✅
├── SECURITY.md                          ✅
└── VERSION                              ✅
```

## 14. Implementation stages

| Stage | Content |
|---|---|
| 1 | Architecture, database schema, repository layout, Docker Compose, Caddy, installer, updater, backups, README |
| 2 | Go backend core: config, DB layer, auth (Argon2id, sessions), TOTP, WebAuthn, OIDC, RBAC, audit log, update checker API, admin CLI |
| 3 | Real-time engine: WebSocket signaling, Pion SFU with active-speaker routing, TURN credentials, chat, uploads with EXIF stripping, moderation, workers |
| 4 | Frontend core: routing, auth/MFA flows, state, WebRTC/audio engine (VAD, PTT, per-user volume, RNNoise), i18n, PWA |
| 5 | UI: channel sidebar, voice stage with speaking indicators, video/screen grid, chat and uploader, user settings, admin dashboard (metrics, updates, audit log, backups) |

Since stage 4 the stack runs end to end (`server/go.mod` and
`web/package.json` exist); the deployment files of stage 1 did not change
shape.

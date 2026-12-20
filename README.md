<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/brand/helium-logo-on-dark.svg">
  <img src="docs/brand/helium-logo-on-light.svg" alt="Helium" width="320">
</picture>

### Self-hosted voice, video and chat in the browser

Helium combines the lightweight feel and audio quality of classic voice servers<br>
with the comfort of modern chat apps: no client to install, one command to deploy, security first.

[![CI](https://github.com/ArgonHC/Helium/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/ArgonHC/Helium/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/ArgonHC/Helium?include_prereleases&sort=semver&label=release&color=5b8cff)](https://github.com/ArgonHC/Helium/releases)
[![License](https://img.shields.io/github/license/ArgonHC/Helium?color=5b8cff)](LICENSE)
[![Go](https://img.shields.io/github/go-mod/go-version/ArgonHC/Helium?filename=server%2Fgo.mod&logo=go&logoColor=white&label=Go)](server/go.mod)
[![React](https://img.shields.io/badge/React-19-58c4dc?logo=react&logoColor=white)](web/package.json)
[![Docker Compose](https://img.shields.io/badge/deploy-Docker%20Compose-2496ed?logo=docker&logoColor=white)](#installation)

[Features](#features) · [Screenshots](#screenshots) · [Installation](#installation) · [Updates](#updates) · [Documentation](#documentation) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)

</div>

> [!NOTE]
> Helium is in early development and has no stable release yet. All features
> below are implemented; expect breaking changes until version 1.0. See the
> [implementation stages](docs/architecture.md#14-implementation-stages).

## Features

<table>
<tr>
<td width="50%" valign="top">

**🎙️ Voice for 50+ people per channel**<br>
Integrated WebRTC SFU (Pion) with active-speaker routing, Opus at
16-320 kbit/s, stereo and music mode, priority speaker with ducking.

</td>
<td width="50%" valign="top">

**🖥️ Video, screen sharing and calls**<br>
Camera and screen sharing with tab or system audio in channels, plus 1:1
calls peer-to-peer with automatic TURN fallback.

</td>
</tr>
<tr>
<td valign="top">

**🎚️ Audio comfort**<br>
Device selection, mic gain and level meter, loopback test, RNNoise noise
suppression, echo cancellation, voice activity detection, push-to-talk,
per-user volume (0-200 %), speaking indicators, AFK channel, connection HUD,
sound packs.

</td>
<td valign="top">

**💬 Chat and files**<br>
Channel chat and direct messages with Markdown, mentions, threads, pinned
messages, read receipts, emoji picker, custom server emojis and reactions,
an event calendar with reminders, typing indicators, unread counters,
drag-and-drop uploads with EXIF stripping, media gallery and lightbox,
privacy-preserving link previews and retention policies.

</td>
</tr>
<tr>
<td valign="top">

**🔒 Security first**<br>
TLS 1.3, DTLS-SRTP, optional end-to-end encryption per channel, Argon2id,
TOTP with recovery codes, passkeys, OIDC single sign-on, session management,
RBAC, rate limiting, strict security headers and a tamper-evident audit log.
Connect several Helium servers with one-way or two-way trusts, so members
sign in on a trusted server with their existing account.

</td>
<td valign="top">

**🛠️ Easy to run**<br>
One-command installer for all major Linux distributions with prebuilt
multi-arch images, automatic Let's Encrypt certificates, admin dashboard with
live metrics and status checks, Prometheus metrics, update notifications,
scheduled backups with off-site copies (S3, WebDAV), invite links, webhooks
and bot accounts, moderation tools (timeouts, word filter, bans), and your own
server icon and dashboard banners.

</td>
</tr>
<tr>
<td valign="top">

**🧩 Apps**<br>
Optional features that ship with Helium and are installed, switched on or
off and configured in the admin panel, with their own permissions per role.
Raid Voices gives members in a voice channel raid roles such as raid leader,
tank or healer; priority roles talk over everyone else. WoW Forever links
members' World of Warcraft characters and shows the main next to their name.
The Soundboard plays short server-stored sounds to everyone in a voice channel.
Podcaster records voice channels on the server (one track per speaker plus
a mixed MP3), marks them with a red REC sign and a start tone, and offers the
recordings for download in the admin panel.

</td>
<td valign="top">

**📱 Web app and native apps**<br>
Works in any modern browser and installs as a PWA on desktop and mobile, with
Web Push notifications (per-channel levels, muting and quiet hours) and an
English and German interface. Android and iOS apps keep voice running with
the screen off and get native push; the Windows and macOS app adds global
push-to-talk, mute and deafen keys and a tray icon ([clients](clients/README.md)).

</td>
</tr>
</table>

## Screenshots

<p align="center">
  <img src="docs/screenshots/chat.png" alt="Channel chat with the member list" width="100%">
</p>

<table>
<tr>
<td width="50%"><img src="docs/screenshots/voice.png" alt="Voice channel with four participants, one of them speaking"></td>
<td width="50%"><img src="docs/screenshots/admin.png" alt="Admin dashboard overview with live metrics"></td>
</tr>
<tr>
<td align="center">Voice channel with speaking indicators and the connection HUD</td>
<td align="center">Admin dashboard with live metrics</td>
</tr>
</table>

## How it works

```mermaid
flowchart LR
  B["Browser / PWA"] -- "HTTPS + WSS :443" --> C["Caddy<br>TLS, Let's Encrypt"]
  C --> S["Helium server (Go)<br>API, signaling, SFU"]
  B -- "WebRTC media UDP :50000" --> S
  B -. "TURN :3478 (fallback)" .-> T["coturn"]
  S --> P[("PostgreSQL")]
  S --> R[("Redis")]
```

A single Go binary serves the REST API and WebSocket signaling and forwards
media through its built-in SFU. Caddy terminates TLS and serves the React web
app, coturn relays media for clients behind strict NATs. Everything runs with
Docker Compose on one server. Details: [architecture and security design](docs/architecture.md).

## Requirements

| | Minimum | Recommended (500 users) |
|---|---|---|
| CPU | 1 vCPU | 2-4 vCPU |
| RAM | 1 GB | 4 GB |
| Disk | 10 GB | 20 GB + uploads |
| Network | public IPv4, 20 Mbit/s | 100 Mbit/s+ |
| OS | Debian 12+, Ubuntu 22.04+, Fedora 41+, RHEL/Rocky/AlmaLinux 9+, Arch Linux, openSUSE Leap 15.6+/Tumbleweed | |
| Software | installed automatically: Docker Engine 24+ with Compose plugin, git, curl | |

A domain name with an `A` record pointing to the server is needed for
Let's Encrypt certificates. For local tests, `localhost` or a LAN IP works with
a self-signed certificate.

## Installation

```bash
curl -fsSL https://raw.githubusercontent.com/ArgonHC/Helium/main/scripts/install.sh -o install.sh
less install.sh          # review before running as root
sudo bash install.sh
```

The installer

1. detects the distribution and package manager (`apt`, `dnf`, `yum`,
   `pacman`, `zypper`) and installs Docker and the Compose plugin from the
   official repositories if needed,
2. clones the latest release to `/opt/helium` (or uses the checkout it is run
   from),
3. asks for domain, Let's Encrypt e-mail, public IP, registration mode and the
   first administrator,
4. writes `.env` (mode 0600) with freshly generated secrets (`JWT_SECRET`,
   `TURN_SECRET`, `ENCRYPTION_KEY`, `POSTGRES_PASSWORD`,
   `POSTGRES_APP_PASSWORD`, `REDIS_PASSWORD`),
5. checks DNS and port availability, offers to open the firewall ports in
   `ufw` or `firewalld`,
6. pulls the published release images (amd64 or arm64, or builds them from
   source when they are not available), starts the stack, waits for the
   health checks and creates the administrator account.

<details>
<summary><b>Unattended installation</b></summary>

```bash
printf '%s' 'a-long-admin-password' > /root/helium-admin.pw
sudo bash install.sh --unattended \
  --domain chat.example.com --email admin@example.com \
  --admin-user admin --admin-email admin@example.com \
  --admin-password-file /root/helium-admin.pw \
  --registration invite --configure-firewall
```

Without a password file (or `HELIUM_ADMIN_PASSWORD`), a random password is
generated and printed once. Run `install.sh --help` for all options
(`--public-ip`, `--dir`, `--version`, `--channel`, `--tls-mode`, `--no-firewall`,
`--skip-docker-install`).

</details>

<details>
<summary><b>Local test installation</b></summary>

```bash
sudo ./scripts/install.sh --domain localhost
```

Caddy then issues a certificate from its internal CA; accept the browser
warning or import the root certificate from the `caddy-data` volume
(`/data/caddy/pki/authorities/local/root.crt`).

</details>

### Ports

Open these ports in the host firewall **and** in your cloud provider's
security group or router (port forwarding). Firewall commands for `ufw` and
`firewalld` are in the [operations guide](docs/operations.md#firewall).

| Port | Protocol | Purpose |
|---|---|---|
| 80 | TCP | Let's Encrypt HTTP-01 challenge, redirect to HTTPS |
| 443 | TCP | HTTPS, WebSocket |
| 443 | UDP | HTTP/3 (optional, recommended) |
| 3478 | TCP + UDP | STUN/TURN |
| 50000 | UDP | WebRTC media (SFU) |
| 50001-50200 | UDP | TURN relay |

## Updates

Administrators see a banner in the web interface as soon as a new release is
published on GitHub. Updating is one command:

```bash
cd /opt/helium && sudo ./scripts/update.sh
```

It backs up the database, `.env` and configuration first, pulls the new
images, restarts the containers, runs migrations, checks `/api/health` and **rolls back
automatically** if the new version does not come up healthy. Options, backups
and restore are described in the [operations guide](docs/operations.md#updates).

## Documentation

| Guide | Contents |
|---|---|
| [Operations](docs/operations.md) | Configuration, firewall, updates, backups, admin CLI, troubleshooting |
| [Architecture](docs/architecture.md) | System and security design, data flows, SFU, data model |
| [API reference](docs/api.md) | REST endpoints and the WebSocket protocol |
| [Development](docs/development.md) | Running the server and web app locally, tests |
| [Apps](clients/README.md) | Android, iOS and desktop apps: builds, signing, push credentials |
| [Brand assets](docs/brand/README.md) | Logo files, colours and usage |

## Contributing

Bug reports, ideas and pull requests are welcome. Read the
[contributing guide](CONTRIBUTING.md) before opening a pull request, and report
security problems privately as described in the [security policy](SECURITY.md).

## License

Helium is licensed under the [Apache License 2.0](LICENSE).

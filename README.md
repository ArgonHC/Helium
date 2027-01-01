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
[![Wiki](https://img.shields.io/badge/docs-wiki-5b8cff?logo=bookstack&logoColor=white)](https://github.com/ArgonHC/Helium/wiki)
[![Go](https://img.shields.io/github/go-mod/go-version/ArgonHC/Helium?filename=server%2Fgo.mod&logo=go&logoColor=white&label=Go)](server/go.mod)
[![React](https://img.shields.io/badge/React-19-58c4dc?logo=react&logoColor=white)](web/package.json)
[![Docker Compose](https://img.shields.io/badge/deploy-Docker%20Compose-2496ed?logo=docker&logoColor=white)](#quick-start)
[![Platforms](https://img.shields.io/badge/platforms-web%20%C2%B7%20Android%20%C2%B7%20iOS%20%C2%B7%20Windows%20%C2%B7%20macOS-5b8cff)](#apps-for-phones-and-desktops)

[Features](#features) · [Screenshots](#screenshots) · [Quick start](#quick-start) · [Apps](#apps-for-phones-and-desktops) · [Documentation](#documentation) · [Wiki](https://github.com/ArgonHC/Helium/wiki) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)

</div>

> [!NOTE]
> Helium is under active development. Releases are published regularly, but
> until version 1.0 an update may contain breaking changes; the release notes
> always explain them. See the [release history](https://github.com/ArgonHC/Helium/wiki/Release-History).

## Why Helium?

- **Your server, your data.** Everything runs on one Linux server you
  control: no accounts at a third party, no tracking, no ads.
- **Built for voice.** An integrated SFU forwards only the loudest speakers,
  so channels with 50 and more people stay clear and need little bandwidth.
- **Nothing to install.** Members join from any modern browser; native apps
  for phones and desktops are optional.
- **Secure by default.** Two-factor authentication, passkeys, end-to-end
  encrypted voice channels, strict permissions and a tamper-evident audit log.
- **Easy to operate.** One installer, prebuilt images, automatic
  certificates, scheduled off-site backups and updates that roll back on
  failure.

## Features

<table>
<tr>
<td width="50%" valign="top">

**🎙️ Voice for 50+ people per channel**<br>
Integrated WebRTC SFU (Pion) with active-speaker routing, Opus at
16-320 kbit/s, stereo and music mode, priority speakers with ducking,
password-protected and push-to-talk-only channels, AFK channel and temporary
channels.

</td>
<td width="50%" valign="top">

**🖥️ Video, screen sharing and calls**<br>
Cameras with simulcast and screen sharing with tab or system audio in voice
channels, plus 1:1 voice and video calls peer-to-peer with automatic TURN
fallback.

</td>
</tr>
<tr>
<td valign="top">

**🎚️ Audio comfort**<br>
Device selection, mic gain and level meter, loopback test, RNNoise noise
suppression, echo cancellation, voice activation or push-to-talk (keys and
mouse buttons), per-user volume (0-200 %), speaking indicators, connection
stats and sound packs.

</td>
<td valign="top">

**💬 Chat and files**<br>
Channels and direct messages with Markdown, mentions, threads, reactions,
custom server emojis, pinned messages, read receipts, full-text search,
drag-and-drop uploads with EXIF stripping, media gallery, privacy-preserving
link previews and retention policies.

</td>
</tr>
<tr>
<td valign="top">

**👥 Community tools**<br>
Roles with 31 fine-grained permissions, private channels and categories,
per-channel rules for everyone, roles and members, delegated channel
management, invite links, guest accounts, an event calendar with RSVPs and
reminders, timeouts, word filter, kicks and bans.

</td>
<td valign="top">

**🔒 Security first**<br>
TLS with HSTS, DTLS-SRTP, optional end-to-end encryption per voice channel,
Argon2id, TOTP with recovery codes, passkeys, OIDC single sign-on, session
management, rate limiting, a strict Content Security Policy, encryption at
rest and a hash-chained audit log.

</td>
</tr>
<tr>
<td valign="top">

**🌐 Connected servers**<br>
Connect Helium servers with one-way or two-way trusts, so members sign in on
a trusted server with their existing account, and share text channels
between servers so communities talk in one channel.

</td>
<td valign="top">

**🧩 Apps**<br>
Optional features that ship with Helium, with their own permissions per role:
**Raid Voices** (raid roles with priority speech), **WoW Forever** (World of
Warcraft characters next to names), **Soundboard**, **Podcaster**
(server-side recordings with one track per speaker and an MP3 mix) and
**Pen & Paper** (D&D dice rolls with `/roll`, character sheets, initiative
tracker and battle map in text channels).

</td>
</tr>
<tr>
<td valign="top">

**🛠️ Easy to run**<br>
One-command installer for all major Linux distributions, multi-arch images,
automatic Let's Encrypt certificates, admin dashboard with live status,
Prometheus metrics, update notifications, scheduled backups to S3 or WebDAV,
webhooks and bot accounts, your own server icon and dashboard banners.

</td>
<td valign="top">

**📱 Everywhere**<br>
Works in any modern browser and installs as a PWA, with Web Push,
per-channel notification levels and quiet hours. Native apps for Android and
iOS keep voice running in the background; the Windows, macOS and Linux apps
add global hotkeys. English and German interface.

</td>
</tr>
</table>

## Screenshots

<p align="center">
  <img src="docs/screenshots/chat.png" alt="Channel chat with reactions, a reply, a role mention and the member list" width="100%">
</p>

<table>
<tr>
<td width="50%"><img src="docs/screenshots/voice.png" alt="Voice channel with four participants, one of them speaking"></td>
<td width="50%"><img src="docs/screenshots/admin.png" alt="Admin overview with service status and live metrics"></td>
</tr>
<tr>
<td align="center">Voice channel with speaking indicators and the connection HUD</td>
<td align="center">Admin overview with service status and live metrics</td>
</tr>
</table>

## Quick start

You need a Linux server with a public IPv4 address, a domain pointing to it
and free ports 80 and 443.

```bash
curl -fsSL https://raw.githubusercontent.com/ArgonHC/Helium/main/scripts/install.sh -o install.sh
less install.sh          # review before running as root
sudo bash install.sh
```

The installer sets up Docker if needed, asks for domain, e-mail, registration
mode and the first administrator, generates all secrets, opens the firewall
on request, pulls the prebuilt images and starts everything. Then open
`https://<your domain>` and follow the [first steps](https://github.com/ArgonHC/Helium/wiki/First-Steps).

| | Minimum | Recommended (500 users) |
|---|---|---|
| CPU | 1 vCPU | 2-4 vCPU |
| RAM | 1 GB | 4 GB |
| Disk | 10 GB | 20 GB + uploads |
| Network | public IPv4, 20 Mbit/s | 100 Mbit/s+ |
| OS | Debian 12+, Ubuntu 22.04+, Fedora 41+, RHEL/Rocky/AlmaLinux 9+, Arch Linux, openSUSE Leap 15.6+/Tumbleweed | |

### Ports

Open these ports in the host firewall **and** in your cloud provider's
security group or router:

| Port | Protocol | Purpose |
|---|---|---|
| 80 | TCP | Let's Encrypt HTTP-01 challenge, redirect to HTTPS |
| 443 | TCP + UDP | HTTPS, WebSocket, HTTP/3 |
| 3478 | TCP + UDP | STUN/TURN |
| 50000 | UDP | WebRTC media (SFU) |
| 50001-50200 | UDP | TURN relay |

<details>
<summary><b>Unattended and local test installations</b></summary>

```bash
# Unattended
printf '%s' 'a-long-admin-password' > /root/helium-admin.pw
sudo bash install.sh --unattended \
  --domain chat.example.com --email admin@example.com \
  --admin-user admin --admin-password-file /root/helium-admin.pw \
  --registration invite --configure-firewall

# Local test with a self-signed certificate
sudo ./scripts/install.sh --domain localhost
```

All options: `install.sh --help` and the
[installation guide](https://github.com/ArgonHC/Helium/wiki/Installation).

</details>

### Updates

Administrators see a banner in the web interface when a new release is out.
Updating is one command; it backs up first and **rolls back automatically**
if the new version does not come up healthy:

```bash
cd /opt/helium && sudo ./scripts/update.sh
```

## Apps for phones and desktops

The apps load the web app of your own server, so one app works with every
Helium server. Members download them from your server: the dashboard offers
the installer for their system, the sign-in page links to `/download`, and
all of them are under *Settings › App downloads*. The files are
also attached to the [releases](https://github.com/ArgonHC/Helium/releases):

| System | File | Adds |
|---|---|---|
| Windows (64-bit) | `Helium_<version>_x64-setup.exe` | Global push-to-talk, mute and deafen keys, tray |
| macOS (Apple Silicon and Intel) | `Helium_<version>_universal.dmg` | Global push-to-talk, mute and deafen keys, tray |
| Android | `Helium-<version>-android-*.apk` | Voice with the screen off, native push |
| iOS | build with Xcode ([guide](clients/README.md)) | Voice in the background, native push |

The apps are a preview and not code-signed yet; see the
[apps guide](https://github.com/ArgonHC/Helium/wiki/Mobile-and-Desktop-Apps)
for installation notes.

## How it works

```mermaid
flowchart LR
  B["Browser, PWA or app"] -- "HTTPS + WSS :443" --> C["Caddy<br>TLS, Let's Encrypt"]
  C --> S["Helium server (Go)<br>API, signaling, SFU"]
  B -- "WebRTC media UDP :50000" --> S
  B -. "TURN :3478 (fallback)" .-> T["coturn"]
  S --> P[("PostgreSQL")]
  S --> R[("Redis")]
```

A single Go binary serves the REST API and WebSocket signaling and forwards
media through its built-in SFU. Caddy terminates TLS and serves the React web
app, coturn relays media for clients behind strict NATs. Everything runs with
Docker Compose on one server.

## Documentation

The **[Helium wiki](https://github.com/ArgonHC/Helium/wiki)** is the handbook
for administrators and members:

| Getting started | Using Helium | Administration | Operations |
|---|---|---|---|
| [Installation](https://github.com/ArgonHC/Helium/wiki/Installation) | [Chat and messages](https://github.com/ArgonHC/Helium/wiki/Chat-and-Messages) | [Roles and permissions](https://github.com/ArgonHC/Helium/wiki/Roles-and-Permissions) | [Updates](https://github.com/ArgonHC/Helium/wiki/Updates) |
| [First steps](https://github.com/ArgonHC/Helium/wiki/First-Steps) | [Voice and video](https://github.com/ArgonHC/Helium/wiki/Voice-and-Video) | [Channels and categories](https://github.com/ArgonHC/Helium/wiki/Channels-and-Categories) | [Backups and restore](https://github.com/ArgonHC/Helium/wiki/Backups-and-Restore) |
| [Configuration](https://github.com/ArgonHC/Helium/wiki/Configuration) | [Notifications](https://github.com/ArgonHC/Helium/wiki/Notifications) | [Apps](https://github.com/ArgonHC/Helium/wiki/Apps) | [Monitoring](https://github.com/ArgonHC/Helium/wiki/Monitoring) |
| [FAQ](https://github.com/ArgonHC/Helium/wiki/FAQ) | [Mobile and desktop apps](https://github.com/ArgonHC/Helium/wiki/Mobile-and-Desktop-Apps) | [Federation](https://github.com/ArgonHC/Helium/wiki/Federation) | [Troubleshooting](https://github.com/ArgonHC/Helium/wiki/Troubleshooting) |

Technical reference in this repository:

| Document | Contents |
|---|---|
| [Operations](docs/operations.md) | Configuration, firewall, updates, backups, admin CLI, troubleshooting |
| [Architecture](docs/architecture.md) | System and security design, data flows, SFU, data model |
| [API reference](docs/api.md) | REST endpoints, WebSocket protocol, federation protocol |
| [Development](docs/development.md) | Running the server and web app locally, tests |
| [Native apps](clients/README.md) | Android, iOS and desktop builds, signing, push credentials |
| [Brand assets](docs/brand/README.md) | Logo files, colours and usage |

## Contributing

Bug reports, ideas, translations and pull requests are welcome. Read the
[contributing guide](CONTRIBUTING.md) before opening a pull request, and use
the [issue forms](https://github.com/ArgonHC/Helium/issues/new/choose) for
bugs and feature requests. The wiki is generated from [`docs/wiki`](docs/wiki),
so documentation fixes are pull requests too.

Report security problems privately, as described in the
[security policy](SECURITY.md).

## License

Helium is licensed under the [Apache License 2.0](LICENSE).

# Release history

The full notes, with upgrade instructions and downloads, are on the
[releases page](https://github.com/ArgonHC/Helium/releases). Read the
**Upgrade notes** of every version you skip.

| Version | Date | Highlights |
|---|---|---|
| [0.6.0](https://github.com/ArgonHC/Helium/releases/tag/v0.6.0) | 2027-01-01 | Linux app for Bazzite, Fedora and other distributions as a Flatpak, with global keys and screen sharing |
| [0.5.1](https://github.com/ArgonHC/Helium/releases/tag/v0.5.1) | 2026-12-31 | Download the desktop and mobile apps from the web app; macOS app starts on Apple Silicon |
| [0.5.0](https://github.com/ArgonHC/Helium/releases/tag/v0.5.0) | 2026-12-21 | Domain and HTTPS certificates in the admin panel (Let's Encrypt, self-signed, own certificate, domain change); own server icon and dashboard banners; Pen & Paper app; role mentions; this wiki |
| [0.4.0](https://github.com/ArgonHC/Helium/releases/tag/v0.4.0) | 2026-12-20 | Apps for Android, iOS, Windows and macOS; shared channels between servers; private channels and clearer channel permissions; security fix for channel reordering |
| [0.3.0](https://github.com/ArgonHC/Helium/releases/tag/v0.3.0) | 2026-12-20 | Apps: Raid Voices, WoW Forever, Soundboard, Podcaster; federation between Helium servers |
| [0.2.0](https://github.com/ArgonHC/Helium/releases/tag/v0.2.0) | 2026-12-18 | Threads, pins, media gallery, read receipts; custom emojis, timeouts, word filter, events; muting, notification levels, quiet hours; prebuilt images, automatic backups with off-site copies, status overview, Prometheus metrics, webhooks and bots |
| [0.1.3](https://github.com/ArgonHC/Helium/releases/tag/v0.1.3) | 2026-12-17 | Dashboard button, emoji picker, message reactions, social links on profiles |
| [0.1.1](https://github.com/ArgonHC/Helium/releases/tag/v0.1.1) | 2026-12-17 | Quick switcher, home dashboard, keyboard shortcuts, member list search |
| [0.1.0](https://github.com/ArgonHC/Helium/releases/tag/v0.1.0) | 2026-12-17 | First public release |

## 0.6.0

- **Linux app** for Bazzite, Fedora and other distributions, as a Flatpak:
  push to talk, mute and deafen while another program is in front, screen
  sharing (without sound), notifications and a tray icon. See
  [Mobile and desktop apps](Mobile-and-Desktop-Apps).
- **App downloads** in the web app list the Linux app.
- Closing the screen sharing dialog without a choice no longer shows an error
  in browsers that report it as aborted.
- No database migrations.

## 0.5.1

- **App downloads** in the web app: the dashboard offers the installer for
  your system, **Settings › App downloads** and the public page `/download`
  list all of them. See [Mobile and desktop apps](Mobile-and-Desktop-Apps).
- **macOS**: the app now carries a basic (ad-hoc) signature. Macs with Apple
  Silicon could report the earlier builds as damaged.
- A failed build of one platform no longer keeps the other installers off a
  release.
- No database migrations.

## 0.5.0

- **Domain and HTTPS certificates** in the admin panel: get a Let's Encrypt
  certificate with live progress, create a self-signed one or import your
  own, and move the server to a new domain in one step. Helium now obtains
  and renews certificates itself; Caddy fetches them from the server. See
  [Domain and HTTPS](Domain-and-HTTPS).
- **Branding**: own server icon (sidebar, sign-in page, favicon) and a banner
  slider on the dashboard.
- **Pen & Paper** app: server-side dice rolls with `/roll`, D&D 5e character
  sheets, game table with initiative and a battle map, secret rolls.
- **Role mentions** (`@Raid Leads`) notify the members of the role;
  *Bypass channel limits* now also skips slow mode.
- The new [wiki](Home) and aligned divider lines in the sidebar.
- Upgrade: port 80 must stay reachable for Let's Encrypt (TLS-ALPN on
  port 443 is no longer used); update with `scripts/update.sh` so the new
  `Caddyfile` is used.
- Database migrations 000018-000021.

## 0.4.0

- **Native apps** (preview): Android and iOS keep voice running in the
  background and get native push; Windows and macOS add global push-to-talk,
  mute and deafen keys and a tray icon.
- **Shared channels**: connected servers share text channels; messages,
  replies, edits, reactions and attachments are exchanged both ways.
- **Private channels and categories**, an *Everyone* rule in the permissions
  tab, *Check a member's access*, delegated *Manage channels* per category
  and the new **Administration › Channels** overview.
- **Security**: reordering channels by drag and drop now checks permissions.
- Database migrations 000015-000017.

## 0.3.0

- **Apps**: install, enable and configure optional features with their own
  permissions. Raid Voices, WoW Forever, Soundboard and Podcaster.
- **Federation**: one-way or two-way trusts between Helium servers; members
  sign in with their home server account.
- The server image contains `opus-tools` and `lame` for Podcaster.
- Database migrations 000010-000014.

## 0.2.0

- **Chat**: threads, pinned messages, media gallery, read receipts in direct
  messages.
- **Community**: custom server emojis, timeouts, word filter, events with
  calendar and reminders.
- **Notifications**: mute channels and direct messages, notification levels,
  quiet hours.
- **Operations**: prebuilt multi-arch images, automatic backups to S3 or
  WebDAV, status overview, Prometheus metrics, webhooks and bot accounts.
- Database migrations 000006-000009.

## 0.1.3

- Dashboard button, emoji picker with `:name` suggestions, message reactions,
  social links on profiles. Database migration 000005.

## 0.1.1

- Quick switcher (<kbd>Ctrl</kbd>+<kbd>K</kbd>), home dashboard, keyboard
  shortcuts, member list search, sign-out confirmation.

## 0.1.0

- First public release: voice with the built-in SFU, video and screen
  sharing, direct calls, text chat and direct messages, uploads, two-factor
  authentication, passkeys, single sign-on, roles, audit log, admin
  dashboard, installer and update checker.

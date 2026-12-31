# Admin panel

The admin panel opens from the server menu at the top of the sidebar
(**Administration**). Every member sees only the sections their roles allow;
the server checks each action again.

## Sections

| Section | Needs | What it does |
|---|---|---|
| Overview | *Manage server* or *Manage updates* | Live load, status checks, system information |
| Updates | *Manage updates* | Installed and latest version, release notes, update command |
| Users | *Manage users* | Create, approve, edit, disable and delete accounts, roles, sessions |
| Roles | *Manage roles* | Create and edit roles and their permissions |
| Channels | *Manage roles* | All channels with their own rules; what a member can see and do |
| Invites | *Manage invites* | Create and revoke invite links |
| Emojis | *Manage server* | Custom server emojis |
| Branding | *Manage server* | [Own server icon and dashboard banners](#branding) |
| Apps | *Manage server* | Install, enable, configure and uninstall [apps](Apps) |
| Recordings | Podcaster permission *Manage recordings* | Recordings of the [Podcaster](App-Podcaster) app |
| Integrations | *Manage server* | [Webhooks, bot accounts](Webhooks-and-Bots) and [push credentials for the apps](Push-Notifications-for-Apps) |
| Federation | *Manage server* | [Connected servers](Federation) and [shared channels](Shared-Channels) |
| Domain & certificate | *Administrator* | [Address of the server, HTTPS certificate, domain change](Domain-and-HTTPS) |
| Server settings | *Manage server* | All runtime settings, see [Configuration](Configuration#server-settings-in-the-admin-panel) |
| Audit log | *View audit log* | Security-relevant events, integrity check |
| Backups | *Manage backups* | Backups, downloads and the automatic schedule |
| Bans | *Ban members* | Active bans of accounts and IP ranges |

Channels themselves are created and edited in the sidebar, not in the admin
panel (see [Channels and categories](Channels-and-Categories)).

## Overview

The overview shows, updated every few seconds:

- **Online users** and connections, **people in voice** and in how many
  channels, **video streams**, **stored files**, media traffic in and out,
  uptime and whether virus scanning is on.
- **Resources**: disk, database connections, memory, goroutines, CPU cores,
  garbage collection.
- **System**: version, commit, build date, domain, start time, registered
  users, Go and PostgreSQL versions.
- **Status**: one line each for the database, Redis, disk space, backups,
  updates and metrics, with *OK*, *Warning* or *Error* and a link to fix
  warnings. For example, *Backups* warns when no backup exists or the last
  automatic backup failed.

See [Monitoring](Monitoring) for external monitoring with health checks and
Prometheus.

## Updates

Helium asks GitHub every 6 hours for new releases. When one is available,
administrators see a banner in the web interface, and this page shows the
release notes and the command to install it on the server. **Check now**
checks right away. Installing an update always happens on the server; see
[Updates](Updates). The same check refreshes the installers that members can
download for the [desktop and mobile apps](Mobile-and-Desktop-Apps).

## Branding

**Server icon**: upload your own icon to replace the Helium logo in the
sidebar, on the dashboard, on the sign-in page, in the browser tab and in
desktop notifications. PNG, JPEG, GIF or WebP up to 5 MiB; square images with
a transparent background look best. The server scales the icon to fit
512 × 512 pixels. **Use the Helium logo** removes it again. The sign-in page
shows the icon before anyone signs in, so it is publicly reachable.

**Dashboard banners**: up to 10 images shown to every member at the top of the
dashboard, each with an optional title, text and link. A link is a web
address (opens in a new tab) or a path inside Helium such as `/events`.
Several banners form a slider:

- **Change slides** sets the interval (4 to 60 seconds, default 6) or *Only
  by hand*. The slider pauses while the pointer or the keyboard focus is on
  it, and for members who prefer reduced motion.
- Members switch slides with the arrows, the dots, the arrow keys or by
  swiping on touch screens.
- Images up to 15 MiB; 3:1 works best (for example 1800 × 600 pixels). Phones
  show banners in 2:1 and crop the sides. Images larger than 2400 × 1200
  pixels are scaled down; smaller ones keep their format, so animated GIFs
  stay animated.
- Use the arrows in the list to reorder banners; the pencil edits the text
  and replaces the image.

Changes reach everyone right away, without reloading.

## Domain and certificate

Shows the address of the server and its HTTPS certificate (source, issuer,
validity, fingerprint). **Get a certificate** requests one from Let's
Encrypt with live progress, creates a self-signed one or imports your own
certificate, for the current domain or for a new one. A new domain is then
one click away: **Switch to <domain>** lists what changes and restarts
Helium under the new address; the old one forwards there. See
[Domain and HTTPS certificates](Domain-and-HTTPS).

## Audit log

The audit log records security-relevant events: sign-ins and failures, role
and permission changes, setting changes, bans, account changes, backups and
more, with actor, target, IP address and outcome. Filter by action, outcome,
actor, IP range and time.

Entries are chained with hashes. **Verify integrity** checks the chain and
names the first entry that was changed, if any. The same check runs on the
command line with `helium audit verify`.

## Delegating administration

You do not need to make people administrators to share the work. Give a
role only the permissions it needs, for example *Manage invites* for
recruiters, *Manage users* for people who approve accounts, or *Manage
channels* on a single category for a raid lead. See
[Roles and permissions](Roles-and-Permissions).

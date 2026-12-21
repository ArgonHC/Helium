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
| Apps | *Manage server* | Install, enable, configure and uninstall [apps](Apps) |
| Recordings | Podcaster permission *Manage recordings* | Recordings of the [Podcaster](App-Podcaster) app |
| Integrations | *Manage server* | [Webhooks, bot accounts](Webhooks-and-Bots) and [push credentials for the apps](Push-Notifications-for-Apps) |
| Federation | *Manage server* | [Connected servers](Federation) and [shared channels](Shared-Channels) |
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
[Updates](Updates).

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

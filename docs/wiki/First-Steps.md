# First steps after the installation

This checklist takes a fresh Helium server from "installed" to "ready for
your community". Everything happens in the web interface; open the
**Administration** area from the server menu at the top of the sidebar.

## 1. Secure the administrator account

1. Sign in with the administrator created by the installer.
2. Set up the second factor that Helium asks for: scan the QR code with an
   authenticator app (Aegis, 2FAS, Google Authenticator, ...) or create a
   passkey.
3. Download or copy the **recovery codes** and store them offline.
4. Optional: add a passkey under **Settings › Security** for passwordless
   sign-in.

Consider creating a second administrator account for emergencies, also with a
second factor. If you lose access anyway, the
[command line](Command-Line-Reference) can reset passwords and second
factors.

## 2. Name the server

**Administration › Server settings › General**:

- **Server name**: shown on the sign-in page and in the browser title.
- **Description**: shown on the sign-in page and the dashboard.
- **Default language**: for visitors whose browser language is neither
  English nor German.

Under **Administration › Branding** you can replace the Helium logo with your
own server icon and add banners to the top of the dashboard (see
[Admin panel](Admin-Panel#branding)).

## 3. Decide who may join

**Administration › Server settings › Registration**:

| Mode | Who can create an account |
|---|---|
| Closed | Only administrators, under **Administration › Users** |
| Invite only (default) | People with an invite link |
| Open to everyone | Anyone who finds the server |

Invite links work in every mode. *Approve new accounts* (on by default) lets
new accounts sign in only after an administrator approved them under
**Administration › Users**. See [Members and invites](Members-and-Invites).

## 4. Set up roles

Helium starts with four built-in roles: **Administrator**, **Moderator**,
**User** and **Guest**. Adjust them or create your own (for example "Guild
lead" or "Raid lead") under **Administration › Roles**. Roles shown
separately in the member list get their own group there. See
[Roles and permissions](Roles-and-Permissions).

## 5. Create channels

A fresh server has a text channel `general` and a voice channel `Lounge`.
Use **Create channel** and **Create category** in the server menu to build
your structure, for example:

```
COMMUNITY        (category)
  # announcements  (text, only moderators may write)
  # general
VOICE            (category)
  🔊 Lounge
  🔊 Gaming
  🔊 AFK          (AFK channel)
STAFF            (private category)
  # moderators
```

Private categories and channels are visible only to the roles and members you
pick. Read-only channels are made by denying *Send messages* to *Everyone* in
the channel's **Permissions** tab. See
[Channels and categories](Channels-and-Categories).

## 6. Review the server settings

Go through **Administration › Server settings** once. Commonly changed:

- **Security**: require two-factor authentication for everyone, minimum
  password length, session lifetime.
- **Uploads**: maximum file size, storage per user, encryption at rest, virus
  scanning.
- **Retention**: delete old messages and files automatically.
- **Voice**: default and maximum bitrate, AFK channel and timeout, temporary
  channels.
- **Moderation**: the word filter.

All settings are explained in [Configuration](Configuration#server-settings-in-the-admin-panel).

## 7. Turn on automatic backups

**Administration › Backups › Automatic backups**: back up the database every
24 hours and copy each backup to S3-compatible storage or WebDAV, so a lost
server does not lose its backups. Also keep a copy of `/opt/helium/.env`
somewhere safe. See [Backups and restore](Backups-and-Restore).

## 8. Invite your members

**Administration › Invites › Create invite** creates a link with an optional
label, role, number of uses and expiry. Copy it right away: it is shown only
once.

## 9. Optional extras

- [Apps](Apps): raid roles, World of Warcraft characters, a soundboard and
  recordings of voice channels.
- [Custom emojis](Chat-and-Messages#emojis) under **Administration › Emojis**.
- [Webhooks and bots](Webhooks-and-Bots) to post messages from GitHub,
  Grafana, Uptime Kuma or your own scripts.
- [Single sign-on](Single-Sign-On) with Authentik, Keycloak or another OpenID
  Connect provider.
- [Federation](Federation) with other Helium servers.
- [Monitoring](Monitoring) with Prometheus.
- [Push notifications for the mobile apps](Push-Notifications-for-Apps).

## 10. Stay up to date

Administrators see a banner when a new release is out. Updating is one
command on the server; see [Updates](Updates).

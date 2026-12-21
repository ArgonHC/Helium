# Roles and permissions

Helium uses roles to decide who may do what. A member can have several
roles; their permissions add up. Channels can then allow or deny single
permissions for roles, single members or everyone (see
[channel permissions](Channels-and-Categories#permissions)).

## Built-in roles

| Role | Position | Meant for |
|---|---|---|
| **Administrator** | 1000 | Full access to everything. Must use two-factor authentication by default |
| **Moderator** | 500 | Kick, ban, time out, mute, move, delete messages, priority speaker |
| **User** | 100 | Regular members: voice, video, screen sharing, chat, uploads, direct messages, calls, temporary channels |
| **Guest** | 10 | Restricted, usually temporary accounts: read, write and talk only |

Built-in roles cannot be deleted, but you can rename them and change their
permissions. New accounts get the *User* role (guests the *Guest* role),
unless an invite or the server settings choose another one.

## Managing roles

**Administration › Roles** (needs *Manage roles*):

| Field | Meaning |
|---|---|
| Name and description | Shown in the admin panel and on profiles |
| Position | 0-10000. Higher numbers rank higher. The highest role of a member is their rank in the member list |
| Color | Colours the role badge |
| Show separately in the member list | Online members with this role get their own group |
| Allow mentioning this role | Everyone who may write in a channel can notify the role's members there with `@Role name`. Without it, only members with *Mention everyone* can mention the role |
| Permissions | Grouped into server management, moderation, voice and video, text and general |

To assign roles to people, open **Administration › Users**, choose the
person and the **Roles** tab. Every account needs at least one role.

### The hierarchy rules

- You can only manage roles **below** your own highest role, and only assign
  those roles to others.
- You can only grant permissions you have yourself.
- Kicking, banning, timing out, muting and moving only work on members whose
  highest role is lower than yours.
- The last administrator cannot be removed or demoted.
- *Administrator* includes every permission and ignores all channel rules.
  Grant it with care.

## Permission reference

✓ = the built-in role has it by default.

### Server management

These are server-wide; channel rules cannot change them (except *Manage
channels*).

| Permission | Allows | Admin | Mod | User | Guest |
|---|---|:-:|:-:|:-:|:-:|
| Administrator | Every permission, bypasses all channel rules | ✓ | | | |
| Manage server | Server settings, emojis, apps, integrations, federation, metrics | ✓ | | | |
| Manage roles | Create, edit and delete roles below their own; channel overview | ✓ | | | |
| Manage channels | Create, edit, sort and delete channels. Allowed for a category, it applies to that category only | ✓ | | | |
| Manage users | Create, approve, disable and delete accounts, assign roles | ✓ | | | |
| View audit log | Read the audit log | ✓ | | | |
| Manage invites | Create and revoke invite links | ✓ | | | |
| Manage updates | See update status and release notes | ✓ | | | |
| Manage backups | Create, download and delete backups, backup schedule | ✓ | | | |

### Moderation

| Permission | Allows | Admin | Mod | User | Guest |
|---|---|:-:|:-:|:-:|:-:|
| Kick members | Sign people out and disconnect them from voice | ✓ | ✓ | | |
| Ban members | Ban accounts and IP ranges and lift bans | ✓ | ✓ | | |
| Mute members | Mute others for everyone in voice; time members out | ✓ | ✓ | | |
| Deafen members | Deafen others in voice | ✓ | ✓ | | |
| Move members | Move people between voice channels | ✓ | ✓ | | |
| Manage messages | Delete messages of others, pin messages; not affected by the word filter | ✓ | ✓ | | |
| Priority speaker | Always heard; others get quieter while they talk | ✓ | ✓ | | |
| Bypass channel limits | Join full or password-protected voice channels, not affected by slow mode | ✓ | ✓ | | |

### Voice and video

| Permission | Allows | Admin | Mod | User | Guest |
|---|---|:-:|:-:|:-:|:-:|
| Connect | Join voice channels | ✓ | ✓ | ✓ | ✓ |
| Speak | Talk in voice channels | ✓ | ✓ | ✓ | ✓ |
| Use voice activation | Transmit without push-to-talk | ✓ | ✓ | ✓ | ✓ |
| Video | Turn on the camera | ✓ | ✓ | ✓ | |
| Share screen | Share the screen | ✓ | ✓ | ✓ | |
| Create temporary channels | Open voice channels that disappear when empty | ✓ | ✓ | ✓ | |

### Text

| Permission | Allows | Admin | Mod | User | Guest |
|---|---|:-:|:-:|:-:|:-:|
| View channels | See channels and read their messages | ✓ | ✓ | ✓ | ✓ |
| Send messages | Write in text channels, react, create events | ✓ | ✓ | ✓ | ✓ |
| Attach files | Upload files and images | ✓ | ✓ | ✓ | |
| Embed links | Show previews for posted links | ✓ | ✓ | ✓ | |
| Mention everyone | Use `@everyone` and mention roles that do not allow mentions | ✓ | ✓ | | |

### General

| Permission | Allows | Admin | Mod | User | Guest |
|---|---|:-:|:-:|:-:|:-:|
| Direct messages | Write private messages | ✓ | ✓ | ✓ | |
| Direct calls | Voice and video calls with one person | ✓ | ✓ | ✓ | |
| Change display name | Change their own display name | ✓ | ✓ | ✓ | |

### Limits that always apply

- **Guests** never get management permissions, *Attach files*, *Create
  temporary channels*, *Direct messages*, *Direct calls* or *Mention
  everyone*, whatever their roles say.
- **Timed-out members** lose writing, reacting, uploads, voice, video,
  screen sharing, priority speaker, temporary channels, direct messages and
  calls until the timeout ends. They can still read.
- **Server-muted members** cannot speak, use the camera or share the screen.

## App permissions

Each [app](Apps) brings its own permissions, for example *Assign raid roles*
or *Play sounds*. You grant them to roles on the app's page under
**Administration › Apps**. Administrators always have them, timed-out
members never.

## Examples

**A recruiter who invites people:** a role with *Manage invites*, positioned
below Moderator.

**A raid lead who organises the raid channels:** a role "Raid lead", plus in
the category *Raid* a rule that allows *Manage channels*, *Move members* and
*Priority speaker* for that role. They can create, edit, sort and delete
channels in that category and move people there, but nothing else. Give the
role the [Raid Voices](App-Raid-Voices) permission *Assign raid roles* too.

**An announcements channel:** in the channel's **Permissions** tab, deny
*Send messages* for *Everyone* and allow it for the Moderator role.

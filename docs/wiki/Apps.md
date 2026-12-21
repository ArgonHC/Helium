# Apps

Apps are optional features that ship with Helium. Administrators install,
enable, disable and configure them under **Administration › Apps** (needs
*Manage server*). No app is installed on a new server.

| App | What it does |
|---|---|
| [Raid Voices](App-Raid-Voices) | Raid roles in voice channels (raid leader, tank, healer, ...). Priority roles talk over everyone else |
| [WoW Forever](App-WoW-Forever) | Members link their World of Warcraft: Forever characters; the main shows next to their name in voice |
| [Soundboard](App-Soundboard) | Short sounds on the server that members play to everyone in their voice channel |
| [Podcaster](App-Podcaster) | Records voice channels on the server: one track per speaker plus a mixed MP3 |
| [Pen & Paper](App-Pen-and-Paper) | Tabletop role-playing (D&D 5e) in text channels: `/roll` dice, character sheets, initiative tracker, battle map, secret rolls |

Apps are part of the Helium code itself; Helium never loads code from
elsewhere. They are updated together with Helium.

## Installing and managing

1. **Administration › Apps** lists every app with its state: *Not
   installed*, *Enabled* or *Disabled*.
2. **Install** installs and enables the app with default settings.
3. **Configure** opens the app's page:
   - **Status**: switch the app on or off. While disabled, members do not
     see the app; its settings and data are kept.
   - **Permissions**: the roles that may use the app's functions.
   - The app's own **settings**.
   - **Uninstall**: removes the app with its settings, permissions and all
     data it stored. This cannot be undone.

## App permissions

Each app defines its own permissions instead of using server permissions:

| App | Permission | Default roles after installing |
|---|---|---|
| Raid Voices | Assign raid roles | Roles with *Move members* (Moderator) |
| WoW Forever | Manage characters | Roles with *Manage users* |
| Soundboard | Play sounds | Roles with *Mute members* (Moderator) |
| Soundboard | Manage sounds | Roles with *Manage server* |
| Podcaster | Record | Roles with *Mute members* (Moderator) |
| Podcaster | Manage recordings | Roles with *Mute members* (Moderator) |
| Pen & Paper | Game master | Roles with *Manage messages* (Moderator) |

On installation each permission is pre-selected for the roles that hold the
matching server permission. Change the selection on the app's page at any
time. **Administrators always have every app permission; timed-out members
never.**

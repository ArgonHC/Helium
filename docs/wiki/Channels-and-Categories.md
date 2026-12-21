# Channels and categories

Helium has three kinds of channels:

- **Text channels** (`#`) for messages, files and threads.
- **Voice channels** (🔊) for voice, video and screen sharing.
- **Categories** that group channels and pass their permissions on to them.

Voice channels can also hold sub-channels, which inherit their rules like
channels in a category.

Channels are managed in the sidebar by members with *Manage channels*,
either server-wide or for a single category.

## Creating, editing and sorting

- **Create channel** and **Create category** are in the server menu at the
  top of the sidebar; the **+** next to a category creates a channel inside
  it.
- **Edit channel** is in the channel's menu (right-click the channel) or
  behind the gear that appears when you point at it. Whoever opened a
  temporary channel may edit it too.
- **Drag and drop** channels and categories to sort them or move them into
  another category. *Move up* and *Move down* in the menu do the same with
  the keyboard.
- **Delete channel** removes the channel and all its messages. Deleting a
  category deletes every channel in it and needs *Manage channels* on all of
  them.

## General settings

| Setting | Meaning |
|---|---|
| Name | Name in the sidebar |
| Topic | Text channels: shown in the header |
| Category | Where the channel appears |
| Slow mode | Text channels: members can send one message per interval (members with *Bypass channel limits* are exempt) |
| Keep messages for (days) | Text channels: older messages are deleted automatically; empty uses the server setting |
| Temporary | Delete the channel when it becomes empty |
| Private | Only the roles and members you pick can see it (see below) |

## Voice settings

The **Voice** tab of a voice channel:

| Setting | Meaning |
|---|---|
| Audio bitrate | 16-320 kbit/s, limited by the server maximum. 64 kbit/s is plenty for speech; music benefits from 128 kbit/s or more |
| Stereo | Send two audio channels, for music or instruments |
| Music mode | Turns off voice processing and voice activation for unaltered sound |
| Video and screen sharing | Allow cameras and screen sharing |
| End-to-end encryption | Media is encrypted in the browsers; the server cannot listen in. Such channels cannot be recorded |
| Push-to-talk only | Voice activation is disabled for everyone |
| AFK channel | Members here cannot speak; inactive users are moved here |
| Participant limit | Empty means no limit |
| Password | Needed to join; leave empty to keep the current one, or remove it |

The server settings define the default and maximum bitrate, the AFK channel
used for inactive members and the AFK timeout (see
[Configuration](Configuration#voice-and-video)).

### Temporary channels

Members with *Create temporary channels* use **Create temporary channel** in
the server menu. The channel disappears when the last person leaves. The
server settings can turn this off or change how many temporary channels one
person may have at once (default 1).

## Private channels and categories

Turn on **Private** when you create or edit a channel or category, then pick
the roles and members who may see it. Everybody else does not see it at all.

- Channels in a private category are private too, for the same people.
- Private channels show a lock in the sidebar.
- Administrators always see every channel.
- Roles created later stay locked out until you add them.

## Permissions

The **Permissions** tab fine-tunes what members may do in a channel or
category. Rules exist for:

1. **Everyone**: applies to every member first.
2. **Roles**: applied after *Everyone*; can allow or deny again.
3. **Single members**: applied last.

Each permission can be **Allow**, **Inherit** (no rule here) or **Deny**. Rules
of a category apply to all channels in it, and a channel's own rules come
after them. The tab shows what the category sets ("Allowed in …", "Denied in
…"), **Use only the rules of &lt;category&gt;** resets a channel to its
category, and **Remove all rules** clears it.

Channel rules can change everything a member does inside a channel: seeing
and reading, writing, files, links, `@everyone`, voice, video, screen sharing,
temporary channels, plus *Manage channels* and the moderation permissions
except *Ban members*. Server management permissions come only from roles.

You can only change permissions you hold yourself in that channel, and
Helium stops you from locking yourself out of a channel by accident.

### Check a member's access

**Check a member's access** at the bottom of the tab shows what a chosen
member could see and do with the rules as you set them, before you save.

### Delegating a category

Allowing **Manage channels** for a role on a category lets that role create,
edit, sort and delete the channels inside that category, without managing
the rest of the server. Allow *Move members* there too, and the role can
move people between the category's voice channels. Creating channels at the
top level and changing the AFK flag still need *Manage channels*
server-wide.

### Common recipes

| Goal | Rules |
|---|---|
| Announcements: everyone reads, moderators write | Everyone: deny *Send messages*. Moderator: allow *Send messages* |
| Staff-only category | Turn on *Private*, pick the Moderator and Administrator roles |
| Voice channel where only members may talk, guests listen | Guest: deny *Speak* |
| Stage for a speaker | Everyone: deny *Use voice activation* (push-to-talk only) and deny *Speak*; Speaker role: allow *Speak* and *Priority speaker* |
| No uploads in a channel | Everyone: deny *Attach files* |

## The channel overview

**Administration › Channels** (needs *Manage roles*) lists all channels that
have their own rules. Pick a member to see, for every channel, whether they
can see it and what they can do there. Each row links to the channel's
permission editor.

## Shared channels

Text channels can be shared with connected Helium servers. Shared channels
show a globe in the sidebar. See [Shared channels](Shared-Channels).

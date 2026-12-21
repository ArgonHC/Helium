# Moderation

Moderators find their actions in the **user menu**: click a member's name in
a message, the member list or a voice channel. Which actions appear depends
on the moderator's permissions, and they only work on members whose highest
role is lower than the moderator's own.

## In voice channels

| Action | Permission | Effect |
|---|---|---|
| Server mute | *Mute members* | The member cannot speak for anyone until unmuted; shown as *Muted by a moderator* |
| Server deafen | *Deafen members* | The member hears nothing and cannot speak |
| Move to … | *Move members* | Moves the member to another voice channel; also by dragging their name in the sidebar |
| Disconnect from voice | *Kick members* | Ends the member's voice connection |

## Timeouts

**Time out** (needs *Mute members*) for 60 seconds, 5 or 10 minutes, 1 hour,
1 day or 1 week, with an optional reason. During a timeout the member can
read, but not write, react, upload, send direct messages, call or join voice
channels; an active voice connection ends. The member sees until when the
timeout lasts, and moderators see a badge in the member list. **Lift
timeout** ends it early.

## Kick and ban

- **Kick** (needs *Kick members*) ends all sessions of the member. They can
  sign in again right away; use it to throw someone out of a heated
  situation.
- **Ban** (needs *Ban members*) signs the member out and blocks sign-in for
  1 hour, 1 day, 1 week, 30 days or permanently, with a reason. *Also ban the
  IP address* additionally blocks their last known IP address (the server
  setting *Ban IP addresses with accounts* sets the default).

**Administration › Bans** lists active bans, can show expired and lifted
ones, lifts bans, and bans IP addresses or whole ranges (for example
`203.0.113.0/24`) to block sign-in and registration from there.

## Messages

- Members with *Manage messages* delete messages of others and pin messages
  in channels.
- The **word filter** (**Administration › Server settings › Moderation**)
  refuses messages with blocked words or phrases. A `*` at the start or end
  also matches longer words (`spam*`). Members with *Manage messages* are
  not filtered.
- **Slow mode** per text channel limits how often members can post.
  Members with *Bypass channel limits* (moderators by default) are exempt.
- **Retention** deletes old messages automatically, server-wide or per
  channel.

## Accounts

Members with *Manage users* can disable accounts, reset passwords and second
factors, and approve or delete accounts under **Administration › Users**
(see [Members and invites](Members-and-Invites)).

## Moderating shared channels

In channels shared with other Helium servers, moderators of the sharing
server can delete any message and time out members of the other server.
Moderators of the receiving server delete messages of their own members
everywhere, and other messages only on their own server. See
[Shared channels](Shared-Channels#rules-and-moderation).

## Keeping track

Every moderation action is written to the **audit log** (**Administration ›
Audit log**), with who did what to whom, when and from which IP address.

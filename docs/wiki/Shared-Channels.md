# Shared channels

[Connected Helium servers](Federation) can share text channels, so
communities on different servers talk in one channel. Each server keeps its
own copy, and messages arrive within seconds.

Sharing works independently of sign-in trust: an **active connection**
between the two servers is enough. Both servers need Helium 0.4.0 or later.

## Sharing a channel

On the server that owns the channel (the **host**), an administrator with
*Manage server*:

1. Opens **Administration › Federation › Shared channels**.
2. Chooses **Share a channel**, picks a text channel and the connected
   server, and clicks **Share**.

The offer appears on the other server within a minute.

> [!WARNING]
> If the channel is private on your server, everybody who can see the copy
> on the other server reads it. Its administrators decide who that is.

## Accepting a channel

On the receiving server, an administrator opens **Administration ›
Federation › Shared channels**, finds the offer under **Offered by other
servers** and clicks **Accept**. They choose the **name on this server** and
the **category**. A copy with the latest 50 messages appears in the sidebar.

## What is shared

| Shared in both directions | Stays on each server |
|---|---|
| Messages, replies, edits and deletions | Pins |
| Reactions with standard emojis | Read state and unread counts |
| Attachments | Notifications and mute settings |
| Mentions, display names and avatars | Permissions of the copy |

Custom emojis of the other server show as `:name:`. Roles belong to one
server: members of the host can mention the host's roles, which reach only
the host's members and show as *@unknown role* on the other server. The copy
offers no role mentions.

Shared channels show a **globe** in the sidebar and *Shared by …* or *Shared
with …* in the header. Members of the other server are marked with their
server's name. They do not appear in the member list and cannot be messaged
or called from there. If one of them later signs in to your server through
[federation](Federation), their account becomes a normal one.

## Rules and moderation

The host owns the channel: its **timeouts, slow mode and word filter** apply
to everyone who writes in it, also to members of the other server.

- **Moderators of the host** can delete any message and time out members of
  the other server.
- **Moderators of the receiving server** delete messages of their own
  members everywhere, and other messages only on their own server.

## Stopping

- **Stop sharing** (on the host): the other server keeps the messages so far,
  but nobody there can write anymore. You can share the channel again later.
- **Delete copy** (on the receiving server): deletes the copy and its
  messages there. The host keeps the channel, and the offer can be accepted
  again later.
- Removing the server connection also stops sharing; the copy stays
  readable.

## Delivery problems

The host sends changes right away and retries failed deliveries every 30
seconds. The shared channels list shows *Delivery failing* with the error
and the time of the last delivery. When the host cannot be reached, members
of the receiving server cannot send in the channel until it is back.

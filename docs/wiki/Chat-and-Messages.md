# Chat and messages

Text chat happens in **text channels** (listed with `#` in the sidebar) and in
**direct messages** with one other person. Voice channels have no chat of
their own.

## Finding your way

- The **sidebar** on the left lists categories, channels and your direct
  messages. Bold channels have unread messages, a red badge counts mentions
  of you. Right-click a channel (or use its menu) to mark it as read, mute it
  or copy its link.
- **Dashboard** (under the search box) shows the server's banners, unread
  conversations, who is talking in which voice channel, who is online, recent
  direct messages, upcoming events and connected servers.
- **Search** in the sidebar, or <kbd>Ctrl</kbd>+<kbd>K</kbd>, opens the quick
  switcher: type a channel, person or direct message and press
  <kbd>Enter</kbd>. Start with `#` for channels only or `@` for people only.
- The **member list** on the right shows everyone, grouped by role, with
  status and voice channel. It can be narrowed to avatars only, and filtered
  with its search box.

## Writing messages

| Key | Action |
|---|---|
| <kbd>Enter</kbd> | Send |
| <kbd>Shift</kbd>+<kbd>Enter</kbd> | New line |
| <kbd>↑</kbd> in an empty message box | Edit your last message |
| <kbd>Esc</kbd> | Cancel a reply or an edit |

A message can have up to 4,000 characters and 10 attachments. Others see
*... is typing* while you write.

### Formatting

Helium understands a safe subset of Markdown:

| You type | You get |
|---|---|
| `**bold**` | **bold** |
| `*italic*` or `_italic_` | *italic* |
| `__underline__` | underlined text |
| `~~strike~~` | ~~strike~~ |
| `\|\|spoiler\|\|` | hidden until clicked |
| `` `code` `` | `code` |
| ```` ```lang ```` … ```` ``` ```` | code block with syntax label and a copy button |
| `> quote` | block quote |
| `# Heading`, `##`, `###` | headings |
| `- item`, `* item`, `1. item` | lists, nested by indentation |
| `[text](https://example.com)` | link |
| `<https://example.com>` | link without preview |
| `\*` | a literal `*` (backslash escapes any formatting character) |

HTML is never rendered, and links only work for `http`, `https` and `mailto`.

### Mentions

Type `@` and pick a person from the suggestions. They get a notification and
a mention badge. `@everyone` notifies everybody who can see the channel; it
needs the *Mention everyone* permission.

**Roles** can be mentioned too: type `@` and the role name (for example
`@Raid Leads`), or pick the role from the suggestions. Every member of the
role who can see the channel gets a notification and a mention badge, just
like a personal mention. Roles with *Allow mentioning this role* can be
mentioned by everyone who may write in the channel; other roles only by
members with *Mention everyone*. Role mentions show in the role's colour.
Direct messages and channels shared by another server have no role
mentions, because roles belong to one server.

### Emojis

- The **emoji button** in the message box opens the picker with search (in
  English and German), categories, recently used emojis and skin tones. Hold
  <kbd>Shift</kbd> to pick several.
- Type `:` and a few letters (for example `:party`) for suggestions while you
  write.
- **Server emojis** uploaded by the administrators (under
  **Administration › Emojis**, up to 200) appear in the picker and in the
  suggestions and work in messages and reactions.

### Attachments

Click the paperclip, drag files onto the conversation, or paste images from
the clipboard. Images and videos show inline and open in a lightbox. Helium
removes location and camera data (EXIF) from photos. The maximum file size,
your storage quota and blocked file types are set by the server.

### Link previews

When the server has link previews turned on and you may *Embed links*, posted
links show a title, description and image. The server fetches them, so your
IP address never reaches the linked site. Put a link in `<...>` to suppress
its preview.

## Working with messages

Hover a message (or tap it on a touch screen) for its toolbar:

- **Reactions**: your three most recent emojis are one click away, the
  smiley opens the full picker. Click a reaction under a message to add or
  remove your own; hover it to see who reacted. A message can have up to 20
  different reactions.
- **Reply** quotes the message. Replies form a **thread**: the original
  message shows the number of replies, and **Open thread** shows the message
  with all replies in a side panel with its own message box.
- **Edit** and **Delete** for your own messages. Hold <kbd>Shift</kbd> while
  clicking delete to skip the confirmation. Moderators can delete messages of
  others.
- **More**: copy the text, a link to the message or its ID, and pin or unpin
  it.

## Pinned messages

Pins keep important messages at hand. In channels, members with *Manage
messages* (moderators) pin; in direct messages, both people can. Up to 50
messages per conversation. The pin button in the conversation header lists
them; click one to jump to it.

## Search

The magnifier in the conversation header searches messages, in **This
conversation** or **Everywhere** you have access, optionally only messages
**From** one person.

## Media and files

The gallery button in the conversation header shows every image and video of
the conversation as a grid, or all files as a list, with a link to the
message each one came from.

## Direct messages

Start one with the **+** next to *Direct messages* in the sidebar (**New
message**, then find a person), or with **Send message** in someone's
profile or user menu. Direct messages need the *Direct messages* permission,
which guests do not have by default.

**Read receipts**: under your last message you see *Seen* once the other
person read it. This works only when both of you have it on, and can be
turned off under **Settings › My account › Privacy**.

From a direct message you can also start a [voice or video call](Voice-and-Video#direct-calls).

## Channel rules that affect writing

- **Slow mode**: you can send one message per set interval (shown in the
  message box).
- **Read-only channels**: the message box is replaced by *You cannot send
  messages in this channel*.
- **Timeouts**: a moderator can time you out; you can read but not write,
  react or join voice until it ends.
- **Word filter**: messages with a blocked word are refused.
- **Retention**: old messages can be deleted automatically after a number of
  days set for the server or the channel.

## Messages from bots and other servers

- Messages from **webhooks** and **bot accounts** carry a *Bot* badge.
- In **shared channels**, members of another Helium server are marked with
  their server's name. See [Shared channels](Shared-Channels).

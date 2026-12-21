# Soundboard

The Soundboard keeps short sounds on the server, which members with
permission play to everyone in their voice channel, right from the voice
controls.

Install it under **Administration › Apps** (see [Apps](Apps)).

## Playing sounds

1. Join a voice channel.
2. Click the **music note** in the voice controls to open the soundboard.
3. Click a sound to play it for everyone in the channel. The preview
   button next to it plays the sound only for you.

- **Stop all sounds** stops what is playing for you.
- A **cooldown** (3 seconds by default) applies between two sounds of the
  same member.
- You cannot play sounds while you may not speak (server-muted, or no
  *Speak* permission).
- **Soundboard volume** at the bottom sets how loud you hear sounds others
  play; 0 % turns them off for you. Deafened members hear nothing.

## Managing sounds

Members with *Manage sounds* open the library with the **gear** in the
soundboard, or on the app's admin page:

- **Add sound**: MP3, Ogg (Vorbis or Opus) or WAV, at most 4 MiB and the
  configured maximum length. MP3 plays in every browser. Give it a name, an
  optional emoji and a volume.
- **Edit** or **Delete** existing sounds.

A server holds up to 100 sounds.

## Settings

| Setting | Default | Meaning |
|---|---|---|
| Cooldown per member | 3 s | 1-60 s between two sounds of one member |
| Longest sound | 10 s | 1-30 s; applies to new uploads, existing sounds stay |

## Permissions

| Permission | Allows | Default |
|---|---|---|
| Play sounds | Play sounds to everyone in the own voice channel | Roles with *Mute members* (Moderator) |
| Manage sounds | Upload, rename and delete sounds | Roles with *Manage server* |

## How it works

Playing a sound sends a short notice to everyone in the channel; each
browser downloads the sound once and plays it locally. Sounds therefore play
in full quality and do not take a speaker slot, but they do not reach
recordings of the [Podcaster](App-Podcaster) app.

# Podcaster

Podcaster records conversations in voice channels on the server: **one track
per speaker** for editing, plus a **mixed MP3** to listen to right away.
Everyone in the channel sees and hears that it is being recorded.

Install it under **Administration › Apps** (see [Apps](Apps)).

## Recording

1. Join the voice channel.
2. Click the **record button** in the voice controls, optionally enter a
   title (used for the downloads, for example "Episode 12"), and start.
3. Everyone in the channel hears a start tone and sees a red **REC** notice,
   also members who join later. The sidebar marks the channel as recorded.

The recording goes on when the person who started it leaves. It ends when

- someone with permission stops it (**Stop recording**),
- the channel stays empty for 30 seconds,
- it reaches the maximum length (4 hours by default),
- the channel is deleted or gets end-to-end encryption, or the app is
  switched off.

Only microphone audio that the channel actually hears is recorded: nothing
from muted members or members who may not speak. Soundboard sounds and
screen share audio are not part of the recording.

Channels with **end-to-end encryption** cannot be recorded, because the
server only sees encrypted audio. Up to 10 channels can be recorded at the
same time.

> [!IMPORTANT]
> Depending on your country, recording conversations may need the consent of
> everyone involved. Tell your members when and why you record.

## Recordings

**Administration › Recordings** (app permission *Manage recordings*) lists
all recordings with title, channel, length, speakers and status
(*Recording*, *Processing*, *Ready*, *Failed*):

- a **player** to listen in the browser,
- **MP3 (mixed)**: all speakers in one file (mono 96 kbit/s, stereo
  160 kbit/s for stereo and music-mode channels),
- **Tracks (ZIP)**: one Ogg Opus file per speaker, all starting at the same
  time, for editing in Audacity, Reaper and similar,
- **Rename** and **Delete**.

If the server restarts during a recording, Helium finishes it from what was
written up to then (*Ended by a server restart*).

## Settings

| Setting | Default | Meaning |
|---|---|---|
| Maximum length | 4 hours | 10 minutes to 12 hours; a recording stops automatically after this time |
| Keep recordings | 30 days | Finished recordings are deleted after this many days (up to 365); *Until deleted* keeps them |

## Permissions

| Permission | Allows | Default |
|---|---|---|
| Record | Start and stop recordings of the own voice channel | Roles with *Mute members* (Moderator) |
| Manage recordings | Listen to, download, rename and delete recordings, and stop any running recording | Roles with *Mute members* (Moderator) |

## Storage (administrators)

- Recordings are stored in the uploads volume, encrypted when upload
  encryption is on. They do not count against upload quotas.
- Plan for about **30 MB per hour and speaker** at 64 kbit/s (silence takes
  almost no space) plus the MP3: 43 MB per hour (mono) or 72 MB per hour
  (stereo). Processing needs about twice the final size for a short time.
- `backup.sh` includes recordings with the uploads; `--no-uploads` and the
  server's automatic backups leave them out.
- The prebuilt images contain `opusdec` and `lame` for the MP3. Without them
  (custom builds), recordings only offer the ZIP.

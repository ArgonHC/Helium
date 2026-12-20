# Voice and video

## Joining a voice channel

Click a voice channel (🔊) in the sidebar to join it; the people inside are
listed under it. Your browser asks for microphone access the first time.

- Channels with a **lock** need a password. Members with *Bypass channel
  limits* join without one, and also join full channels.
- Channels with **E2EE** are end-to-end encrypted (see below).
- You can be in one voice channel at a time. Joining from another tab or
  device moves your connection there.

While connected, the **voice panel** at the bottom of the sidebar shows the
channel, the connection quality (round-trip time, packet loss, jitter and
whether you are connected directly or through the TURN relay) and a button to
leave. The voice channel page shows everyone in the channel as tiles; a
green frame marks who is speaking.

## Controls

| Button | Action |
|---|---|
| Microphone | Mute or unmute (<kbd>Ctrl</kbd>+<kbd>Shift</kbd>+<kbd>M</kbd>) |
| Headphones | Deafen: turn off sound and microphone (<kbd>Ctrl</kbd>+<kbd>Shift</kbd>+<kbd>D</kbd>) |
| Camera | Turn the camera on or off |
| Screen | Share a screen, window or browser tab; the arrow next to it opens the options |
| Gear | Voice and audio settings |
| Red button | Leave the channel |

Installed [apps](Apps) can add buttons, for example the
[Soundboard](App-Soundboard) (music note) and the [Podcaster](App-Podcaster)
record button.

## Settings for your microphone

**Settings › Voice and audio**:

- **Devices**: microphone and output (speakers or headphones). Browsers show
  device names only after you allowed microphone access once; some
  browsers always use the system's default output.
- **Microphone volume** and **Output volume**.
- **Microphone test**: shows your level. With voice activation, click into
  the meter to set the threshold; the bar turns green while you are
  transmitted. **Hear yourself** plays your processed microphone back (use
  headphones).
- **Input mode**:
  - **Voice activation** transmits when you speak. *Activation threshold*
    sets how loud you must be, *Hold time* how long it keeps transmitting
    after you stop.
  - **Push-to-talk** transmits only while you hold a key. Choose any key or a
    mouse button (middle or side buttons). *Release delay* keeps transmitting
    briefly so the last word is not cut off. Some channels require
    push-to-talk.
- **Voice processing**:
  - **Noise suppression**: *RNNoise* (recommended) removes keyboard clicks,
    fans and background noise very effectively; *Browser* uses the browser's
    own filter.
  - **Echo cancellation**: needed when you use speakers instead of
    headphones.
  - **Automatic gain control** evens out your volume.

> [!TIP]
> In the browser, push-to-talk and the mute shortcuts only work while the
> Helium tab is active. The [desktop app](Mobile-and-Desktop-Apps) reads them
> globally, also while a game is in the foreground.

## Listening

- **Per-person volume**: click a person's name (in the voice channel or the
  member list) and use **Volume** (0-200 %) or **Mute for me**. Only you are
  affected.
- **Speaking indicators** show everyone who talks, even in big channels.
- **Interface sounds** for joining, leaving and muting can be changed or
  turned off under **Settings › Notifications** (sound packs *Classic*,
  *Soft* or *Off*).

### How big channels stay clear

Helium forwards only the loudest speakers (three by default) to each
listener. That keeps large channels understandable and cheap on bandwidth.
Members with *Priority speaker* are always heard, and while they talk
everyone else gets quieter (by 12 dB), so calls from a raid or event lead
cut through. The [Raid Voices](App-Raid-Voices) app can make raid roles
priority speakers too.

## Camera and screen sharing

- **Camera** turns on your camera (choose it under **Settings › Video**,
  with a preview).
- **Share screen** shares a screen, window or tab. The options next to the
  button choose a preset:
  - *Text and slides* (15 fps, sharp),
  - *Balanced* (30 fps),
  - *Motion and games* (60 fps, if the server allows it),
  
  and **Share tab or system audio** (supported by Chromium-based browsers).
- Click a tile to **focus** it, or open it in **full screen**.

Cameras and screen sharing need the *Video* and *Share screen* permissions,
and the channel must allow video. Helium sends each viewer only the streams
they actually see, in a quality that fits the tile size.

## Channel types and limits

Administrators configure voice channels in their **Voice** tab (see
[Channels and categories](Channels-and-Categories#voice-settings)):

| Setting | Effect for you |
|---|---|
| Audio bitrate | Sound quality: 64 kbit/s is plenty for speech, music benefits from 128 kbit/s or more |
| Stereo | Two audio channels, for music or instruments |
| Music mode | Voice processing and voice activation are off, for unaltered sound |
| Push-to-talk only | Voice activation is disabled |
| Video and screen sharing | Whether cameras and screen sharing are allowed |
| Participant limit | The channel is full at this number |
| Password | Needed to join |
| AFK channel | Nobody can speak; inactive members are moved here |

### End-to-end encrypted channels

In channels with **end-to-end encryption**, audio and video are encrypted in
the browsers, so not even the server can listen in. Open **Encryption details** in the
voice channel to see the **safety code** and compare it with the other
participants, for example by reading it out: if everyone sees the same code,
nobody is listening in. E2EE needs a current browser (Chrome, Edge, Firefox
or Safari with WebRTC Encoded Transform); older browsers cannot join these
channels, and they cannot be recorded.

### AFK

If the server has an AFK channel, members who neither speak nor use Helium
for a while (15 minutes by default) are moved there.

### Temporary channels

Members with *Create temporary channels* open their own voice channel from
the server menu (**Create temporary channel**). It is deleted automatically
when the last person leaves.

## Direct calls

Call a single person from a direct message (phone or camera icon in the
header) or from their user menu. They can accept with or without video, or
decline. Calls connect directly between both browsers when possible and fall
back to the server's TURN relay otherwise. If the person is offline, they see
a missed call; if they are in another call, you are told so.

Calls need the *Direct calls* permission.

## Being moderated

Moderators can **mute** or **deafen** you for everyone, **move** you to
another channel (also by drag and drop in the sidebar) or **disconnect** you.
A server mute shows as *Muted by a moderator*. A [timeout](Moderation#timeouts)
ends your voice connection and keeps you out of voice channels until it is
over.

## Problems with voice?

See [Troubleshooting › Voice and video](Troubleshooting#voice-and-video).

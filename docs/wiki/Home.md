<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/ArgonHC/Helium/main/docs/brand/helium-logo-on-dark.svg">
  <img src="https://raw.githubusercontent.com/ArgonHC/Helium/main/docs/brand/helium-logo-on-light.svg" alt="Helium" width="280">
</picture>

**Self-hosted voice, video and chat in the browser**

</div>

Welcome to the Helium wiki. Helium is a self-hosted communication platform
for communities, clans and teams: voice channels with the audio quality of
classic voice servers, text chat with the comfort of modern chat apps, and
everything running on your own server with one command.

This wiki is the handbook for everyone who runs or uses a Helium server. The
technical reference (architecture, REST API, development setup) lives in the
[`docs/` folder](https://github.com/ArgonHC/Helium/tree/main/docs) of the
repository.

## Where to start

| I want to … | Read |
|---|---|
| set up my own Helium server | [Installation](Installation), then [First steps](First-Steps) |
| learn how to use Helium as a member | [Chat and messages](Chat-and-Messages), [Voice and video](Voice-and-Video) |
| install the Windows, macOS, Linux or Android app | [Mobile and desktop apps](Mobile-and-Desktop-Apps) |
| manage roles, channels and members | [Admin panel](Admin-Panel), [Roles and permissions](Roles-and-Permissions) |
| add raid roles, a soundboard or recordings | [Apps](Apps) |
| connect my server with another Helium server | [Federation](Federation), [Shared channels](Shared-Channels) |
| keep the server safe and up to date | [Updates](Updates), [Backups and restore](Backups-and-Restore), [Security hardening](Security-Hardening) |
| fix a problem | [Troubleshooting](Troubleshooting), [FAQ](FAQ) |

## Helium at a glance

- **Voice for 50+ people per channel** through a built-in WebRTC SFU that
  forwards only the loudest speakers, Opus from 16 to 320 kbit/s, stereo and
  music mode, push-to-talk, RNNoise noise suppression and priority speakers.
- **Video and screen sharing** in voice channels, plus direct voice and video
  calls between two people.
- **Chat** with Markdown, mentions, threads, reactions, custom emojis, pinned
  messages, file uploads, search, an event calendar and read receipts.
- **Security first**: TLS 1.3, DTLS-SRTP, optional end-to-end encryption per
  voice channel, Argon2id passwords, two-factor authentication, passkeys,
  single sign-on, role-based permissions and a tamper-evident audit log.
- **Easy to run**: one installer for all major Linux distributions, prebuilt
  images, automatic certificates, an admin dashboard, scheduled backups and
  updates with automatic rollback.
- **Apps** that ship with Helium: Raid Voices, WoW Forever, Soundboard,
  Podcaster and Pen & Paper.
- **Connected servers**: members of a trusted Helium server sign in with
  their existing account, and text channels can be shared between servers.
- **Everywhere**: any modern browser, installable as a PWA, plus apps for
  Android, iOS, Windows, macOS and Linux. The interface is available in
  English and German.

![Channel chat with the member list](https://raw.githubusercontent.com/ArgonHC/Helium/main/docs/screenshots/chat.png)

## Project status

Helium is under active development. Releases are published on the
[releases page](https://github.com/ArgonHC/Helium/releases); see the
[Release history](Release-History) for what changed in each version. Until
version 1.0, updates may contain breaking changes, which the release notes
always explain.

## Getting help

- Search this wiki and the [FAQ](FAQ).
- Report bugs and suggest features with the
  [issue forms](https://github.com/ArgonHC/Helium/issues/new/choose).
- Report security problems privately, as described in the
  [security policy](https://github.com/ArgonHC/Helium/security/policy).

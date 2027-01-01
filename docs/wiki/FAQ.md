# Frequently asked questions

## General

### What is Helium?

A self-hosted platform for voice, video and text chat. It combines the
audio quality and lightweight feel of classic voice servers with the comfort
of modern chat apps, and runs on your own server.

### Do my members need to install anything?

No. Helium runs in any modern browser (Chrome, Edge, Firefox, Safari) and
can be installed as a web app. Native apps for Android, iOS, Windows,
macOS and Linux are optional; they add background voice, native push and global
hotkeys. See [Mobile and desktop apps](Mobile-and-Desktop-Apps).

### What does it cost?

Nothing. Helium is open source under the Apache License 2.0. You only pay
for your server.

### Which languages does the interface support?

English and German. Each member picks their language in the settings;
the server default applies to visitors. Translations are welcome, see
[Contributing](Contributing).

### Is Helium ready for production?

Helium is in active development and has not reached 1.0 yet. Until then,
updates may contain breaking changes; the release notes always explain them.
Keep automatic backups on and read the release notes before updating.

## Running a server

### How many users can one server handle?

A server with 2 vCPU, 2-4 GB RAM and 100 Mbit/s handles around 500 connected
users with several busy voice channels and little video. Voice channels are
built for 50 or more people. Video and screen sharing need the most
bandwidth. See [Installation](Installation#before-you-start).

### Can I run Helium at home?

Yes, with a public IPv4 address and port forwarding for all
[ports](Installation#ports) on your router, plus a domain (a dynamic DNS name
works). Behind carrier-grade NAT (common with DS-Lite connections) incoming
connections are impossible; use a small VPS instead.

### Can I run Helium behind my existing reverse proxy or next to another website?

The supported setup lets Helium's own Caddy use ports 80 and 443 on the
server's address. Running it behind another reverse proxy is not documented
or tested; voice also needs the UDP ports directly. Use a dedicated server,
VM or IP address for Helium.

### Does Helium need a domain?

For use over the internet, yes: browsers require HTTPS for microphone access,
and Let's Encrypt issues certificates for domains. For tests on a LAN,
`localhost` or an IP address with a self-signed certificate works. You can
change the domain later in the admin panel (see
[Domain and HTTPS](Domain-and-HTTPS)).

### Which architectures are supported?

Prebuilt images exist for amd64 (x86_64) and arm64 (for example Raspberry Pi
4/5 with a 64-bit OS, Ampere servers). Other architectures build from source.

### How do I update?

`cd /opt/helium && sudo ./scripts/update.sh`. It backs up first and rolls
back automatically if something goes wrong. See [Updates](Updates).

### Does Helium send e-mails?

Not in the current version. Approvals happen in the admin panel, and
administrators reset forgotten passwords.

### Does Helium contact any third parties?

Only for features you use: GitHub for update checks, Let's Encrypt for
certificates, the push services of browsers, Apple and Google for push
notifications, your identity provider for single sign-on, Blizzard for the
WoW Forever app, websites for link previews (off by default), connected
Helium servers, and your backup storage. Members' browsers only talk to your
server and, for direct calls, to each other.

## Voice and video

### How is the audio quality?

Helium uses Opus from 16 to 320 kbit/s per channel, with optional stereo and
a music mode without voice processing. RNNoise removes background noise in
the browser.

### Can the server operator listen in?

Voice and video are always encrypted on the way (DTLS-SRTP), but the server
forwards them and could technically access them. In channels with
**end-to-end encryption** it cannot: audio and video are encrypted in the
browsers. Compare the safety code to be sure. See
[Voice and video](Voice-and-Video#end-to-end-encrypted-channels).

### Does push-to-talk work while I play a game?

In the browser, only while the Helium tab is active. The Windows, macOS
and Linux apps have global push-to-talk, mute and deafen keys.

### Are calls between two people routed through the server?

Direct calls connect the two browsers directly when possible (peer-to-peer)
and use the server's TURN relay only when a direct connection fails.

## Communities

### Can I connect my Helium server with a friend's server?

Yes. With [federation](Federation) members of a trusted server sign in with
their existing account, and [shared channels](Shared-Channels) let both
communities write in the same text channel.

### Can I import my community from another chat service?

There is no importer. Recreate channels and roles, and invite your members
with an invite link.

### Can bots post into channels?

Yes: [webhooks](Webhooks-and-Bots#incoming-webhooks) for notifications from
other services, and [bot accounts](Webhooks-and-Bots#bot-accounts) with an
API token for your own scripts.

### Can I add my own apps?

Apps are compiled into Helium, so new apps come as contributions to the
project. Webhooks and bot accounts cover many automation needs without code
changes on the server.

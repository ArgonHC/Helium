# How Helium works

A short tour of the architecture. The complete design, including data flows,
the data model and every security control, is in
[`docs/architecture.md`](https://github.com/ArgonHC/Helium/blob/main/docs/architecture.md);
the REST API and WebSocket protocol are in
[`docs/api.md`](https://github.com/ArgonHC/Helium/blob/main/docs/api.md).

```mermaid
flowchart LR
  B["Browser, PWA or app"] -- "HTTPS + WSS :443" --> C["Caddy<br>TLS, Let's Encrypt, web app"]
  C --> S["Helium server (Go)<br>API, signaling, SFU"]
  B -- "WebRTC media UDP :50000" --> S
  B -. "TURN :3478 (fallback)" .-> T["coturn"]
  S --> P[("PostgreSQL")]
  S --> R[("Redis")]
  S <-. "signed HTTPS" .-> F["Other Helium servers"]
```

## Components

| Component | Technology | Role |
|---|---|---|
| Web app | React 19, TypeScript, Vite, Tailwind | The whole user interface, installable as a PWA |
| Helium server | Go, one binary | REST API, WebSocket signaling and events, SFU for voice and video, background jobs |
| Caddy | Caddy 2 | TLS certificates, HTTP/3, serves the web app, proxies the API |
| PostgreSQL | PostgreSQL 18 | All data |
| Redis | Redis | Rate limits and short-lived caches |
| coturn | coturn | TURN relay for clients behind strict firewalls |
| Apps | Capacitor (Android, iOS), Tauri (Windows, macOS), Electron (Linux) | Native shells around the server's web app |

## Voice and video

Helium has a built-in **SFU** (selective forwarding unit) based on Pion
WebRTC. Every participant sends their audio once to the server, which
forwards it to the others without mixing or decoding.

To keep large channels clear and cheap, the server forwards only the
**loudest speakers** (three by default, at most five) to each listener. It
reads the audio level from each packet's header, so it does not need to
decode the audio and this also works with end-to-end encryption. Speaking
indicators still show everybody who talks.

Cameras send several quality layers (simulcast); each viewer receives the
layer that fits the tile size and only for the tiles they actually see.
Direct calls between two people connect the browsers directly when
possible.

All media is encrypted with DTLS-SRTP. Channels with **end-to-end
encryption** additionally encrypt each audio and video frame in the
browsers with keys the server never sees.

## Chat and real time

The browser keeps one WebSocket connection to the server. Messages, typing
indicators, presence, voice state and every change in the admin panel arrive
over it immediately. Messages and files are stored in PostgreSQL and on the
uploads volume; files can be encrypted at rest with per-file keys.

## Accounts and security

- Passwords are hashed with Argon2id; second factors are TOTP, recovery codes
  and passkeys (WebAuthn); single sign-on uses OpenID Connect.
- Access tokens live 10 minutes; refresh tokens rotate on every use and sit
  in a strict, HTTP-only cookie.
- Permissions are a role-based bit mask with channel-level allow and deny
  rules.
- Security-relevant events go into a hash-chained audit log.

## Federation

Helium servers identify each other with an Ed25519 key derived from their
`ENCRYPTION_KEY`. Every request between servers is signed. Signing in with
another server works like an OpenID Connect code flow between the two
servers. Shared channels are owned by one server, which orders all changes
and pushes them to the others.

## Scaling

Helium is a single-node design: one server handles presence, voice and
events in one process. This keeps operations simple and is enough for
hundreds of concurrent users on a small server.

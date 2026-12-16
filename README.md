# Helium

**Self-hosted voice, video and chat in the browser.** Helium combines the
lightweight feel and audio quality of classic voice servers with the comfort of
modern chat apps: no client to install, one command to deploy, security first.

> **Status:** early development (stage 4 of 5). Architecture, database
> schema, deployment tooling, the backend core (accounts, 2FA, passkeys,
> SSO, roles, audit log, update checker), the real-time engine (WebSocket
> signaling, SFU with active-speaker routing, TURN, chat, DMs, uploads,
> moderation, P2P call signaling; see [docs/api.md](docs/api.md)) and the web
> app core (sign-in with 2FA and passkeys, real-time state, audio engine with
> VAD, push-to-talk, RNNoise and per-user volume, SFU and P2P sessions,
> optional end-to-end encryption, English and German UI, installable PWA with
> Web Push) are in place. Stage 5 added the full user interface (channel
> management, Markdown chat with search, voice stage, member list, settings
> dialog) and the admin dashboard (overview, updates, users, roles, invites,
> server settings, audit log, backups, bans).
> See [docs/architecture.md](docs/architecture.md#14-implementation-stages).

## Features

- **Voice channels for 50+ participants** through an integrated WebRTC SFU
  (Pion) with active-speaker routing, Opus at 16-320 kbit/s, stereo and music
  mode.
- **Video and screen sharing** (with tab/system audio) in channels and calls.
- **1:1 calls** peer-to-peer with automatic TURN fallback.
- **Audio comfort:** device selection, mic gain and level meter, loopback
  test, RNNoise noise suppression, echo cancellation, AGC, voice activity
  detection with adjustable threshold, push-to-talk, mute/deafen, per-user
  volume (0-200 %), speaking indicators, priority speaker with ducking, AFK
  channel, connection HUD, sound packs.
- **Chat:** channel chat and direct messages with Markdown, mentions, typing
  indicators, unread counters, drag-and-drop uploads, image lightbox, media
  player, privacy-preserving link previews and retention policies.
- **Security:** TLS 1.3, DTLS-SRTP, optional end-to-end encryption per
  channel, Argon2id, TOTP and recovery codes, passkeys (WebAuthn), OIDC single
  sign-on, session management, RBAC, rate limiting, strict security headers and
  a tamper-evident audit log.
- **Administration:** invite links, registration modes, roles, moderation
  (kick, ban, server mute, move), live metrics, update notifications from
  GitHub releases, backup management.
- **PWA:** installable on desktop and mobile, Web Push notifications,
  English and German UI.

## Requirements

| | Minimum | Recommended (500 users) |
|---|---|---|
| CPU | 1 vCPU | 2-4 vCPU |
| RAM | 1 GB | 4 GB |
| Disk | 10 GB | 20 GB + uploads |
| Network | public IPv4, 20 Mbit/s | 100 Mbit/s+ |
| OS | Debian 12+, Ubuntu 22.04+, Fedora 41+, RHEL/Rocky/AlmaLinux 9+, Arch Linux, openSUSE Leap 15.6+/Tumbleweed | |
| Software | installed automatically: Docker Engine 24+ with Compose plugin, git, curl | |

A domain name with an `A` record pointing to the server is needed for
Let's Encrypt certificates. For local tests, `localhost` or a LAN IP works with
a self-signed certificate.

## Installation

```bash
curl -fsSL https://raw.githubusercontent.com/ArgonHC/Helium/main/scripts/install.sh -o install.sh
less install.sh          # review before running as root
sudo bash install.sh
```

The installer

1. detects the distribution and package manager (`apt`, `dnf`, `yum`,
   `pacman`, `zypper`) and installs Docker and the Compose plugin from the
   official repositories if needed,
2. clones the latest release to `/opt/helium` (or uses the checkout it is run
   from),
3. asks for domain, Let's Encrypt e-mail, public IP, registration mode and the
   first administrator,
4. writes `.env` (mode 0600) with freshly generated secrets (`JWT_SECRET`,
   `TURN_SECRET`, `ENCRYPTION_KEY`, `POSTGRES_PASSWORD`,
   `POSTGRES_APP_PASSWORD`, `REDIS_PASSWORD`),
5. checks DNS and port availability, offers to open the firewall ports in
   `ufw` or `firewalld`,
6. builds and starts the stack, waits for the health checks and creates the
   administrator account.

### Unattended installation

```bash
printf '%s' 'a-long-admin-password' > /root/helium-admin.pw
sudo bash install.sh --unattended \
  --domain chat.example.com --email admin@example.com \
  --admin-user admin --admin-email admin@example.com \
  --admin-password-file /root/helium-admin.pw \
  --registration invite --configure-firewall
```

Without a password file (or `HELIUM_ADMIN_PASSWORD`), a random password is
generated and printed once. Run `install.sh --help` for all options
(`--public-ip`, `--dir`, `--version`, `--channel`, `--tls-mode`, `--no-firewall`,
`--skip-docker-install`).

### Local test installation

```bash
sudo ./scripts/install.sh --domain localhost
```

Caddy then issues a certificate from its internal CA; accept the browser
warning or import the root certificate from the `caddy-data` volume
(`/data/caddy/pki/authorities/local/root.crt`).

## Ports

Open these ports in the host firewall **and** in your cloud provider's
security group or router (port forwarding):

| Port | Protocol | Purpose |
|---|---|---|
| 80 | TCP | Let's Encrypt HTTP-01 challenge, redirect to HTTPS |
| 443 | TCP | HTTPS, WebSocket |
| 443 | UDP | HTTP/3 (optional, recommended) |
| 3478 | TCP + UDP | STUN/TURN |
| 50000 | UDP | WebRTC media (SFU) |
| 50001-50200 | UDP | TURN relay |

```bash
# ufw (Debian/Ubuntu)
sudo ufw allow 80/tcp && sudo ufw allow 443/tcp && sudo ufw allow 443/udp
sudo ufw allow 3478 && sudo ufw allow 50000:50200/udp

# firewalld (Fedora/RHEL/openSUSE)
sudo firewall-cmd --permanent --add-port={80/tcp,443/tcp,443/udp,3478/tcp,3478/udp,50000-50200/udp}
sudo firewall-cmd --reload
```

Note: ports published by Docker (80, 443, 50000) bypass `ufw` rules because
Docker manages its own iptables chains; coturn uses the host network and is
subject to the host firewall. Behind NAT, set `HELIUM_PUBLIC_IP` to the
public address and forward all ports above to the server.

## Configuration

All settings live in `.env` (see [.env.example](.env.example) for every
option with comments). After editing it, apply changes with:

```bash
cd /opt/helium && sudo docker compose up -d
```

Most runtime settings (registration mode, MFA enforcement, upload limits,
retention, voice defaults) are managed in the admin panel after the first
start. Never change the generated secrets of a running installation unless you
know the consequences: `POSTGRES_*` passwords are stored in the database, and
`ENCRYPTION_KEY` protects TOTP secrets and encrypted uploads. **Back up `.env`
to a safe place.**

Optional components:

- **ClamAV:** `COMPOSE_PROFILES=clamav` and `HELIUM_CLAMAV_ADDR=tcp://clamav:3310`.
- **SSO (OIDC):** set `HELIUM_OIDC_*`; register the redirect URI
  `https://<domain>/api/auth/oidc/callback` at your identity provider
  (Authentik, Keycloak, Authelia, ...).
- **Overrides:** put local changes into `docker-compose.override.yml`, never
  into tracked files, so updates stay conflict free.

## Updates

Administrators see a banner in the web interface when a new release is
published on GitHub. To update:

```bash
cd /opt/helium
sudo ./scripts/update.sh            # update to the latest release
sudo ./scripts/update.sh --check    # only check (exit code 10 = update available)
sudo ./scripts/update.sh --rollback # undo the last update
```

`update.sh` creates a backup (`backups/pre-update-<timestamp>/` with database
dump, `.env` and configuration), checks out the new release, pulls base images,
rebuilds and restarts the containers, runs database migrations, checks
`/api/health` and **rolls back automatically** (code, images and database) if
the new version does not come up healthy. Finally it prunes unused images.
Use `--version vX.Y.Z` for a specific release and `--channel main` to follow the
development branch (not recommended for production).

## Backups

```bash
sudo ./scripts/backup.sh                    # database + .env + config + uploads
sudo ./scripts/backup.sh --no-uploads       # without uploaded files
sudo ./scripts/restore.sh backups/manual-20260101-033000 --with-uploads
```

Schedule daily backups:

```bash
echo "30 3 * * * root /opt/helium/scripts/backup.sh --kind scheduled --quiet" | sudo tee /etc/cron.d/helium-backup
```

Backups are stored in `/opt/helium/backups` (mode 0700). Copy them off the
server regularly, for example with `rsync` or `restic`. The `env` file inside
each backup contains all secrets: treat backups as sensitive data.

## Administration CLI

Run these from the installation directory (`/opt/helium` by default):

```bash
# Create a user (exit code 3 if the name is taken)
printf '%s\n' 'a-long-password' | docker compose exec -T server helium admin create \
  --username alice --role moderator --password-stdin

# Reset a password (signs the user out everywhere)
printf '%s\n' 'a-new-long-password' | docker compose exec -T server helium admin reset-password \
  --username alice --password-stdin

# Remove all second factors of a user who lost their devices
docker compose exec server helium admin disable-mfa --username alice

# Verify the tamper-evident audit log
docker compose exec server helium audit verify
```

## Security notes

- Enable two-factor authentication for every administrator (enforced by
  default) and consider passkeys.
- Keep registration on `invite` or `closed` unless you need open signups;
  combine `open` with admin approval.
- Run `update.sh` promptly when security releases are announced.
- Keep the host patched (`unattended-upgrades`, `dnf-automatic`, ...) and
  restrict SSH (keys only).
- Upload encryption at rest (`HELIUM_ENCRYPT_UPLOADS=true`) protects files on
  stolen disks or leaked volume backups; it does not protect against a
  compromised running server.
- Voice and video are always transport-encrypted (DTLS-SRTP). Enable E2EE per
  channel if the server operator must not be able to listen in.
- Report vulnerabilities privately, see [SECURITY.md](SECURITY.md).

## Troubleshooting

| Symptom | Check |
|---|---|
| No certificate | `docker compose logs caddy`; DNS must point to the server, ports 80/443 open; test with `HELIUM_ACME_CA=https://acme-staging-v02.api.letsencrypt.org/directory` |
| Voice connects but no audio | UDP 50000 and 3478 open? `HELIUM_PUBLIC_IP` correct? Connection HUD shows candidate type |
| Works on Wi-Fi, not on mobile data | TURN ports 3478 and 50001-50200/udp reachable? |
| Server unhealthy | `docker compose logs --tail 200 server migrate` |

## Documentation

- [Architecture and security design](docs/architecture.md)
- [REST API reference](docs/api.md)
- [Development and tests](docs/development.md)
- [Security policy](SECURITY.md)

## License

Helium is licensed under the [Apache License 2.0](LICENSE).

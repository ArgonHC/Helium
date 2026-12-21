# Installation

Helium runs with Docker Compose on a single Linux server. The installer sets
up everything, including Docker, TLS certificates and the first administrator
account. A typical installation takes about five minutes.

## Before you start

You need:

- **A Linux server** with a public IPv4 address: a VPS, a root server or a
  machine at home with port forwarding. Supported: Debian 12+, Ubuntu
  22.04+, Fedora 41+, RHEL/Rocky/AlmaLinux 9+, Arch Linux, openSUSE Leap
  15.6+ and Tumbleweed (plus most derivatives).
- **A domain name** (for example `chat.example.com`) with an `A` record that
  points to the server. Let's Encrypt needs it to issue the certificate.
- **Root access** (`sudo`).
- **Free ports**: Helium brings its own web server (Caddy), so ports 80 and
  443 must not be used by another program on the server.

| | Minimum | Recommended (500 users) |
|---|---|---|
| CPU | 1 vCPU | 2-4 vCPU |
| RAM | 1 GB | 4 GB |
| Disk | 10 GB | 20 GB + uploads |
| Network | 20 Mbit/s | 100 Mbit/s or more |

Voice needs little bandwidth because Helium forwards only the loudest
speakers: a channel with 50 people at 64 kbit/s uses about 12 Mbit/s
upstream. Cameras and screen sharing need much more, about 1-2.5 Mbit/s per
viewer and stream.

### Ports

Open these ports in the host firewall **and** in your cloud provider's
security group or your router (port forwarding):

| Port | Protocol | Purpose |
|---|---|---|
| 80 | TCP | Let's Encrypt HTTP-01 challenge, redirect to HTTPS |
| 443 | TCP | HTTPS and WebSocket |
| 443 | UDP | HTTP/3 (optional, recommended) |
| 3478 | TCP + UDP | STUN/TURN |
| 50000 | UDP | WebRTC media (voice and video) |
| 50001-50200 | UDP | TURN relay for clients behind strict firewalls |

The installer can open them in `ufw` or `firewalld` for you. Cloud firewalls
(AWS security groups, Hetzner Cloud firewall, ...) and routers always have
to be configured by hand.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/ArgonHC/Helium/main/scripts/install.sh -o install.sh
less install.sh          # review the script before running it as root
sudo bash install.sh
```

The installer asks for:

1. the **domain** of the server,
2. the **e-mail address** for the Let's Encrypt account (expiry notices),
3. the **public IP address** (detected automatically, confirm it),
4. the **registration mode**: `invite` (default, only people with an invite
   link can register), `open` or `closed`,
5. the **first administrator**: user name, optional e-mail and password.

Then it

- installs Docker Engine and the Compose plugin from the official Docker
  repositories if they are missing,
- downloads the latest release to `/opt/helium`,
- writes `/opt/helium/.env` (mode 0600) with freshly generated secrets,
- checks DNS and whether the ports are free, and offers to open the firewall,
- pulls the prebuilt images for your architecture (amd64 or arm64), or builds
  them from source when they are not available,
- starts all services, waits until they are healthy and creates the
  administrator account.

Open `https://<your domain>` and sign in. Administrators must set up a
second factor on their first sign-in (an authenticator app or a passkey);
keep the recovery codes in a safe place. Continue with
[First steps](First-Steps).

> [!IMPORTANT]
> Back up `/opt/helium/.env` right away and keep it somewhere safe. It holds
> the encryption key for two-factor secrets and encrypted files. Without it,
> a database backup cannot be fully restored.

## Unattended installation

For automation, pass all values as options:

```bash
printf '%s' 'a-long-admin-password' > /root/helium-admin.pw
sudo bash install.sh --unattended \
  --domain chat.example.com --email admin@example.com \
  --admin-user admin --admin-email admin@example.com \
  --admin-password-file /root/helium-admin.pw \
  --registration invite --configure-firewall
```

Without a password file (or `HELIUM_ADMIN_PASSWORD` in the environment), a
random password is generated and printed once.

| Option | Meaning |
|---|---|
| `--domain NAME` | Public domain, or `localhost` / a LAN IP for testing |
| `--email ADDRESS` | Let's Encrypt account e-mail |
| `--public-ip IP` | Public IPv4 address used for media and TURN |
| `--admin-user NAME` | User name of the first administrator |
| `--admin-email ADDRESS` | E-mail of the first administrator (optional) |
| `--admin-password-file FILE` | Read the administrator password from a file |
| `--registration MODE` | `closed`, `invite` (default) or `open` |
| `--dir PATH` | Installation directory (default `/opt/helium`) |
| `--version vX.Y.Z` | Install a specific release (default: the latest) |
| `--channel stable\|main` | Follow releases (default) or the development branch |
| `--configure-firewall` | Open the ports in `ufw` or `firewalld` without asking |
| `--no-firewall` | Never touch the host firewall |
| `--skip-docker-install` | Fail instead of installing Docker |
| `--tls-mode auto\|acme\|internal` | Certificate source (see below) |
| `-y`, `--unattended` | Do not ask; missing values are generated or defaulted |

## Test installation on a LAN or laptop

```bash
git clone https://github.com/ArgonHC/Helium.git && cd Helium
sudo ./scripts/install.sh --domain localhost
```

With `localhost` or a private IP address, Helium creates a self-signed
certificate. Accept the browser warning, or download the certificate under
**Administration › Domain & certificate** and trust it on your devices (see
[Domain and HTTPS](Domain-and-HTTPS#trusting-a-self-signed-certificate)).

`--tls-mode` chooses the certificate source explicitly: `auto` (Let's Encrypt
for public domains, self-signed for `localhost`, IP addresses and private
names), `acme` (always Let's Encrypt) or `internal` (always self-signed).
You can switch to another certificate or domain later in the admin panel.

> [!NOTE]
> The [mobile and desktop apps](Mobile-and-Desktop-Apps) need a certificate
> from a public CA such as Let's Encrypt. Use the browser for test
> installations with a self-signed certificate (the Windows, macOS and iOS
> apps also work once the certificate is trusted on the device).

## What is installed where

| Path or name | Contents |
|---|---|
| `/opt/helium` | Checkout of the release, `docker-compose.yml`, `Caddyfile`, scripts |
| `/opt/helium/.env` | Configuration and secrets (see [Configuration](Configuration)) |
| `/opt/helium/backups` | Backups of `backup.sh`, `update.sh` and the server (mode 0700) |
| Docker volumes | Database, Redis, uploads and Caddy's certificates |

The stack consists of these containers:

| Service | Role |
|---|---|
| `caddy` | Web server: TLS certificates, serves the web app, proxies API and WebSocket |
| `server` | The Helium server: API, real-time signaling, voice and video (SFU) |
| `migrate` | Applies database migrations, then exits |
| `postgres` | PostgreSQL database |
| `redis` | Rate limits and short-lived caches |
| `coturn` | TURN relay for clients behind strict firewalls |
| `clamav` | Optional virus scanner for uploads |

## Running the installer again

Running `install.sh` on an existing installation is safe: it keeps the
existing `.env` when you confirm it (recommended), leaves an existing
administrator unchanged and only restarts the stack. To move to a newer
version, use the [update script](Updates) instead.

## Next steps

- [First steps](First-Steps) after the installation
- [Configuration](Configuration) of `.env` and the server settings
- [Troubleshooting](Troubleshooting) if something does not work

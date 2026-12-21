# Operations guide

This guide covers running a Helium server after the
[installation](../README.md#quick-start): configuration, firewall setup,
backups, the administration CLI and troubleshooting. Step-by-step guides for
administrators and members are in the [wiki](https://github.com/ArgonHC/Helium/wiki).

- [Configuration](#configuration)
- [Firewall](#firewall)
- [Updates](#updates)
- [Backups and restore](#backups-and-restore)
- [Administration CLI](#administration-cli)
- [Security checklist](#security-checklist)
- [Troubleshooting](#troubleshooting)

## Configuration

All settings live in `.env` (see [.env.example](../.env.example) for every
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

## Firewall

The ports are listed in the [README](../README.md#ports). Open them in the
host firewall **and** in your cloud provider's security group or router (port
forwarding). The installer offers to do this for `ufw` and `firewalld`:

```bash
# ufw (Debian/Ubuntu)
sudo ufw allow 80/tcp && sudo ufw allow 443/tcp && sudo ufw allow 443/udp
sudo ufw allow 3478 && sudo ufw allow 50000:50200/udp

# firewalld (Fedora/RHEL/openSUSE)
sudo firewall-cmd --permanent --add-port={80/tcp,443/tcp,443/udp,3478/tcp,3478/udp,50000-50200/udp}
sudo firewall-cmd --reload
```

Ports published by Docker (80, 443, 50000) bypass `ufw` rules because Docker
manages its own iptables chains; coturn uses the host network and is subject
to the host firewall. Behind NAT, set `HELIUM_PUBLIC_IP` to the public address
and forward all ports to the server.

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
dump, `.env` and configuration), checks out the new release, pulls the images,
restarts the containers, runs database migrations, checks `/api/health` and
**rolls back automatically** (code, images and database) if the new version
does not come up healthy. Finally it removes images that are no longer needed
(it keeps the previous version for `--rollback`).
Use `--version vX.Y.Z` for a specific release and `--channel main` to follow the
development branch (not recommended for production).

### Images

Every release publishes multi-architecture images (amd64 and arm64) to the
GitHub Container Registry:

- `ghcr.io/argonhc/helium-server:<version>`
- `ghcr.io/argonhc/helium-caddy:<version>` (Caddy with the web app)

`install.sh` and `update.sh` use them for releases, which avoids building on
the server. They check that the image was built from the release commit and
build from source instead when the images are missing or do not match. The
images in use are recorded in `.env` (`HELIUM_SERVER_IMAGE`,
`HELIUM_CADDY_IMAGE`, `HELIUM_PULL_POLICY`), so `docker compose up -d` keeps
running the same version. Set `HELIUM_IMAGES=build` to always build from
source; the `main` channel always builds.

## Backups and restore

```bash
sudo ./scripts/backup.sh                    # database + .env + config + uploads
sudo ./scripts/backup.sh --no-uploads       # without uploaded files
sudo ./scripts/restore.sh backups/manual-20260101-033000 --with-uploads
```

Backups are stored in `/opt/helium/backups` (mode 0700). The `env` file
inside each script backup contains all secrets: treat backups as sensitive
data. The admin dashboard lists backups, creates new ones and offers signed
downloads; restoring always uses `restore.sh`.

### Automatic backups and off-site copies

In **Administration → Backups → Automatic backups** the server backs up the
database on a schedule (for example every 24 hours from 03:00 server time),
keeps the newest backups and copies each one off the server:

- **S3-compatible storage** (AWS S3, Cloudflare R2, Backblaze B2, Wasabi,
  MinIO, ...): endpoint URL, region, bucket, optional folder prefix and an
  access key that may write, list and delete objects in that bucket. Enable
  path-style addressing for MinIO.
- **WebDAV** (Nextcloud, ownCloud, Synology, Hetzner Storage Box, ...): the
  URL of the target folder, for example
  `https://cloud.example.com/remote.php/dav/files/<user>/helium/`, with an
  app password.

"Test connection" writes and deletes a small file. Each backup is uploaded
as `<backup name>.tar`; the oldest copies beyond the configured number are
deleted. These backups contain the database only, not uploads or `.env`, so
keep a copy of `.env` in a safe place. Use a private bucket or folder: the
dump contains all messages and account data.

To restore an off-site copy, download the `.tar` file to the server and run:

```bash
cd /opt/helium && sudo tar -xf scheduled-20261218-030000.tar -C backups/
sudo ./scripts/restore.sh backups/scheduled-20261218-030000
```

Full backups with uploads and configuration still come from the script,
for example with cron:

```bash
echo "30 3 * * * root /opt/helium/scripts/backup.sh --kind scheduled --quiet" | sudo tee /etc/cron.d/helium-backup
```

## Monitoring

**Administration → Overview** shows a status list (database, Redis, disk
space, backups, updates, metrics endpoint) and live load figures. For
external monitoring:

- `GET https://<domain>/api/health` answers `200` when the database and
  Redis are reachable and `503` otherwise (for uptime checks).
- `GET https://<domain>/metrics` serves Prometheus metrics once
  `HELIUM_METRICS_TOKEN` is set in `.env` (at least 24 characters, for
  example `openssl rand -hex 32`, then `docker compose up -d`). Without the
  token the endpoint does not exist.

```yaml
# prometheus.yml
scrape_configs:
  - job_name: helium
    scheme: https
    metrics_path: /metrics
    authorization:
      credentials: <HELIUM_METRICS_TOKEN>
    static_configs:
      - targets: ["chat.example.com"]
```

Useful alerts: `helium_disk_free_bytes / helium_disk_size_bytes < 0.1`,
`time() - helium_backup_last_success_timestamp_seconds > 2 * 86400`,
`helium_backup_schedule_failing == 1` and `helium_update_available == 1`.
The full list of metrics is in [api.md](api.md#metrics).

## Connecting Helium servers (federation)

Several Helium servers can trust each other, so members of one server sign
in on another with their existing account (like a trust between directory
domains). Both servers need a public HTTPS address (`HELIUM_DOMAIN`) and
must reach each other on port 443.

1. On server A, open **Administration → Federation**. The card *This
   server* shows its address and fingerprint.
2. Click **Connect a server**, enter the address of server B and click
   **Check**. Compare the fingerprint shown with the one on B's Federation
   page (by phone or chat with B's administrator). Connect only if they
   match.
3. Choose whether B's users may sign in on A (*Users of B may sign in
   here*), which role their accounts get (never one with the Administrator
   permission) and whether new accounts need approval.
4. B's administrator does the same with A's address. The connection becomes
   active as soon as both servers added each other.

When only one server allows the other's users, the trust is one-way; when
both do, it is two-way. Trust is not transitive: users who signed in from
another server cannot use their account here to sign in on a third server.

Users then find a button *Sign in with B* on A's login page. They sign in on
B (with B's password, passkey, SSO and second factor), agree once, and
return to A with an account of their own there, marked with B's name. A
second factor confirmed on B counts on A as well. The dashboard of both
servers lists the connected servers with the number of users online.

The servers exchange their state every minute. When B disables, bans or
deletes a user, or turns them into a guest, A signs that user out within a
minute. Turning off the trust or removing the connection signs out all
users of the other server immediately; their accounts stay and work again
when the trust is restored. Users of other servers have no password here:
reset passwords and second factors on their home server.

The signing key is derived from `ENCRYPTION_KEY`. If you change that key,
connected servers refuse the new signatures until their administrators
click **Fetch the identity again** next to your server and confirm the new
fingerprint.

## Recordings (Podcaster app)

The Podcaster app records voice channels on the server. Install it under
**Administration → Apps**; finished recordings are listed under
**Administration → Recordings** for roles with *Manage recordings*.

- Storage: running recordings are written to `recordings/` in the uploads
  volume, finished ones are stored as files there as well (encrypted when
  upload encryption is on). Plan for about 30 MB per hour and speaker at the
  default voice bitrate of 64 kbit/s (silence takes almost no space) plus
  the MP3: 43 MB per hour (mono) or 72 MB per hour (stereo channels). While
  a recording is processed it needs about twice its final size for a short
  time.
- Retention: finished recordings are deleted after 30 days by default
  (setting *Keep recordings*, 0 keeps them). `backup.sh` includes them with
  the uploads; `--no-uploads` leaves them out, and the server's automatic
  backups never contain them.
- The prebuilt images include `opusdec` (opus-tools) and `lame` for the
  MP3 mix. Without them a recording only offers the ZIP with one Ogg Opus
  file per speaker.
- After a restart or crash the server finishes interrupted recordings from
  what was written up to then (shown as *Ended by a server restart*).
- Everyone in a recorded channel sees a red REC sign and hears a start tone,
  and channels with end-to-end encryption cannot be recorded. Recording
  conversations may still need the consent of the people involved in your
  country: tell your members when and why you record.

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

## Security checklist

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
- Report vulnerabilities privately, see [SECURITY.md](../SECURITY.md).

## Troubleshooting

| Symptom | Check |
|---|---|
| No certificate | `docker compose logs caddy`; DNS must point to the server, ports 80/443 open; test with `HELIUM_ACME_CA=https://acme-staging-v02.api.letsencrypt.org/directory` |
| Voice connects but no audio | UDP 50000 and 3478 open? `HELIUM_PUBLIC_IP` correct? The connection HUD shows the candidate type |
| Works on Wi-Fi, not on mobile data | TURN ports 3478 and 50001-50200/udp reachable? |
| Server unhealthy | `docker compose logs --tail 200 server migrate` |
| Connected server "Not reachable" | Does `curl https://<other>/api/federation/info` on the host answer with JSON? Both servers must reach each other on port 443 and run a Helium version with federation. |

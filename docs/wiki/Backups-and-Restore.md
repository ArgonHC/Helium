# Backups and restore

Helium has three ways to back up, which complement each other:

| | Contents | Where |
|---|---|---|
| **Automatic backups** in the admin panel | Database | On the server, plus an optional off-site copy (S3 or WebDAV) |
| **Manual backups** in the admin panel | Database | On the server, downloadable |
| **`scripts/backup.sh`** | Database, `.env`, configuration and (optionally) uploads | On the server |

`update.sh` also creates a backup before every update.

> [!IMPORTANT]
> Keep a copy of `/opt/helium/.env` somewhere safe, away from the server. It
> contains `ENCRYPTION_KEY`, without which two-factor secrets, stored
> credentials and encrypted files cannot be read after a restore. The
> automatic backups do not include it.

## Automatic backups with off-site copies

**Administration › Backups › Automatic backups** (needs *Manage backups*):

| Setting | Meaning |
|---|---|
| Create backups automatically | Turns the schedule on |
| Interval | Every hour up to every few days |
| Starting at | Hour of the first run, in server time (`TZ` in `.env`) |
| Backups kept on the server | Older automatic backups are deleted |
| Off-site copy | None, S3-compatible storage or WebDAV |
| Copies kept off-site | 0 keeps all copies |

**Test connection** writes and deletes a small file; **Run now** starts a
backup immediately. The page shows the next run, the last backup and the last
off-site copy, with the error if one failed. The admin status and the
[metrics](Monitoring) warn about failures.

### S3-compatible storage

AWS S3, Cloudflare R2, Backblaze B2, Wasabi, MinIO and others:

| Field | Example |
|---|---|
| Endpoint URL | `https://s3.eu-central-1.amazonaws.com`, `https://<account>.r2.cloudflarestorage.com` |
| Region | `eu-central-1` (R2: `auto`) |
| Bucket | `helium-backups` |
| Folder (prefix) | `chat.example.com/` (optional) |
| Access key, Secret key | A key that may write, list and delete objects in this bucket |
| Path-style addressing | On for MinIO and some self-hosted services |

### WebDAV

Nextcloud, ownCloud, Synology, Hetzner Storage Box and others: enter the URL
of the target folder, for example
`https://cloud.example.com/remote.php/dav/files/<user>/helium/`, a user name
and an app password.

Secrets are stored encrypted and never shown again. Use a **private** bucket
or folder: the dump contains all messages and account data.

## Manual backups in the admin panel

**Administration › Backups › Create backup** creates a database backup on the
server. The list shows all backups (manual, scheduled, before update, and
those of `backup.sh`) with version, contents and size. **Download** offers the
database dump through a signed link, **Delete** removes a backup.

## Full backups with the script

```bash
cd /opt/helium
sudo ./scripts/backup.sh                 # database + .env + config + uploads
sudo ./scripts/backup.sh --no-uploads    # without uploaded files
```

| Option | Meaning |
|---|---|
| `--kind manual\|scheduled\|pre-update` | Kind of the backup (default `manual`) |
| `--no-uploads` | Leave out the uploads volume (files, avatars, recordings) |
| `--keep N` | Keep the newest N backups of this kind (default `HELIUM_BACKUP_KEEP`, 10) |
| `--quiet` | Only print the path of the backup |

Backups land in `/opt/helium/backups/<kind>-<timestamp>/` (mode 0700). The
`env` file in each script backup contains all secrets: treat backups as
sensitive data.

Daily full backups with cron:

```bash
echo "30 3 * * * root /opt/helium/scripts/backup.sh --kind scheduled --quiet" | sudo tee /etc/cron.d/helium-backup
```

Each tool deletes only its own old backups.

## Restore

```bash
cd /opt/helium
sudo ./scripts/restore.sh backups/manual-20261218-033000
sudo ./scripts/restore.sh backups/manual-20261218-033000 --with-uploads --with-env
```

| Option | Meaning |
|---|---|
| `--with-uploads` | Also restore the uploads volume |
| `--with-env` | Also restore `.env` from the backup |
| `-y` | Do not ask for confirmation |

The server is stopped during the restore. A safety backup of the current
state is created first.

### Restoring an off-site copy

Download the `.tar` file to the server, unpack it into the backups folder and
restore it:

```bash
cd /opt/helium
sudo tar -xf scheduled-20261218-030000.tar -C backups/
sudo ./scripts/restore.sh backups/scheduled-20261218-030000
```

### Moving to a new server

The database passwords in `.env` are set when the database is created, so
the new server has to start with the **old `.env`**:

1. On the old server, create a full backup: `sudo ./scripts/backup.sh`.
2. On the new server, check out the same Helium version and put the old
   `.env` in place before the first start:

   ```bash
   sudo git clone --branch vX.Y.Z https://github.com/ArgonHC/Helium.git /opt/helium
   sudo install -m 0600 /path/to/old/.env /opt/helium/.env
   sudo nano /opt/helium/.env        # update HELIUM_PUBLIC_IP if it changed
   sudo /opt/helium/scripts/install.sh
   ```

   Keep the existing configuration when the installer asks.
3. Copy the backup folder to `/opt/helium/backups/` on the new server and
   restore it: `sudo ./scripts/restore.sh backups/<name> --with-uploads`.
4. Point the DNS record to the new server.

Keeping `.env` also keeps the encryption key, so two-factor secrets,
encrypted files and the [federation](Federation) identity keep working.

# Command-line reference

Run all commands in the installation directory (`/opt/helium` by default)
with `sudo`.

## Scripts

| Script | Purpose | Details |
|---|---|---|
| `scripts/install.sh` | Install Helium, or restart an existing installation | [Installation](Installation#unattended-installation) |
| `scripts/update.sh` | Update with backup and automatic rollback | [Updates](Updates#options) |
| `scripts/backup.sh` | Back up database, `.env`, configuration and uploads | [Backups and restore](Backups-and-Restore#full-backups-with-the-script) |
| `scripts/restore.sh` | Restore a backup | [Backups and restore](Backups-and-Restore#restore) |

Every script explains its options with `--help`.

## The `helium` command

The server binary has an administration CLI. Run it inside the `server`
container:

```bash
# Create a user (exit code 3 if the name is taken)
printf '%s\n' 'a-long-password' | sudo docker compose exec -T server \
  helium admin create --username alice --role moderator --password-stdin

# Set a new password (signs the user out everywhere)
printf '%s\n' 'a-new-long-password' | sudo docker compose exec -T server \
  helium admin reset-password --username alice --password-stdin

# Remove all second factors of a user who lost their devices
sudo docker compose exec server helium admin disable-mfa --username alice

# Verify the tamper-evident audit log
sudo docker compose exec server helium audit verify

# Version information
sudo docker compose exec server helium version
```

| Command | Meaning |
|---|---|
| `helium admin create --username U [--email E] [--display-name N] [--role R] --password-stdin` | Create a user. `--role` takes a role name or `administrator`, `moderator`, `user`, `guest` |
| `helium admin reset-password --username U --password-stdin` | Set a new password and end all sessions |
| `helium admin disable-mfa --username U` | Remove authenticator app, recovery codes and passkeys |
| `helium audit verify` | Check the hash chain of the audit log |
| `helium domain` | Print the domain in use (`HELIUM_DOMAIN` or the one set in the admin panel) |
| `helium domain reset` | Forget the domain set in the admin panel; after `docker compose restart server` Helium uses `HELIUM_DOMAIN` again (see [Domain and HTTPS](Domain-and-HTTPS#if-the-new-domain-does-not-work)) |
| `helium migrate up` / `down N` / `version` | Database migrations (the `migrate` service runs them on every start) |
| `helium healthcheck` | Exit code 0 when the local server is healthy (used by Docker) |
| `helium version` | Version, commit and build date |

Passwords are read from standard input so they do not end up in the shell
history or the process list.

### Locked out?

If the only administrator lost the password and second factor:

```bash
printf '%s\n' 'a-new-long-password' | sudo docker compose exec -T server \
  helium admin reset-password --username admin --password-stdin
sudo docker compose exec server helium admin disable-mfa --username admin
```

Then sign in and set up a second factor again.

## Docker Compose

| Command | Purpose |
|---|---|
| `docker compose ps` | State and health of all services |
| `docker compose logs --tail 200 server` | Recent server log (also `caddy`, `migrate`, `postgres`, `coturn`) |
| `docker compose logs -f` | Follow all logs |
| `docker compose up -d` | Start, or apply changes in `.env` |
| `docker compose restart server` | Restart only the Helium server |
| `docker compose down` | Stop everything (data stays in the volumes) |

Never run `docker compose down -v`: it deletes the volumes with the database
and all uploads.

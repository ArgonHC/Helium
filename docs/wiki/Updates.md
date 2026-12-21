# Updates

## How you learn about updates

Helium asks GitHub for new releases (every 6 hours by default). When one is
available, administrators see a banner in the web interface, and
**Administration › Updates** shows the installed and the latest version, the
release notes and the command to install it. **Check now** checks right
away.

Read the release notes before updating: the **Upgrade notes** section names
database migrations, new settings and anything you have to check.

## Updating

On the server:

```bash
cd /opt/helium && sudo ./scripts/update.sh
```

The script

1. backs up the database, `.env` and configuration
   (`backups/pre-update-<timestamp>/`),
2. checks out the new release,
3. pulls the prebuilt images (or builds them when they are not available),
4. restarts the containers; database migrations run automatically,
5. checks `/api/health`,
6. **rolls back automatically** (code, images and database) if the new
   version does not come up healthy,
7. removes images that are no longer needed, keeping the previous version for
   a manual rollback.

Members are disconnected briefly during the restart; the web app reconnects
by itself and asks to reload when a new version of the interface is ready.

### Options

| Command | Effect |
|---|---|
| `update.sh --check` | Only check; exit code 0 = up to date, 10 = update available |
| `update.sh --version vX.Y.Z` | Update to a specific release (with `--force` also downgrade) |
| `update.sh --channel main` | Follow the development branch (not for production; always builds from source) |
| `update.sh --with-uploads` | Include uploaded files in the pre-update backup |
| `update.sh --rollback` | Restore the state before the last update (code, images and database) |
| `update.sh --force` | Re-deploy even if up to date, allow local changes and downgrades |
| `update.sh -y` | Do not ask for confirmation |

### Automating checks

`update.sh --check` is made for scripts and monitoring, for example a daily
cron job that sends you a mail when the exit code is 10. The admin status and
the Prometheus metric `helium_update_available` show the same information
(see [Monitoring](Monitoring)).

## Images

Every release publishes multi-architecture images (amd64 and arm64) to the
GitHub Container Registry:

- `ghcr.io/argonhc/helium-server:<version>`
- `ghcr.io/argonhc/helium-caddy:<version>` (Caddy with the web app)

`install.sh` and `update.sh` use them and check that they were built from the
release commit; otherwise they build from source. Set `HELIUM_IMAGES=build`
in `.env` to always build on your server.

## Versions and support

Helium uses [semantic versioning](https://semver.org). Until 1.0, minor
versions (0.x.0) can contain breaking changes, which the release notes
explain. Security fixes are provided for the latest release only, so keep
your server up to date. See the [Release history](Release-History).

## The apps

The [mobile and desktop apps](Mobile-and-Desktop-Apps) load the web app from
your server, so they show new features as soon as the server is updated.
Install new app versions only when the release notes say so.

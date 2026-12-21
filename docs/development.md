# Development and tests

This guide runs the Go server and the web app directly on a workstation,
without the Docker Compose stack. Production deployments use
`scripts/install.sh` (see the [README](../README.md#quick-start)).

## Requirements

- Go 1.26 or newer (`server/go.mod`)
- Node.js 22.12 or newer (CI uses Node.js 24)
- PostgreSQL 18 (the schema uses the built-in `uuidv7()`) and Redis 7 or newer
- OpenSSL (for a local TLS certificate)
- Optional: `opusdec` (opus-tools) and `lame` for the MP3 mix of Podcaster
  recordings (`apt install opus-tools lame`, `brew install opus-tools lame`);
  without them recordings only get the per-speaker ZIP

PostgreSQL and Redis can run in containers:

```bash
docker run -d --name helium-pg -p 5432:5432 \
  -e POSTGRES_DB=helium -e POSTGRES_USER=helium -e POSTGRES_PASSWORD=dev-owner-password \
  postgres:18-alpine
docker run -d --name helium-redis -p 6379:6379 redis:8-alpine
```

## Database

Create the least-privileged runtime role, then apply the migrations as the
schema owner:

```bash
PGHOST=localhost PGPASSWORD=dev-owner-password POSTGRES_USER=helium POSTGRES_DB=helium \
  POSTGRES_APP_PASSWORD=dev-app-password sh deploy/postgres/initdb/10-helium-app-role.sh

cd server
go build -o ../bin/helium ./cmd/helium
HELIUM_DATABASE_URL='postgres://helium:dev-owner-password@localhost:5432/helium?sslmode=disable' \
  ../bin/helium migrate up
```

A fresh database contains the system roles, default settings and two
channels (`general` and `Lounge`).

## Server

The browser talks to the server through the Vite development server, which
terminates TLS and proxies `/api` and `/ws`. The server compares the `Origin`
of cookie requests and WebSocket upgrades with `HELIUM_PUBLIC_URL`, so set it
to the address you open in the browser.

```bash
export HELIUM_DATABASE_URL='postgres://helium_app:dev-app-password@localhost:5432/helium?sslmode=disable'
export HELIUM_REDIS_URL='redis://localhost:6379/0'
export HELIUM_DOMAIN=localhost
export HELIUM_PUBLIC_URL=https://localhost:5173
export HELIUM_PUBLIC_IP=127.0.0.1
export HELIUM_HTTP_ADDR=127.0.0.1:8080
export HELIUM_JWT_SECRET="$(openssl rand -base64 48)"
export HELIUM_TURN_SECRET="$(openssl rand -base64 32)"
export HELIUM_ENCRYPTION_KEY="$(openssl rand -base64 32)"
export HELIUM_DATA_DIR="$PWD/.dev/data" HELIUM_BACKUP_DIR="$PWD/.dev/backups"
export HELIUM_REGISTRATION_MODE=open HELIUM_UPDATE_CHECK_ENABLED=false HELIUM_TRUSTED_PROXIES=none

printf '%s\n' 'a-long-dev-password' | ./bin/helium admin create --username admin --role Administrator --password-stdin
./bin/helium serve
```

The secrets above change on every start, which signs everybody out; keep
them in a local, untracked file if that is inconvenient. The server also
listens on `127.0.0.1:8081` for Caddy's certificate requests
(`HELIUM_INTERNAL_ADDR`, `off` disables it); with `localhost` it only creates
a self-signed certificate and never contacts Let's Encrypt. To try Let's
Encrypt issuance locally, run [Pebble](https://github.com/letsencrypt/pebble)
with Caddy and set `HELIUM_ACME_CA` to its directory URL,
`HELIUM_PROXY_HTTP_ADDR` to Caddy's HTTP address and `SSL_CERT_FILE` to a
bundle that contains Pebble's certificates. Voice uses UDP port
50000 (`HELIUM_SFU_UDP_PORT`) on `HELIUM_PUBLIC_IP`.

## Web app

```bash
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 \
  -subj /CN=localhost -addext "subjectAltName=DNS:localhost,IP:127.0.0.1" \
  -keyout .dev/key.pem -out .dev/cert.pem

cd web
npm ci
HELIUM_DEV_TLS_CERT=../.dev/cert.pem HELIUM_DEV_TLS_KEY=../.dev/key.pem npm run dev
```

Open <https://localhost:5173> and accept the self-signed certificate.
`HELIUM_DEV_BACKEND` points the proxy to another server address (default
`http://127.0.0.1:8080`).

| Variable | Used by | Meaning |
|---|---|---|
| `HELIUM_DEV_BACKEND` | dev, preview | Go server the proxy forwards `/api` and `/ws` to |
| `HELIUM_DEV_TLS_CERT`, `HELIUM_DEV_TLS_KEY` | dev, preview | PEM files; enable HTTPS |
| `HELIUM_PREVIEW_HOST` | preview | `host:port` substituted for `{host}` in the Caddyfile CSP (default `localhost:4173`) |
| `HELIUM_VERSION`, `HELIUM_COMMIT` | build | Version shown in the app and written to `/version.json` |

`npm run preview` serves the production build. With TLS enabled it sends the
`Content-Security-Policy` and `Permissions-Policy` headers of the
`Caddyfile`, so problems with the production policy show up locally.

## Checks

```bash
# Web app
cd web
npm run lint        # ESLint, no warnings allowed
npm run typecheck   # TypeScript (app, workers, Node tooling)
npm test            # Vitest unit tests
npm run build       # production build with service worker

# Server
cd server
gofmt -l . && go vet ./...
HELIUM_TEST_DATABASE_URL='postgres://helium:dev-owner-password@localhost:5432/helium_test?sslmode=disable' \
HELIUM_TEST_APP_DATABASE_URL='postgres://helium_app:dev-app-password@localhost:5432/helium_test?sslmode=disable' \
HELIUM_TEST_REDIS_URL='redis://localhost:6379/9' \
  go test -race ./...
```

The server integration tests reset the test database (all migrations down
and up) and flush the given Redis database, so never point them at real data.

## End-to-end tests

`web/e2e` drives Chromium against a running server: language switch, sign-in
errors, TOTP enrollment and sign-in, real-time chat with typing indicators,
and a voice channel with two participants. The voice test checks that the
other participant is shown as speaking, that decoded audio reaches the
output, and that muting silences it. Chromium uses a synthetic voice signal
as fake microphone (written by `e2e/global-setup.ts`), and all pages run
under the production Content Security Policy.

The suite expects:

- the server from above with `HELIUM_PUBLIC_URL=https://localhost:4173`,
- an administrator `admin` **without** a second factor (the suite enrolls
  TOTP) and a regular user `bob`, both with the password in
  `HELIUM_E2E_PASSWORD` (default `Correct-Horse-Battery-9`; the names can be
  changed with `HELIUM_E2E_ADMIN` and `HELIUM_E2E_MEMBER`),
- `HELIUM_DEV_BACKEND`, `HELIUM_DEV_TLS_CERT` and `HELIUM_DEV_TLS_KEY` for the
  preview server, which Playwright starts on port 4173.

```bash
cd web
npx playwright install chromium   # once
npm run build
npm run e2e
```

Before running the suite again, remove the administrator's second factor
(`helium admin disable-mfa --username admin`). Repeated runs within a few
minutes can hit the sign-in rate limits; flush the server's Redis database to
reset them. `HELIUM_E2E_BASE_URL` runs the suite against an already running
deployment instead of the preview server, and `HELIUM_E2E_CHROMIUM` selects
a Chromium binary.

The `End-to-end tests` CI job performs all of these steps with PostgreSQL 18
and Redis service containers and uploads the Playwright report when it fails.

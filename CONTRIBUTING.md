# Contributing to Helium

Thanks for helping to improve Helium! This guide explains how to propose
changes. For security problems, follow the [security policy](SECURITY.md)
instead of opening an issue.

## Ways to contribute

- **Report bugs** with the bug report form; include the version and steps to
  reproduce.
- **Suggest features** with the feature request form. Describe the problem
  first, then the solution you have in mind.
- **Improve translations.** The web app ships English and German
  (`web/src/i18n`); corrections and new languages are welcome.
- **Improve the documentation.** The [wiki](https://github.com/ArgonHC/Helium/wiki)
  is generated from `docs/wiki`: edit the page there and open a pull request.
  Changes made directly in the wiki are overwritten by the next publish.
- **Send pull requests** for open issues. For larger changes, open an issue
  first so that we can agree on the approach.

## Development setup

[docs/development.md](docs/development.md) explains how to run PostgreSQL,
Redis, the Go server and the web app locally, and how to run every test suite.
The [architecture document](docs/architecture.md) describes the design and the
[API reference](docs/api.md) the REST endpoints and the WebSocket protocol.

| Directory | Contents |
|---|---|
| `server/` | Go server: API, signaling, SFU, CLI (`cmd/helium`, `internal/`, `migrations/`) |
| `web/` | React + TypeScript web app and PWA |
| `clients/` | Android and iOS app (Capacitor), Windows and macOS app (Tauri), Linux app (Electron, Flatpak) |
| `deploy/`, `docker-compose.yml`, `Caddyfile` | Container images and deployment configuration |
| `scripts/` | Installer, updater, backup and restore scripts |
| `docs/` | Architecture, API, operations, development guide, brand assets |
| `docs/wiki/` | Source of the [GitHub wiki](https://github.com/ArgonHC/Helium/wiki) |

## Guidelines

- Code, comments, documentation, commit messages and API names are in
  English. Every user-facing string exists in English and German; the type
  checker and `i18n.test.ts` keep both files in sync.
- Keep changes focused: one topic per pull request.
- Ship complete work: no placeholders, commented-out code or `TODO` markers.
- Add or update tests for behaviour you change. Database changes need a new
  migration in `server/migrations` (never edit a released one).
- Update the documentation with the change: `docs/` for the technical
  reference, `docs/wiki/` for user and administrator guides.
- Security matters most: validate input on the server, keep the strict
  Content Security Policy working, and never log secrets or tokens.

## Checks

Run the checks of the parts you touched before you open a pull request; CI
runs all of them.

```bash
# Go server
cd server
gofmt -l .            # must print nothing
go vet ./...
go test -race ./...

# Web app
cd web
npm run lint
npm run typecheck
npm test
npm run build

# Shell scripts
shellcheck -x -P SCRIPTDIR scripts/*.sh scripts/lib/*.sh
```

## Pull requests

1. Fork the repository and create a branch from `main`.
2. Make your change, with tests and documentation.
3. Open a pull request and fill in the template. Screenshots help for UI
   changes.
4. A maintainer reviews it; please keep the discussion in the pull request.

By contributing, you agree that your contributions are licensed under the
[Apache License 2.0](LICENSE).

## Code of conduct

Everyone taking part in this project is expected to follow the
[code of conduct](CODE_OF_CONDUCT.md).

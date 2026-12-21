# Contributing

Helium welcomes bug reports, ideas, translations and pull requests. The
[contributing guide](https://github.com/ArgonHC/Helium/blob/main/CONTRIBUTING.md)
has the details; this page is a short overview.

## Reporting bugs and ideas

Use the [issue forms](https://github.com/ArgonHC/Helium/issues/new/choose):

- **Bug report**: include the Helium version (**Administration ›
  Overview**), the browser or app, the steps to reproduce and relevant log
  lines without secrets.
- **Feature request**: describe the problem first, then the solution you
  have in mind.

Security problems go to the private
[vulnerability report](https://github.com/ArgonHC/Helium/security/advisories/new),
never into a public issue.

## Translations

The interface exists in English and German (`web/src/i18n/en.ts` and
`de.ts`). Corrections and new languages are welcome. The type checker and a
unit test make sure every language has every text.

## Code

| Directory | Contents |
|---|---|
| `server/` | Go server: API, signaling, SFU, CLI, migrations |
| `web/` | React and TypeScript web app |
| `clients/` | Android, iOS and desktop apps |
| `deploy/`, `docker-compose.yml`, `Caddyfile` | Container images and deployment |
| `scripts/` | Installer, updater, backup and restore |
| `docs/` | Architecture, API, operations, development guide, brand assets and this wiki |

[`docs/development.md`](https://github.com/ArgonHC/Helium/blob/main/docs/development.md)
explains how to run PostgreSQL, Redis, the server and the web app locally
and how to run all tests.

Guidelines in short:

- Code, comments, documentation and commit messages are in English; every
  user-facing text exists in English and German.
- One topic per pull request, with tests and documentation.
- No placeholders, commented-out code or `TODO` markers.
- Database changes need a new migration; released migrations never change.
- Security first: validate input on the server, keep the Content Security
  Policy strict, never log secrets.

## Improving this wiki

The wiki is generated from
[`docs/wiki`](https://github.com/ArgonHC/Helium/tree/main/docs/wiki) in the
repository. A workflow publishes it whenever a change to that folder reaches
`main`, so changes made directly in the wiki are overwritten. To improve a
page, edit its file in `docs/wiki` and open a pull request.

- One Markdown file per page; the file name is the page name, with `-`
  instead of spaces.
- Link pages with `[Text](Page-Name)` and sections with
  `[Text](Page-Name#section)`.
- `_Sidebar.md` and `_Footer.md` are shown on every page.
- Images live in the main repository (for example `docs/screenshots`) and are
  linked with their `raw.githubusercontent.com` address.

By contributing, you agree that your contributions are licensed under the
[Apache License 2.0](https://github.com/ArgonHC/Helium/blob/main/LICENSE).

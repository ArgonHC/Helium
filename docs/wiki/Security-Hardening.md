# Security hardening

Helium is built with secure defaults. This page summarises what is protected
out of the box and what you should do as an administrator.

## Built-in protection

- **Transport encryption**: TLS (1.3 preferred, modern ciphers only, HSTS)
  for the web app and API, DTLS-SRTP for all voice and video. Certificates from Let's Encrypt are
  renewed automatically.
- **End-to-end encryption** per voice channel, so not even the server can
  listen in (see [Voice and video](Voice-and-Video#end-to-end-encrypted-channels)).
- **Passwords** are hashed with Argon2id; common passwords are refused.
- **Two-factor authentication** with authenticator apps, recovery codes and
  passkeys. Required for administrators by default.
- **Sessions** use short-lived access tokens and rotating refresh tokens;
  reuse of an old token ends the session.
- **Rate limits** on sign-in, registration, messages, uploads and the API,
  with account lockout after repeated failed sign-ins.
- **Role-based permissions** with a hierarchy; nobody can grant permissions
  they do not have.
- **Strict security headers**, including a Content Security Policy that
  allows no third-party scripts.
- **Uploads**: type checks, blocked file types, EXIF removal from photos,
  optional encryption at rest and virus scanning.
- **Link previews and federation** never contact private network addresses
  from the server side unless an administrator explicitly entered them.
- **TURN** relays only to the server itself, so it cannot be abused to reach
  your internal network.
- **Tamper-evident audit log**: entries are chained with hashes.
- **Containers** run without root where possible, drop all capabilities and
  use read-only file systems; the database and Redis have no internet
  access, and the server uses a database role that can only read and write
  data.

The complete threat model and all controls are documented in
[`docs/architecture.md` › Security architecture](https://github.com/ArgonHC/Helium/blob/main/docs/architecture.md#8-security-architecture).

## Checklist for administrators

### Accounts

- [ ] Every administrator uses a second factor (enforced by default), ideally
      a passkey.
- [ ] Recovery codes of administrator accounts are stored offline.
- [ ] Only people who need it have *Administrator*; others get narrower roles
      (see [Roles and permissions](Roles-and-Permissions)).
- [ ] Consider *Require 2FA for everyone* in the server settings.

### Registration

- [ ] Registration is *Invite only* or *Closed*, or *Open* with *Approve new
      accounts*.
- [ ] Invite links have an expiry and a limited number of uses.

### Server

- [ ] Run `update.sh` promptly when a release fixes security problems.
- [ ] Keep the host patched (`unattended-upgrades`, `dnf-automatic`, ...).
- [ ] SSH with keys only, no password login, ideally not as root.
- [ ] Only the ports from the [installation guide](Installation#ports) are
      open.
- [ ] `/opt/helium/.env` stays mode 0600 and a copy is stored safely
      elsewhere.
- [ ] Automatic backups with an off-site copy to a **private** bucket or
      folder are on (see [Backups and restore](Backups-and-Restore)).

### Data

- [ ] *Encrypt files on disk* protects uploads on stolen disks or leaked
      volume backups. It does not protect against a compromised running
      server.
- [ ] Retention settings delete old messages and files if you do not need
      them forever.
- [ ] Virus scanning with ClamAV if members exchange files with strangers.
- [ ] Voice channels with sensitive conversations use end-to-end
      encryption.

### Regularly

- [ ] Check **Administration › Audit log** and **Verify integrity**.
- [ ] Review active sessions of administrators and bot tokens that are no
      longer needed.
- [ ] Remove connected servers and webhooks you no longer use.

## Reporting a vulnerability

Please do not open a public issue. Report it privately through
[GitHub's vulnerability reporting](https://github.com/ArgonHC/Helium/security/advisories/new),
as described in the [security policy](https://github.com/ArgonHC/Helium/security/policy).

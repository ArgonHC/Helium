# Domain and HTTPS certificates

Helium gets and renews its HTTPS certificates itself. Administrators see the
address and the certificate under **Administration › Domain & certificate**,
can get a new certificate there and move the server to a new domain with a
few clicks. Nothing has to be changed on the host for that.

This page needs the *Administrator* permission (not just *Manage server*),
because a domain change affects every member.

## Where certificates come from

| Source | When to use | Renewal |
|---|---|---|
| **Let's Encrypt** | Public domains. Free and trusted by every browser and the apps | Automatic, 30 days before expiry (Let's Encrypt certificates are valid for 90 days or less) |
| **Self-signed** | `localhost`, a LAN, an IP address, tests. Browsers show a warning | Automatic, every year |
| **Own certificate** | A certificate from another CA, for example a company CA or a wildcard certificate | Not automatic: import the new certificate before the old one expires. The page warns 30 days ahead |

On the first start, `HELIUM_TLS_MODE` in `.env` decides: `auto` (default)
uses Let's Encrypt for public domains and a self-signed certificate for
`localhost`, IP addresses and private names (`.local`, `.lan`,
`.internal`, `.home.arpa`, `.test`, names without a dot), `acme` always uses
Let's Encrypt and `internal` always a self-signed certificate. Until the
first Let's Encrypt certificate arrives (usually within a minute), Helium
serves a self-signed one, so HTTPS works from the start.

### Requirements for Let's Encrypt

- An `A` record (and `AAAA` if the server has IPv6) of the domain points to
  the server. Helium compares it with `HELIUM_PUBLIC_IP` and warns if it
  differs; behind a NAT router or a proxy that is fine.
- **Port 80** (TCP) is reachable from the internet. Let's Encrypt checks the
  domain with an HTTP request on port 80 (HTTP-01); afterwards everything
  runs over HTTPS on port 443.
- An e-mail address (`LETSENCRYPT_EMAIL`) is optional. Let's Encrypt no
  longer sends expiry e-mails.

When something is wrong, the page says what: no DNS record, requests on
port 80 do not reach Helium, Let's Encrypt could not reach the domain, rate
limit reached, and so on, with the message of Let's Encrypt.

### Trusting a self-signed certificate

**Download certificate** on the page saves it as a `.crt` file. Import it
on your devices as a trusted certificate (Windows: double-click › *Install
certificate* › *Trusted Root Certification Authorities*; macOS: Keychain
Access › *Always trust*; Android and iOS: install it as a CA certificate in
the security settings). Repeat this after each yearly renewal. The Windows,
macOS and iOS [apps](Mobile-and-Desktop-Apps) then connect too; the Android
app accepts only certificates from public CAs such as Let's Encrypt.

### Importing your own certificate

Choose **Own certificate**, enter the domain and paste (or load from a file)
the certificate chain and the private key in PEM format:

- **Certificate**: the server certificate first, then the intermediate
  certificates (`fullchain.pem`).
- **Private key**: unencrypted (`privkey.pem`, `BEGIN PRIVATE KEY`, `BEGIN EC
  PRIVATE KEY` or `BEGIN RSA PRIVATE KEY`). Helium stores it encrypted.

Helium checks that the key belongs to the certificate, that the certificate
covers the domain (wildcards count) and that it is currently valid.

## Changing the domain

1. Create a DNS record for the new domain that points to the server, and
   wait until it resolves.
2. Open **Administration › Domain & certificate**, enter the new domain
   under **Get a certificate**, choose the source and click **Get
   certificate** (or **Import certificate**). The new domain does not go
   live yet; it appears under **Prepared domains**.
3. Click **Switch to <domain>** (or **Switch domain** next to it under
   **Prepared domains**). The dialog lists what changes. Confirm with
   **Switch and restart**.
4. Helium restarts (a few seconds) and the page continues on the new
   address. Everyone signs in once more there.

What changes with the domain:

- **Sign-in**: sessions are bound to the address, so everyone signs in
  again. **Passkeys** only work for the domain they were created for:
  members sign in with their password and set up their passkeys again.
- **Old address**: keeps working and forwards to the new one as long as its
  certificate is valid (Let's Encrypt: up to 90 days) and its DNS record
  points to the server.
- **Apps**: members enter the new address in the
  [mobile and desktop apps](Mobile-and-Desktop-Apps) once.
- **Single sign-on**: enter the new redirect URI
  `https://<new domain>/api/auth/oidc/callback` at your identity provider
  (see [Single sign-on](Single-Sign-On)).
- **Webhooks**: their URLs contain the domain; update them where they are
  used (see [Webhooks and bots](Webhooks-and-Bots)).
- **Connected servers** (Helium 0.5.0 or later) pick up the new address
  within a minute; see [Federation](Federation#synchronisation).
- **`.env`**: `HELIUM_DOMAIN` still contains the old domain. The domain set
  in the admin panel takes precedence, and `scripts/update.sh` writes it into
  `.env` with the next update. If you edit `HELIUM_DOMAIN` by hand later,
  your edit wins.

The audit log records each change (`server.domain_changed`).

### If the new domain does not work

If the new address is not reachable (for example because of a wrong DNS
record), go back to the domain in `.env` on the server:

```bash
cd /opt/helium
sudo docker compose exec server helium domain reset
sudo docker compose restart server
```

Helium then runs under `HELIUM_DOMAIN` again, with its certificate if that
is still valid, otherwise with a new one.

## How it works

Caddy terminates HTTPS but does not request certificates itself: on each new
TLS connection it asks the Helium server for the certificate of the
requested name over the internal Docker network. Port 80 forwards only the
Let's Encrypt checks (`/.well-known/acme-challenge/…`) to Helium and
redirects everything else to HTTPS. Certificates and keys live in the
database (keys encrypted with `ENCRYPTION_KEY`), so they are part of every
[backup](Backups-and-Restore). Details are in the
[architecture document](https://github.com/ArgonHC/Helium/blob/main/docs/architecture.md#https-certificates-and-the-domain).

## Troubleshooting

| Problem | Check |
|---|---|
| *The domain has no DNS record* | Create the record; new records can take a few minutes |
| *Requests on port 80 do not reach Helium inside the server* | The `caddy` container runs with the `Caddyfile` of this version (`sudo docker compose ps`, `scripts/update.sh` updates both) |
| *Let's Encrypt could not reach the domain on port 80* | Port 80 open in the host firewall, the cloud firewall and the router's port forwarding? Does the DNS record point to the right address? |
| *Let's Encrypt's rate limit was reached* | Let's Encrypt limits certificates per domain and failed attempts per hour. Wait and try again; Helium retries renewals by itself |
| *Let's Encrypt could not be reached from this server* | The server needs outgoing HTTPS to `acme-v02.api.letsencrypt.org` |
| Browser warns about the certificate | Expected with a self-signed certificate; see [Trusting a self-signed certificate](#trusting-a-self-signed-certificate) |
| The page shows *Let's Encrypt could not issue the certificate* for the current domain | The current certificate stays in use until it expires; Helium retries after 2, 10 and 30 minutes, then after 1, 3 and every 6 hours. Fix the cause shown below the message |

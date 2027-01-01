# Troubleshooting

Start with these two commands on the server; most problems show up there:

```bash
cd /opt/helium
sudo docker compose ps                              # is every service healthy?
sudo docker compose logs --tail 200 server migrate  # what does the server say?
```

**Administration › Overview** also shows the state of database, Redis, disk,
backups and updates.

## Installation and certificates

| Symptom | What to check |
|---|---|
| The installer says ports are in use | Another web server (Apache, nginx) holds port 80 or 443. Stop and disable it, or use a separate server |
| No certificate, browser shows a TLS error | **Administration › Domain & certificate** (or `docker compose logs server`) shows why Let's Encrypt failed. The domain's `A` record must point to the server, and port 80 must be reachable from the internet (also in the cloud firewall). See [Domain and HTTPS](Domain-and-HTTPS#troubleshooting) |
| Let's Encrypt rate limit reached | Wait an hour, test with `HELIUM_ACME_CA=https://acme-staging-v02.api.letsencrypt.org/directory`, then switch back |
| Browser warns about the certificate on a test install | Expected with `localhost` or an IP address (self-signed certificate); see [Domain and HTTPS](Domain-and-HTTPS#trusting-a-self-signed-certificate) |
| Changed the domain, the new address does not work | Go back to `HELIUM_DOMAIN` from `.env`: see [Domain and HTTPS](Domain-and-HTTPS#if-the-new-domain-does-not-work) |
| `server` keeps restarting | `docker compose logs --tail 200 server migrate`. A failed migration or wrong database passwords in `.env` are the usual causes |
| Changed passwords in `.env`, now the database refuses | Database passwords are set when the database is created; changing `.env` later does not change them. Restore the old values |

## Signing in

| Symptom | What to check |
|---|---|
| *Too many failed attempts* | Wait the shown time; the lockout grows with repeated failures |
| *Your account is waiting for approval* | An administrator approves it under **Administration › Users** |
| Lost the second factor | Use a recovery code, or ask an administrator to reset two-factor authentication. For the last administrator, see [Command-line reference](Command-Line-Reference#locked-out) |
| *The request was blocked for security reasons* | Reload the page. If it persists, the address in the browser differs from the server's domain (**Administration › Domain & certificate**) |
| Passkeys do not work | Passkeys are bound to the domain; they need HTTPS with the real domain and a browser or device that supports them. After a domain change, set them up again |
| SSO errors | See [Single sign-on › Troubleshooting](Single-Sign-On#troubleshooting) |

## Voice and video

| Symptom | What to check |
|---|---|
| Voice connects but nobody hears anything | UDP 50000 and 3478 open in the host and cloud firewall? `HELIUM_PUBLIC_IP` correct? The voice panel shows the connection type |
| Works on Wi-Fi, not on mobile data or at work | TURN ports 3478 (TCP and UDP) and 50001-50200/udp reachable? |
| *Connecting…* forever | The browser cannot reach UDP 50000 or the TURN server; check firewall and `HELIUM_PUBLIC_IP` |
| Microphone not found or access denied | Allow the microphone for the site (lock icon in the address bar) and in the operating system's privacy settings; close other programs that use it |
| Others hear me too quietly or cut off | **Settings › Voice and audio › Microphone test**: lower the activation threshold, raise the microphone volume, or use push-to-talk |
| Echo | Use headphones or turn on echo cancellation; music mode turns it off |
| Background noise | Noise suppression *RNNoise* |
| Push-to-talk does not work in games | The browser only sees keys while its tab is active; use the [desktop app](Mobile-and-Desktop-Apps) |
| Push-to-talk does not work in games with the Linux app | Choose the keys under **Settings › Voice and audio › Global hotkeys**. This needs KDE Plasma 6 or GNOME 48 and later |
| Cannot join an E2EE channel | The browser lacks WebRTC Encoded Transform; update it or use a current Chrome, Edge, Firefox or Safari |
| Screen share without sound | System or tab audio sharing works in Chromium-based browsers; turn on *Share tab or system audio* |
| Bad video quality | The server limits video bitrate and frame rate (**Server settings › Video**); the sender's upload bandwidth also matters |

The **connection details** in the voice panel show round-trip time, packet
loss, jitter and whether you are connected directly or through the relay.
Packet loss above a few percent points to the network of the person with the
problem.

## Notifications

See [Notifications › Not getting notifications?](Notifications#not-getting-notifications)

## Uploads

| Symptom | What to check |
|---|---|
| *The file is too large* | Server setting *Maximum file size*, limited by `HELIUM_UPLOAD_MAX_MB` |
| *Your upload quota is used up* | *Storage per user* in the server settings, or delete old files |
| *Uploads are paused because the virus scanner is unavailable* | ClamAV is still starting (up to 5 minutes, and it needs plenty of memory) or stopped: `docker compose logs clamav` |
| *This file type is not allowed* | *Blocked file types* in the server settings |

## Federation and shared channels

| Symptom | What to check |
|---|---|
| Connected server *Not reachable* | `curl https://<other>/api/federation/info` on your host must answer with JSON; both servers need port 443 open to each other |
| *The key has changed* | The other server changed its `ENCRYPTION_KEY`; compare the new fingerprint with its administrator |
| Shared channel *Delivery failing* | The other server is unreachable or rejects messages; Helium retries every 30 seconds |

## Apps

| Symptom | What to check |
|---|---|
| WoW Forever cannot find a character | Level 10 or higher, logged out once, *Community Sites and Apps* allowed in the Battle.net privacy settings |
| Podcaster recording without MP3 | `opusdec` or `lame` missing (only in custom images); the ZIP with the tracks is complete |
| Soundboard sound does not play | Supported are MP3, Ogg and WAV; MP3 plays in every browser |

## Still stuck?

Collect the Helium version (**Administration › Overview**), what you did, what
you expected and the relevant log lines (remove secrets), and open a
[bug report](https://github.com/ArgonHC/Helium/issues/new/choose).

# Federation: connecting Helium servers

Several Helium servers can trust each other, much like trusts between
directory domains. Members of a trusted server then sign in on your server
with their existing account (password, passkey, single sign-on and second
factor stay on their home server) and get an account of their own there,
marked with their home server's name. Connected servers can also
[share text channels](Shared-Channels).

## Requirements

- Both servers run Helium 0.3.0 or later (shared channels need 0.4.0).
- Both have a public HTTPS address (`HELIUM_DOMAIN` with a valid
  certificate) and reach each other on port 443. Servers in the same LAN or
  VPN can be connected too, as long as each reaches the other's HTTPS
  address.

## Connecting two servers

Both administrators need *Manage server*.

1. On server A, open **Administration › Federation**. The card **This
   server** shows its address, server ID and **fingerprint**.
2. Click **Connect a server**, enter the address of server B (for example
   `chat.example.org`) and click **Check**.
3. **Compare the fingerprint** shown with the one on B's Federation page, by
   phone or chat with B's administrator. Connect only if both match.
4. Choose:
   - **Users of B may sign in here**: turn on to let B's members sign in on
     A. Leave it off if only A's members should sign in on B.
   - **Role for their accounts**: the role new accounts from B get (roles
     with the Administrator permission are not offered).
   - **New accounts need approval**: an administrator of A approves every
     new account from B under **Administration › Users** first.
5. **Connect**. The connection waits (*Waiting*) until B's administrator
   adds A in the same way. Then it becomes **Active**.

### One-way and two-way trust

Each side decides on its own whether the other side's users may sign in:

| A allows B | B allows A | Result |
|---|---|---|
| ✓ | | One-way: B's members sign in on A |
| | ✓ | One-way: A's members sign in on B |
| ✓ | ✓ | Two-way: members of both sign in on the other |
| | | No sign-in; the servers can still share channels |

Trust is **not transitive**: when A trusts B and B trusts C, members of C
cannot sign in on A. Members who signed in on A through B cannot use that
account to sign in somewhere else.

## Signing in with another server

On a server that trusts yours, the sign-in page shows **Sign in with an
account of &lt;your server&gt;**:

1. You are sent to your home server and sign in there if needed (with your
   second factor).
2. Your home server asks once whether you want to sign in to the other
   server. It shares your user name, display name and language, never your
   password or second factor.
3. You return to the other server, signed in with an account of your own,
   marked with your home server's name.

A second factor confirmed on the home server counts on the other server too.
Guests and members who came from a third server cannot sign in elsewhere.

## Synchronisation

The servers exchange their state every minute: name, trust settings,
version, online users and which accounts were disabled.

- When the home server **disables, bans or deletes** a member, or turns them
  into a guest, the other servers sign that member out within a minute.
- Turning off the trust or **removing the connection** signs out all members
  of the other server immediately. Their accounts stay and work again once
  the trust is back.
- Members of other servers have no password here. Reset passwords and second
  factors on their home server.
- When a server **changes its domain** (Helium 0.5.0 or later on both
  sides), the other servers check its identity at the new address and use
  it from then on. With an older version on the other side, remove the
  connection there and add the server again under its new address.

The **dashboard** of both servers lists the connected servers with the number
of their users online.

## The connection list

Each connected server shows its connection state (*Active*, *Waiting*, *Not
reachable*), the trust in both directions, the last contact, its version, how
many of its users are online there and here, and how many accounts it has
here. The buttons change its settings, fetch its identity again or remove
it.

## Changed keys

The fingerprint comes from a key derived from `ENCRYPTION_KEY`. If an
administrator changes that key, the other servers refuse the new signatures
and show *The key has changed*. Compare the new fingerprint with that
server's administrator, then **Accept the new key** (or use **Fetch the
identity again**). If the address now belongs to a different server, remove
the connection and add the server again.

## Troubleshooting

| Problem | Check |
|---|---|
| *Not reachable* | Does `curl https://<other server>/api/federation/info` on your server's host answer with JSON? Both servers must reach each other on port 443 |
| *The server reports a different public address* | Enter exactly the address the other server uses (its `HELIUM_DOMAIN`) |
| *Waiting* does not change | The other administrator still has to add your server |
| Users of the other server are signed out | The other server disabled them, or trust was withdrawn |

How the protocol works (signed server-to-server requests, the sign-in flow)
is described in [`docs/architecture.md`](https://github.com/ArgonHC/Helium/blob/main/docs/architecture.md#83-authentication)
and [`docs/api.md`](https://github.com/ArgonHC/Helium/blob/main/docs/api.md#federation).

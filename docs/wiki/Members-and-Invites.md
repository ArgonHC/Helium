# Members and invites

## Registration modes

**Administration › Server settings › Registration** decides who may create
an account:

| Mode | Effect |
|---|---|
| Closed | Only administrators create accounts. Invite links still work |
| Invite only (default) | People need an invite link |
| Open to everyone | Anyone can register on the sign-in page |

With **Approve new accounts** (on by default), new accounts from open
registration and invites wait for approval before they can sign in. **Role
for new accounts** chooses *User* or *Guest* for open registration.

## Invites

**Administration › Invites** (needs *Manage invites*), or **Invite people**
in the server menu.

**Create invite** offers:

| Option | Meaning |
|---|---|
| Label | Only visible to administrators, for example who the invite is for |
| Role | The role new accounts get; empty uses the default role |
| Uses | 1, 5, 10, 25, 100 or unlimited |
| Valid for | 1 hour, 1 day, 1 week, 30 days, 1 year or never expires |
| Create guest accounts | Accounts from this invite are guests |
| Guest access lasts | How long those guest accounts work: 1 hour up to 1 year |

Copy the link right away: for security reasons it is shown only once. The
list shows each invite's uses, expiry and state; **Revoke** stops a link
immediately (accounts already created stay). *Also show used, expired and
revoked invites* shows the history.

Invite links have the form `https://<domain>/invite/<code>`.

## Users

**Administration › Users** (needs *Manage users*) lists all accounts with
roles, second factor, last sign-in and status. Filter by name, status
(*Active*, *Disabled*, *Waiting for approval*) and role.

### Creating accounts

**Create user** asks for user name, display name, e-mail, an initial password
(or **Generate**), roles, whether it is a **guest account** (with an end
date) and whether the person must **set up two-factor authentication** at
the next sign-in. Share the password over a secure channel.

### Managing an account

Choose **Manage** next to a person:

- **Profile**: display name and e-mail.
- **Roles**: assign roles below your own; every account needs at least one.
- **Security**:
  - **Set new password**: ends all sessions of the person.
  - **Reset two-factor authentication**: removes the authenticator app,
    recovery codes and passkeys, for people who lost access to them.
  - **Sign out everywhere**, or end single sessions (device, IP address,
    sign-in method).
- **Approve** accounts that wait for approval.
- **Disable**: signs the person out everywhere and blocks sign-in until the
  account is enabled again.
- **Delete**: removes the account permanently (type the name to confirm).
  Messages stay, without an author.

Accounts of members of a [connected server](Federation) carry that server's
name; their password and second factor are managed on their home server.

## Guests

Guests are limited, usually temporary accounts, for example for a friend who
joins one game night. They get the *Guest* role, cannot upload files, send
direct messages, call, mention everyone or open temporary channels, and their
access ends at the chosen time (24 hours by default). Create them with a
guest invite or as a guest account under **Users**.

## The member list

The member list on the right shows all members, grouped by the roles that
are shown separately, then online and offline. Bot accounts carry a *Bot*
badge, guests a *Guest* badge. Each row shows the highest role as a
badge, the status or status text, and the voice channel the member is in.
Members of other servers that only write in [shared channels](Shared-Channels)
are not listed.

# Accounts and sign-in

## Creating an account

How you get an account depends on the server's registration mode:

- **Invite only** (the default): open the invite link you received. It leads
  to the registration form, and the invite may already decide your role.
- **Open to everyone**: choose **Create one** on the sign-in page.
- **Closed**: an administrator creates the account for you and gives you the
  initial password.

The registration form asks for:

| Field | Rules |
|---|---|
| User name | 3-32 characters: letters, digits, `.`, `_` and `-`. Others see it as `@name` |
| Display name | Optional; shown instead of the user name |
| E-mail | Optional; can be used to sign in |
| Password | At least 12 characters by default (the server may require more) |

Many servers approve new accounts first. You then see *Almost there* and can
sign in once an administrator approved you.

**Guest accounts** come from guest invites. Guests have limited rights,
and their access ends after a set time. With the built-in Guest role they
can read, write and talk, but not upload files, use the camera or share the
screen, send direct messages, call or open temporary channels.

## Signing in

The sign-in page offers every method the server has enabled:

- **User name or e-mail** and password.
- **Sign in with a passkey**: your device asks for your fingerprint, face,
  PIN or security key. No password needed.
- **Sign in with &lt;SSO&gt;**: single sign-on through the identity provider
  of your organisation, if the server has one (see
  [Single sign-on](Single-Sign-On)).
- **Sign in with an account of &lt;other server&gt;**: if the server trusts
  another Helium server, members of that server sign in with their account
  there (see [Federation](Federation#signing-in-with-another-server)).

After too many failed attempts, the account is locked for a short time that
grows with each further failure.

## Two-factor authentication

A second factor protects your account even if someone learns your password.
Administrators must use one; servers can require it for everyone.

### Authenticator app

1. **Settings › Security › Set up authenticator app**.
2. Scan the QR code with an app such as Aegis, 2FAS or Google Authenticator
   (or enter the key manually), then enter the 6-digit code and your current
   password.
3. Save the 10 **recovery codes**. Each works once when your phone is not at
   hand. They are shown only once; **Create new codes** replaces them.

### Passkeys

**Settings › Security › Add passkey** registers your device (Windows Hello,
Touch ID, Face ID, Android, a password manager) or a security key (YubiKey,
...). A passkey counts as a second factor and also lets you sign in without a
password. You can rename and delete passkeys; Helium marks passkeys synced
between devices and warns about possibly cloned ones.

### Lost your second factor?

Use a recovery code. If you have none left, ask an administrator: they can
reset your two-factor authentication under **Administration › Users**, after
which you set it up again.

## Sessions and devices

**Settings › Security › Signed-in devices** lists every device that is signed
in, with IP address, last activity and sign-in method. Sign out single
devices, or **Sign out all other devices**.

Sessions last 30 days and end after 7 days without use (the server can
change both). Changing your password signs out all other devices.

## Password

**Settings › My account › Change password**. Accounts created through single
sign-on or a passkey may have no password yet; **Set a password** adds one.
Members of another Helium server who signed in through
[federation](Federation) have no password here: they manage it on their home
server.

There is no self-service password reset by e-mail. If you forgot your
password, an administrator sets a new one under **Administration › Users**
(this signs you out everywhere).

## Linking single sign-on

**Settings › Security › Single sign-on › Link &lt;provider&gt;** connects your
existing Helium account with your account at the identity provider, so you
can use either way to sign in. **Unlink** removes the connection again; you
cannot remove your last sign-in method.

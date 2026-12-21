# Single sign-on (OpenID Connect)

Helium can let members sign in through an identity provider that speaks
OpenID Connect, for example **Authentik**, **Keycloak**, **Authelia**,
**Zitadel** or **Microsoft Entra ID**. The sign-in page then shows **Sign in
with &lt;name&gt;**.

Helium uses the authorization code flow with PKCE and checks issuer,
audience, `state` and `nonce`. Accounts are linked by the provider's subject
ID, never by e-mail address alone.

## 1. Register Helium at the identity provider

Create an OpenID Connect client (often called "application" or "provider")
with:

| Setting | Value |
|---|---|
| Client type | Confidential (with a client secret) |
| Redirect URI | `https://<your domain>/api/auth/oidc/callback` |
| Scopes | `openid`, `profile`, `email`, and `groups` if you map an admin group |

Note the **issuer URL**, the **client ID** and the **client secret**.

- **Authentik**: *Applications › Providers › Create › OAuth2/OpenID
  Provider*. The issuer is `https://auth.example.com/application/o/<slug>/`.
- **Keycloak**: *Clients › Create client*, turn on *Client authentication*.
  The issuer is `https://sso.example.com/realms/<realm>`. Add a *Group
  Membership* mapper with the claim name `groups` (without the full path) if
  you use an admin group.
- **Authelia**: add a client under `identity_providers.oidc.clients` with the
  redirect URI above; the issuer is your Authelia URL.

## 2. Configure Helium

Add to `/opt/helium/.env`:

```bash
HELIUM_OIDC_ENABLED=true
HELIUM_OIDC_PROVIDER_NAME=Authentik            # shown on the button
HELIUM_OIDC_ISSUER_URL=https://auth.example.com/application/o/helium/
HELIUM_OIDC_CLIENT_ID=...
HELIUM_OIDC_CLIENT_SECRET=...
HELIUM_OIDC_AUTO_CREATE_USERS=false
HELIUM_OIDC_ADMIN_GROUP=
```

Then apply it:

```bash
cd /opt/helium && sudo docker compose up -d
```

| Variable | Meaning |
|---|---|
| `HELIUM_OIDC_ENABLED` | Turns single sign-on on |
| `HELIUM_OIDC_PROVIDER_NAME` | Name on the sign-in button |
| `HELIUM_OIDC_ISSUER_URL` | Issuer URL; Helium reads `/.well-known/openid-configuration` from it |
| `HELIUM_OIDC_CLIENT_ID`, `HELIUM_OIDC_CLIENT_SECRET` | Client credentials |
| `HELIUM_OIDC_AUTO_CREATE_USERS` | `true`: the first SSO sign-in creates a Helium account. `false`: only accounts that linked the identity can use it |
| `HELIUM_OIDC_ADMIN_GROUP` | Members of this group (in the `groups` claim) get the Administrator role |

## 3. How accounts are matched

- **Existing members** link their identity themselves: **Settings ›
  Security › Single sign-on › Link &lt;name&gt;**. Afterwards they can sign
  in either way.
- **New people** get an account on their first SSO sign-in, but only with
  `HELIUM_OIDC_AUTO_CREATE_USERS=true`. Helium derives the user name from the
  provider's `preferred_username` and takes the display name and a verified
  e-mail address. New accounts get the *User* role, or *Administrator* when
  they are in the admin group.
- Without auto-creation, unknown identities see *No account is linked to this
  single sign-on identity*.

The admin group only ever **adds** the Administrator role on sign-in. Removing
someone from the group does not remove the role in Helium, so a
misconfigured provider cannot lock everybody out; take the role away under
**Administration › Users**.

Two-factor rules of Helium still apply to SSO accounts. Accounts created
through SSO have no password; members can set one under **Settings › My
account** if they also want to sign in without the provider.

## Troubleshooting

| Message | Check |
|---|---|
| *The identity provider is unavailable* | Can the server reach the issuer URL? `docker compose logs server` shows the error |
| *The single sign-on response was invalid* | Redirect URI exactly `https://<domain>/api/auth/oidc/callback`; issuer URL with or without trailing slash exactly as the provider announces it |
| *No account is linked to this single sign-on identity* | Link the identity in the settings, or turn on auto-creation |
| *This identity is linked to another account* | Unlink it there first |
| Admin group has no effect | Does the ID token or userinfo contain a `groups` claim with the exact group name? |

Some identity providers (Google in particular) refuse sign-ins inside the
embedded browser of the [mobile and desktop apps](Mobile-and-Desktop-Apps).

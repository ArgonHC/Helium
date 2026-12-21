# Webhooks and bots

**Administration › Integrations** (needs *Manage server*) connects Helium with
other services:

- **Incoming webhooks** post messages into one text channel through a secret
  URL. Ideal for notifications from CI, monitoring or game servers.
- **Bot accounts** are accounts without a password that use the REST API
  with a token. Ideal for your own scripts that read and write messages.

Messages from both carry a *Bot* badge.

## Incoming webhooks

### Create a webhook

1. **Create webhook**, enter a **name** (shown as the author of its
   messages) and choose the **channel**.
2. Copy the **webhook URL**. It is shown only once; anyone who has it can post
   into the channel. **New URL** replaces it if it leaked.

### Send a message

Send a JSON `POST` to the URL with `content` (or `text`, as Slack-style
tools send it) and optionally a `username` that replaces the webhook's name
for this message:

```bash
curl -X POST "https://chat.example.com/api/webhooks/<id>/<token>" \
  -H "Content-Type: application/json" \
  -d '{"content": "**Deploy finished** for `v1.4.2` ✅", "username": "Deploy"}'
```

- The answer is `204 No Content`; with `?wait=true` the server answers `200`
  with the created message.
- Content uses the [chat formatting](Chat-and-Messages#formatting), up to
  4,000 characters. Mentions are written as `<@user-id>` (copy a user ID from
  their user menu). Roles that allow mentions are written as `<@&role-id>`
  (**Administration › Roles**, choose the role, **Copy mention code**);
  `@everyone` is not allowed.
- The word filter does not apply to webhooks.
- Each webhook may post 30 messages per minute.
- An unknown webhook or a wrong token answers `404`.

### GitHub Actions

Store the URL as a repository secret `HELIUM_WEBHOOK_URL`, then add a step:

```yaml
- name: Notify Helium
  if: always()
  env:
    HELIUM_WEBHOOK_URL: ${{ secrets.HELIUM_WEBHOOK_URL }}
    STATUS: ${{ job.status }}
  run: |
    jq -n --arg c "**${GITHUB_REPOSITORY}** build #${GITHUB_RUN_NUMBER}: ${STATUS}" \
      '{content: $c, username: "GitHub"}' |
      curl -fsS -X POST "$HELIUM_WEBHOOK_URL" -H "Content-Type: application/json" -d @-
```

### Monitoring and other tools

Any tool that can send an HTTP `POST` with a JSON body works:

- Tools with a **custom JSON body** (for example the webhook notifications
  of Uptime Kuma or the webhook contact point of Grafana with a custom
  payload): send `{"content": "..."}` with the message text.
- Tools that send **Slack-compatible** messages: Helium reads their `text`
  field.

### Manage webhooks

The list shows each webhook's channel, when it was last used and who created
it. **Edit** changes name and channel, **New URL** invalidates the old one,
**Delete** stops the webhook (its messages stay).

## Bot accounts

### Create a bot

1. **Create bot** with a user name (3-32 letters, digits, dots, dashes or
   underscores) and an optional display name. The bot gets the *User* role.
2. Copy the **bot token** (it starts with `hlmb_`). It is shown only once;
   keep it secret like a password. **New token** replaces it, **Revoke**
   disables it.
3. Give the bot the roles and channel permissions it needs, under
   **Administration › Users** and in the channels' permissions, like for a
   person.

### Use the API

Send the token in the `Authorization` header:

```bash
TOKEN=hlmb_...
SERVER=https://chat.example.com

# Who am I?
curl -s "$SERVER/api/users/me" -H "Authorization: Bot $TOKEN"

# List the channels the bot can see
curl -s "$SERVER/api/channels" -H "Authorization: Bot $TOKEN"

# Post a message
curl -s -X POST "$SERVER/api/channels/<channel-id>/messages" \
  -H "Authorization: Bot $TOKEN" -H "Content-Type: application/json" \
  -d '{"content": "Hello from a bot"}'

# React to a message (the emoji URL-encoded)
curl -s -X PUT "$SERVER/api/messages/<message-id>/reactions/%F0%9F%91%8D" \
  -H "Authorization: Bot $TOKEN"
```

Bots may:

- read users and channels (`GET /api/users`, `/api/users/{id}`,
  `/api/channels`, `/api/channels/{id}`, `/api/users/me`),
- read and post messages in channels and direct messages, read pins and
  threads, edit and delete their messages, react,
- open direct messages (`POST /api/dms`),
- upload files (`POST /api/files`, then send the returned ID in
  `attachment_ids`),
- list custom emojis.

Everything else answers `403 bot_forbidden`. Bots cannot use the WebSocket,
so they poll for new messages (for example with
`GET /api/channels/{id}/messages?after=<last id>`). Roles, channel
permissions and rate limits (300 requests per minute) apply as for people.

The complete endpoint reference is in
[`docs/api.md`](https://github.com/ArgonHC/Helium/blob/main/docs/api.md#integrations).

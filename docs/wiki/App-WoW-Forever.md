# WoW Forever

WoW Forever lets members link their **World of Warcraft: Forever**
characters. Helium reads class, race, faction, level, guild and professions
from the Blizzard API, keeps them up to date, shows them in profiles and puts
the main character with its class icon next to the member's name in voice
channels, for example "Lena (Gernhart)".

Install it under **Administration › Apps** (see [Apps](Apps)).

## Setting up the Blizzard API (administrators)

Helium reads characters with an API client of your Battle.net account. It is
free:

1. Open the [Blizzard developer portal](https://develop.battle.net/access/clients)
   and sign in with your Battle.net account.
2. Choose **Create Client**, enter a name (for example "Helium") and save.
   Redirect URLs are not needed.
3. On the app's page in Helium, paste the **Client ID** and the **Client
   secret** and save. Helium checks them with Battle.net right away.

The secret is stored encrypted and never shown again; leave the field empty
later to keep it.

### Settings

| Setting | Default | Meaning |
|---|---|---|
| Default region | Europe | Preselected when members add a character by name (Europe, Americas, Korea, Taiwan). Armory links carry their own region |
| Characters per member | 10 | 1-20 |
| Show the main in voice channels | on | Class icon and character name next to the member name |

## Linking characters (members)

**Settings › WoW characters › Add a character**: paste a link from the WoW
Forever armory, or enter the character's name and surname (for example
"Gernhart Reinholzend") and choose the region.

- **Make … your main** chooses the character shown in voice channels.
- **Update … now** refreshes a character immediately (at most every two
  minutes). Otherwise Helium refreshes characters every 6 hours.
- **Remove** unlinks a character; you can add it again at any time.

A character can be linked to one account only.

### "Blizzard does not know this character"

Blizzard only shows characters

- from **level 10**,
- after you **logged out** with the character once, and
- when *Community Sites and Apps* is allowed in your
  [Battle.net privacy settings](https://account.battle.net/privacy).

If Blizzard stops showing a character later, Helium keeps the last known data
and marks it.

## Profiles

Each member's profile lists their characters with level, race, class, guild,
professions and a link to the armory.

## Permission

| Permission | Allows | Default |
|---|---|---|
| Manage characters | Remove characters that other members linked, for example a character someone else claimed | Roles with *Manage users* |

## Privacy

Character pictures and class icons are copied to your server, so members'
browsers never contact Blizzard.

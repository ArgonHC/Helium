# Raid Voices

Raid Voices gives members in a voice channel **raid roles** such as raid
leader, tank or healer. The role shows as an icon in front of the name.
While a member with a **priority role** talks, everyone else in the channel
gets quieter, so calls cut through even in a busy raid.

Install it under **Administration › Apps** (see [Apps](Apps)).

## Using raid roles

- Click a member in a voice channel and pick a role under **Raid role** in
  the menu, or **No raid role** to take it away. This needs the app
  permission *Assign raid roles*.
- If the administrators allow it, members pick a role without priority for
  themselves in the menu of their own name.
- The **Raid roles** overview in the voice channel header lists who has
  which role. **Reset raid roles** removes all roles in the channel, also
  from members who are not connected right now.
- Roles stay when someone disconnects and reconnects, so a raid survives a
  crash.

A priority role only takes effect while the member may speak in the channel.

## Settings

| Setting | Default | Meaning |
|---|---|---|
| Raid roles | Raid leader, Tank, Healer, Damage, Support | 1 to 12 roles, each with a name (up to 24 characters), colour, icon (crown, shield, cross, sword, star, flag, target, lightning) and the **Priority** switch. Raid leader and Support have priority by default |
| Lower everyone else by | 12 dB | 6-40 dB: how much quieter the others get while a priority role talks |
| Members choose their own role | on | Members may give themselves a role without priority |

Built-in roles without a custom name are shown in each member's language.
Removing a role in the settings removes it from all members.

## Permission

| Permission | Allows | Default |
|---|---|---|
| Assign raid roles | Give and take the raid roles of all members in voice channels, and reset a channel | Roles with *Move members* |

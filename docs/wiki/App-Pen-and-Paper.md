# Pen & Paper

Pen & Paper brings tabletop role-playing (D&D 5e) into text channels: dice
rolls in the chat, character sheets with one-click checks, a game table with
initiative, hit points and conditions, a battle map with tokens, and secret
rolls for the game master.

Install it under **Administration › Apps** (see [Apps](Apps)).

## Rolling dice in the chat

Write `/roll` (or `/r`) and dice in any text channel or direct message. The
server rolls, so nobody can fake a result; the roll appears as a card with
every die.

| You write | Rolls |
|---|---|
| `/roll 20` or `/roll d20` | one 20-sided die |
| `/roll 2d6+3 Fireball` | two six-sided dice plus 3, labelled "Fireball" |
| `/roll d20+5 # Attack on the troll` | text after `#` is always the label |
| `/roll adv+5`, `/roll dis` | 2d20, keep the highest / lowest (advantage, disadvantage) |
| `/roll 4d6kh3` | keep the highest 3 (`kl` lowest, `dh` / `dl` drop) |
| `/roll 6x4d6kh3` | six separate rolls, e.g. ability scores (up to 10) |
| `/roll 1d6!` | exploding dice: a 6 adds another die |
| `/roll 2d6r1`, `/roll 2d6ro<2` | reroll 1s (repeatedly / once; `<2` rerolls 1 and 2) |
| `/roll d%` | 1-100 |

A roll holds at most 100 dice per term and 200 in total; dice have 2 to 1000
sides. Natural 20s and 1s of a d20 are marked. Roll messages cannot be edited,
only deleted.

### Checks of your character

With a character (see below), write the name of a check instead of dice. Both
English and German names work, accents and case do not matter, and the
composer suggests names while you type:

- `/roll stealth`, `/roll Heimlichkeit`, `/roll perception adv`
- `/roll dex`, `/roll Stärke` (ability check), `/roll dex save`,
  `/roll Weisheit Rettungswurf`
- `/roll init`, `/roll death` (death save)
- `/roll Longsword` rolls the attack and its damage; a natural 20 doubles the
  damage dice.
- Add a bonus and a label after the check: `/roll wis save +1d4 Bless`.

`adv`, `advantage` and `vorteil` roll with advantage; `dis`, `disadvantage`
and `nachteil` with disadvantage.

### Secret rolls

`/gmroll` (or `/gr`) rolls secretly: only you and the game masters see the
result. It shows above the composer and in the **Secret** tab of the game
table. Administrators can reserve secret rolls for game masters.

## The game table

Click the **dice** button in the header of a text channel to open its game
table. Every text channel has its own table; channels shared by another
server have none.

### Characters

The **Characters** tab lists your characters and everyone else's.

- **New character** opens the sheet: species, class, level, background,
  alignment, ability scores, saving throw and skill proficiencies (or
  expertise), armor class, hit points, speed, hit dice, attacks with bonus
  and damage, resources such as spell slots, and notes. Proficiency bonus,
  modifiers and passive Perception are calculated.
- Opening a character shows the sheet with **roll buttons**: click a bonus to
  roll it into the channel. Choose *Normal*, *Advantage* or *Disadvantage*
  and *Secretly* above the buttons.
- During play, change hit points (damage uses temporary hit points first),
  conditions, inspiration, death saves and resources right on the sheet.
- With more than one character, **Make active** chooses the one that
  `/roll stealth` uses.

Everybody can look at all sheets; only the owner and game masters roll for a
character and change it. A member keeps up to 5 characters (adjustable).

### Combat

The **Combat** tab is the initiative tracker:

1. Players **join the table** with their character; game masters **add NPCs**
   (several at once are numbered: Goblin 1, Goblin 2, ...), visible or hidden.
2. **Roll initiative**: players roll for their own figures, game masters for
   all missing ones. You can also type an initiative.
3. The game master **starts the combat**. The current figure is highlighted;
   **Next turn** moves on and counts rounds. Players end their own turn.
4. Click a figure for damage, healing, initiative and conditions.

Players see the hit points of characters; of NPCs they only see how hurt they
look (unhurt, injured, bloodied, down), unless the administrator shows NPC
numbers. Hidden figures stay invisible to players until the game master
reveals them.

### Battle map

Game masters upload a map image (JPEG, PNG, GIF or WebP, up to 25 MB) in the
**Map** tab and fit the grid: square size in pixels, shift right and down,
grid on or off. Players drag their own tokens (or select a token and click a
square, or use the arrow keys); game masters move every token. **Large view**
shows the map with zoom.

**Clear table** removes figures, combat and map; characters stay.

## Settings

| Setting | Default | Meaning |
|---|---|---|
| Characters per member | 5 | 1-20 |
| Players may roll secretly | on | Off: only game masters use `/gmroll` |
| Players see NPC numbers | off | On: hit points and armor class of NPCs are visible to everyone |

## Permissions

| Permission | Allows | Default |
|---|---|---|
| Game master | Add NPCs and hidden figures, run combat, change every figure and character, upload maps, see all secret rolls | Roles with *Manage messages* (Moderator) |

Rolling dice and keeping characters need only *Send messages* in the channel.

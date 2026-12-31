# Pokémon events

## Platinum

English Platinum supports four gifts. The host checks for `CPUE` or `CPUP` at ROM offset `0x0C` and English in the save. Both versions use the same files. The North American Secret Key and UK card have identical gift data and the same Platinum version mask.

Keep the Azure Flute ROM and the three 856 byte Wonder Cards under the library root. The host checks each file’s size, SHA256, gift type and card number on preview and apply.

```text
Pokémon Event Distributions/Community Packs/203 Azure Flute EUR (unofficial) (DPPt).nds
Pokémon Event Distributions/Event Files/Released/Gen 4/Wondercards/ENG/017 Pt - Item Secret Key (NA) (ENG).wc4
Pokémon Event Distributions/Event Files/Released/Gen 4/Wondercards/ENG/018 Pt - Item Member Card (ENG).wc4
Pokémon Event Distributions/Event Files/Released/Gen 4/Wondercards/ENG/020 Pt - Item Oak's Letter (ENG).wc4
```

Save in the game and quit. Preview the event and confirm it with the returned digest. The first import copies `saves/nds/<stem>.srm` to `event-saves/nds/<stem>.srm` and edits the copy. Later imports and restores use only that copy.

Launch with `"save":"event"` to play the copy. Use `?save=event` to list or delete its checkpoints. Earlier checkpoints contain old battery data. Start from the save in the game. Talk to the delivery man in a Poké Mart. Already there? Leave and return. Collect each gift and save again.

Platinum stores eight pending gifts and three Wonder Cards. All four gifts can wait together. Once the album is full the importer queues the gift alone and records the card number. Each import also repairs a pending Azure Flute that the old importer linked one slot past its card, unless the linked card is also type 10.

| Event | Where and when |
| --- | --- |
| `azure-flute` | Enter the Hall of Fame and get the National Pokédex. At Spear Pillar, play the flute one step up from the entrance on tile (31, 52). |
| `secret-key` | Once Team Galactic leaves Eterna City’s Galactic building, check the top left wall on 1F to open Rotom’s room. |
| `member-card` | Enter the Hall of Fame, get the National Pokédex and wake the boy in Canalave with a Lunar Wing. Visit Canalave’s Harbor Inn. |
| `oaks-letter` | After entering the Hall of Fame and getting the National Pokédex, meet Professor Oak at the stone tablet on Route 224. |

A received card number, matching card or gift type, or the item in Key Items returns `event_applied` (409). Eight pending gifts return `gift_slots_full` (409). Collect a gift at a Poké Mart, save and quit before trying again.

The importer checks both partitions as in `SaveData_LoadCheck` in `src/savedata.c` at pret/pokeplatinum `e57ce1b02786`. The newest valid trainer and box blocks can come from either partition. Missing blocks or different global counters return `save_unsupported` (422), even when the game could recover an older state.

## Emerald

English Emerald needs a ROM in `roms/gba` with `BPEE` at offset `0xAC`. The list gives each event a `group`. It shows `tickets`, then `pokemon`, then `eggs`. The host checks the SHA256 of the selected file on preview and apply.

Save normally and quit. Preview the event and confirm with its digest. The first import copies the 131072 byte save from `saves/mGBA/<stem>.srm` to `event-saves/mGBA/<stem>.srm`. Imports and restores change only the event copy. A damaged save slot stops the import. Launch with `"save":"event"` and load the save in the game. Skip old checkpoints.

### Wonder Cards

Keep these 1420 byte files in the library for `aurora-ticket`, `mystic-ticket` and `old-sea-map`.

```text
Pokémon Event Distributions/Event Files/Released/Gen 3/ENG/Wondercards/E - Item AuroraTicket (ENG) (UK).wc3
Pokémon Event Distributions/Event Files/Released/Gen 3/ENG/Wondercards/E - Item MysticTicket 2005 (ENG) (US).wc3
Pokémon Event Distributions/Community Packs/Old Sea Map ENG (unofficial) (E).wc3
```

Nintendo gave the Old Sea Map to Japanese Emerald only. The English file is the community card from [Gen3-WCTool 0.1f](https://github.com/projectpokemon/Gen3-WCTool/releases/tag/0.1f). It has text where the game expects a gift number. The import writes 1002, the Old Sea Map's number in pokeemerald, and the icon of Mew. Without that a collected map would block every later gift. The file itself stays as it is.

The card goes into section 4. Go upstairs in a Pokémon Center. If you are already there, leave and return. Talk to the delivery man and save. Collect each card before adding another. An active delivery script also blocks a new card. A full Key Items pocket delays collection. Clear the game to sail.

### Eon Ticket

`eon-ticket` needs no file. The ticket goes straight into Key Items and enables travel to Southern Island. Clear the game and show it to the ferry attendant at Lilycove Harbor. Import stops if Key Items is full, the ticket is in the bag or PC, sailing is enabled, or you caught or defeated the island Pokémon.

### Pokémon and eggs

Keep the original 80 byte `.pk3` files under `Pokémon Event Distributions/Event Files/Released/Gen 3/`. The [table](../internal/events/pokemon.go) lists the exact paths under `ENG/` and `Pokemon Box/`, levels, moves and held items. WSHMKR and WISHMKR name the same event. The list includes one regular and one shiny Jirachi.

Preview shows the first free PC slot starting at the current box. Full boxes or a matching personality and trainer ID in the party or PC stop import. Open the PC to find the gift. Pokémon count as seen and caught. Eggs leave the Pokédex alone.

Preview warns when a Pokémon from another trainer may disobey. The level limit starts at 10. Badges 2, 4 and 6 raise it to 30, 50 and 70. Badge 8 removes it.

## Answers

The TV has a text for each code. `pc_full`, `key_items_full`, `gift_waiting` and `save_first` answer 409 for problems that the player can fix in the game.

Update the catalog before the supervisor. An older catalog reads at most 3864 bytes of the event list and answers `host_offline` for a longer one.

## Backups

The host keeps up to 50 backups per game in `save-backups/<game id>/`. At the limit it refuses changes that need another backup. Restore checks the backup digest and saves the current copy first if present.

## Recovery

Event launches require the battery file in the expected folder. RetroArch skips automatic overrides and keeps saves and states out of the ROM folder. A short or empty event save stays visible in Save backups. Launch returns `save_unsupported`. Restore can recover a damaged or missing save even when all 50 backup slots are full.

The list shows only complete backups with a matching digest. Battery files with incomplete metadata still count toward the limit.

Restore keeps up to five damaged copies per game in `damaged-<id>.srm` files. These copies use no backup slots. Once there are five, restore reuses an identical copy or replaces the oldest by modification time. It never removes normal backups.

Preview reserves the supervisor in memory. It creates no marker. It checks for an existing admission and checks the save again before returning the digest.

The CLI and supervisor use the same admission path beside the profile. Apply and restore lock `<profile>.edit` and link it to `<profile>.admission`. A session creates a directory there and puts its generation directory inside. Only one can claim that path.

After a crash the supervisor takes the edit lock and checks that both names refer to the same file. The next edit can take over the same marker. Both paths try to repair folder ownership and remove temporary files and leftover staging links. Folders owned by the profile user can have any group.

If cleanup fails, the host logs a warning without paths and still clears the edit marker after recovery. The CLI can still edit the main save. Apply and restore refuse unsafe folders. Recovery leaves live edits and session directories alone. A session marker still requires manual reconciliation.

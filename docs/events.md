# Pokémon events

## Platinum

The TV offers the Azure Flute for English Platinum. The host checks four bytes at ROM offset `0x0C`. GameTDB lists [CPUE](https://www.gametdb.com/DS/CPUE) and [CPUP](https://www.gametdb.com/DS/CPUP) as English. The save must also be English.

Keep this file under the library root. The host checks its SHA256 before importing.

```text
Pokémon Event Distributions/Community Packs/203 Azure Flute EUR (unofficial) (DPPt).nds
```

Save in the game and quit. Preview the event and confirm it with the returned digest. The first import copies `saves/nds/<stem>.srm` to `event-saves/nds/<stem>.srm` and edits the copy. Later imports and restores use only that copy.

Launch with `"save":"event"` to play the copy. Use `?save=event` to list or delete its checkpoints. Earlier checkpoints contain old battery data. Start from the save in the game and speak to the deliveryman in a Poké Mart.

## Emerald

The TV offers `aurora-ticket`, `mystic-ticket` and `old-sea-map` for English Emerald. The ROM must be in `roms/gba` with `BPEE` at offset `0xAC`. Keep the files below in the library. Each file must be 1420 bytes. The host checks its SHA256 before import.

```text
Pokémon Event Distributions/Event Files/Released/Gen 3/ENG/Wondercards/E - Item AuroraTicket (ENG) (UK).wc3
Pokémon Event Distributions/Event Files/Released/Gen 3/ENG/Wondercards/E - Item MysticTicket 2005 (ENG) (US).wc3
Pokémon Event Distributions/Community Packs/Old Sea Map ENG (unofficial) (E).wc3
```

Nintendo gave the Old Sea Map to Japanese Emerald only. The English file is the community card from [Gen3-WCTool 0.1f](https://github.com/projectpokemon/Gen3-WCTool/releases/tag/0.1f). It has text where the game expects a gift number. The import writes 1002, the Old Sea Map's number in pokeemerald, and the icon of Mew. Without that a collected map would block every later gift. The file itself stays as it is.

Save normally in the game and quit. Preview the ticket and confirm with the returned digest. The first import copies the 131072 byte save from `saves/mGBA/<stem>.srm` to `event-saves/mGBA/<stem>.srm`. Imports and restores change only the event copy.

Launch with `"save":"event"`. Load the save in the game. Skip old checkpoints. Go upstairs in any Pokémon Center. If you are already upstairs, leave and return. Talk to the delivery man and save after you collect the ticket. Collect each gift before adding another. A delivery script without a card also stops the import. The TV then shows the same message as for a waiting gift.

You can collect a ticket before clearing the game. Clear the game to sail. If Key Items is full, the card waits until you have room.

The host checks both slots before and after the edit. A slot without any sector signature counts as unused, as in the game. A damaged slot stops the import. The host replaces only the card, metadata, trainer IDs and delivery script in section 4 of the current slot. It updates that section's checksum. The game sets the flags when you play.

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

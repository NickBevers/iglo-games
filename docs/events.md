# Pokémon Platinum events

The TV offers the Azure Flute for English Platinum. The host checks four bytes at ROM offset `0x0C`. GameTDB lists [CPUE](https://www.gametdb.com/DS/CPUE) and [CPUP](https://www.gametdb.com/DS/CPUP) as English. The save must also be English.

Keep this file under the library root. The host checks its SHA256 before importing.

```text
Pokémon Event Distributions/Community Packs/203 Azure Flute EUR (unofficial) (DPPt).nds
```

Save in the game and quit. Preview the event and confirm it with the returned digest. The first import copies `saves/nds/<stem>.srm` to `event-saves/nds/<stem>.srm` and edits the copy. Later imports and restores use only that copy.

Launch with `"save":"event"` to play the copy. Use `?save=event` to list or delete its checkpoints. Earlier checkpoints contain old battery data. Start from the save in the game and speak to the deliveryman in a Poké Mart.

The host keeps up to 50 backups per game in `save-backups/<game id>/`. At the limit it refuses changes that need another backup. Restore checks the backup digest and saves the current copy first if present.

# Pokémon Platinum events

The TV offers the Azure Flute for English Platinum. The host checks four bytes at ROM offset `0x0C`. GameTDB lists [CPUE](https://www.gametdb.com/DS/CPUE) and [CPUP](https://www.gametdb.com/DS/CPUP) as English. The save must also be English.

Keep this file under the library root. The host checks its SHA256 before importing.

```text
Pokémon Event Distributions/Community Packs/203 Azure Flute EUR (unofficial) (DPPt).nds
```

Save in the game and quit. Preview the event and confirm it with the returned digest. The first import copies `saves/nds/<stem>.srm` to `event-saves/nds/<stem>.srm` and edits the copy. Later imports and restores use only that copy.

Launch with `"save":"event"` to play the copy. Use `?save=event` to list or delete its checkpoints. Earlier checkpoints contain old battery data. Start from the save in the game and speak to the deliveryman in a Poké Mart.

The host keeps up to 50 backups per game in `save-backups/<game id>/`. At the limit it refuses changes that need another backup. Restore checks the backup digest and saves the current copy first if present.

## Recovery

Event launches require the battery file in the expected folder. RetroArch skips automatic overrides and keeps saves and states out of the ROM folder. A short or empty event save stays visible in Save backups. Launch returns `save_unsupported`. Restore can recover a damaged or missing save even when all 50 backup slots are full.

The list shows only complete backups with a matching digest. Battery files with incomplete metadata still count toward the limit.

Restore keeps up to five damaged copies per game in `damaged-<id>.srm` files. These copies use no backup slots. Once there are five, restore reuses an identical copy or replaces the oldest by modification time. It never removes normal backups.

Preview reserves the supervisor in memory. It creates no marker. It checks for an existing admission and checks the save again before returning the digest.

The CLI and supervisor use the same admission path beside the profile. Apply and restore lock `<profile>.edit` and link it to `<profile>.admission`. A session creates a directory there and puts its generation directory inside. Only one can claim that path.

After a crash the supervisor takes the edit lock and checks that both names refer to the same file. The next edit can take over the same marker. Both paths try to repair folder ownership and remove temporary files and leftover staging links. Folders owned by the profile user can have any group.

If cleanup fails, the host logs a warning without paths and still clears the edit marker after recovery. The CLI can still edit the main save. Apply and restore refuse unsafe folders. Recovery leaves live edits and session directories alone. A session marker still requires manual reconciliation.

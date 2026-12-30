# Pokémon Platinum distribution import

The host CLI supports the English Azure Flute (event 203) from the English and European Gen IV Digiex pack. It extracts the known Mystery Gift from the distribution ROM and queues Poké Mart pickup in a raw 512 KiB English Platinum save. An imported save can be tested in a separate DS emulator. The direct runner uses the optional `melondsds_libretro.so` core for regular `.nds` and `.ids` cartridge files under `roms/nds`. It must be provisioned and tested separately. The Games disk cartridge releases can stay read only.

## Export and verify a trial copy

Close the emulator or use an exported copy. This command requires a destination that does not already exist. It leaves the source in place.

```sh
iglo-pokemon-gift -save "/path/to/Platinum.sav" \
  -azure-rom "/path/to/203 Azure Flute EUR (unofficial) (DPPt).nds" \
  -out "/path/to/Platinum-with-Azure.sav"
```

Open the edited copy as an in-game save and visit the Poké Mart deliveryman. Continue from an in-game save for the first load after import. A checkpoint made before import may restore the old state.

## Preview and apply to a managed profile

The [TV events](events.md) feature keeps a separate event save. The operator command below edits the named main save directly.

Once an NDS runner is separately provisioned and its save location is verified, start the game and use its in-game Save command at least once. After quitting, use its raw `<ROM filename without its extension>.srm` file in the profile’s `saves/nds` directory. For example, `Pokemon Platinum (USA).nds` uses `Pokemon Platinum (USA).srm`. Stop any other emulator using the profile and perform the import between launches. The helper uses the same exclusive admission marker as the direct launcher. An active or uncertain session blocks access.

```sh
iglo-pokemon-gift -profile "/path/to/Iglo game session" \
  -save-name "Pokemon Platinum (USA).srm" \
  -azure-rom "/path/to/203 Azure Flute EUR (unofficial) (DPPt).nds"
```

Preview prints a source digest. Rerun the same command with `-apply DIGEST` using the value from preview. The helper leaves a synced backup in the save directory before atomically replacing the original. It rejects a changed source, duplicate gift, incompatible save format or unknown distribution. Keep the backup until confirming the gift in the game.

Other generations, games and distributions need their own validated adapters. Save states are separate emulator snapshots. The utility edits the in-game save.

[melonDS DS core documentation and save formats](https://docs.libretro.com/library/melonds_ds/)

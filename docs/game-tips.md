# Extra content without an event

Two games need no save changes. Checked on 2026-12-30.

## Super Mario Advance 4: all 38 card levels

Start `Super Mario Advance 4 - Super Mario Bros. 3 (USA) (Rev 1) (Virtual Console)`. Its header says `AX4E`, revision 1. It is 8 MiB and has the levels and the code that loads them.

1. Go past the title screens to Select a File and choose Level Card.
2. On the World-e map, walk right to the round tile in the middle and press A.
3. Pick a level. Left and right change pages.

The game lists all 38 levels on a blank save. This includes the levels that were only sold in Japan and the three promotional ones. This was seen in mGBA 0.10.5 on a test machine, where Classic World 1-1 also started. It has not been tried on the TV.

The file named Switch Online holds the same levels in its second half, but its first half is the normal cartridge game. That code never loads them. The Virtual Console file has its own save, so progress from another version does not carry over.

An adapter that writes levels into a normal save was planned and then dropped. A normal save holds 32 card levels at most.

## Animal Crossing for GameCube: passwords

In your own town, talk to Tom Nook in his shop. Choose Other Things, then Say Code. Keep one pocket free. He accepts three gifts per play session. After that, save, quit and load again.

A password has 28 characters. Upper and lower case differ. The European game, `GAFP01`, treats them like this:

| Kind of password | European game |
| --- | --- |
| Made by another player for you | Works. It holds your player name and town name, so both must match exactly. |
| NES game prize or villager code | Works under the same rule. |
| Magazine code | Works for any player and town. The code sets the chance of getting the item, from 0% to 100%. |
| From an e-Reader card | Never works. The shop refuses every card code. |

So codes with names in them work only for that player and town. Magazine codes can be shared. The European game has no e-Reader support, so you cannot scan cards for designs or town tunes.

Source: ACreTeam/ac-decomp `986dce25` (2026-11-07), `src/actor/npc/ac_npc_shop_common.c` lines 331 to 424 and 1863 to 1875, built for `GAFP01_00`. The rules were read in the source and not tried in the game.

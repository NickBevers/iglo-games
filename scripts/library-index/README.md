# Private library index

Run `python3 library_index.py LISTS names.txt index.json` offline.
Use one exact name per line, such as `gba/Sky Pebble (USA).gba`.
The command prints the system, file count and game count for each served console.
It replaces the private index atomically with mode 0600. Keep it and the lists outside the repository.

Put libretro-database genre files in `LISTS/db/genre.<system>` and the No-Intro, Redump and serial lists in `LISTS` under names like `no-intro-Nintendo_-_Game_Boy_Advance.dat` (CC BY-SA 4.0).
Put MAME software lists such as `gba.xml` in `LISTS/mame` (CC0).
GameTDB files such as `Nintendo_-_GameCube.dat` go in `LISTS` and have no stated licence.
Missing lists leave the corresponding matches out.

As root, install the index for the service.

```sh
install -o root -g iglodirect -m 0640 index.json /etc/iglo-direct/library-index.json
```

The catalog service uses `-library-index /etc/iglo-direct/library-index.json`.
Reload it with `systemctl reload iglo-direct-catalog.service` after installing a new index.
If the index is missing, the service uses file names.

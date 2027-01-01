import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from library_index import build, parse, rank


class LibraryTest(unittest.TestCase):
    def test_build(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            names = folder / 'names.txt'
            output = folder / 'index.json'
            output.write_text('old')
            names.write_text('gba/Sky Pebble (USA).gba\ngba/Blue Stone (Japan).gba\n'
                             'gba/Sky Pebble (Beta).gba\ngba/Wind Tunnel (Sample).gba\n'
                             'gba/Mist Path (Japan).gba\nother/Ignored.bin\n')
            (folder / 'db').mkdir()
            (folder / 'db/genre.gba').write_text(
                '\ngame (\n comment "Sky Pebble (USA)"\n genre "Puzzle"\n)\n')
            (folder / 'no-intro-Nintendo_-_Game_Boy_Advance.dat').write_text(
                '\ngame (\n name "Sky Pebble (USA)"\n serial "ABCE"\n)\n'
                'game (\n name "Blue Stone (Japan)"\n serial "ABCJ"\n)\n')
            self.assertEqual(build(folder, names, output), [('gba', 5, 3)])
            self.assertEqual(output.stat().st_mode & 0o777, 0o600)
            data = output.read_bytes()
            doc = json.loads(data)
            self.assertEqual(doc['version'], 1)
            files = doc['systems']['gba']['files']
            first = files['Sky Pebble (USA).gba']
            self.assertEqual(first['c'], 'puzzle')
            self.assertEqual(first['n'], ['Blue Stone'])
            self.assertEqual(first['g'], files['Blue Stone (Japan).gba']['g'])
            self.assertEqual(first['g'], files['Sky Pebble (Beta).gba']['g'])
            self.assertEqual(files['Wind Tunnel (Sample).gba']['c'], 'extras')
            self.assertEqual(files['Mist Path (Japan).gba']['c'], 'japan')
            names.write_text('gba/invalid/path\n')
            with self.assertRaises(ValueError):
                build(folder, names, output)
            self.assertEqual(output.read_bytes(), data)

    def test_families(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            (folder / 'mame').mkdir()
            (folder / 'mame/gba.xml').write_text(
                '<software name="air"><description>Air Dot (USA)</description></software>'
                '<software name="sky" cloneof="air"><description>Sky Dot (Jpn)</description></software>'
                '<software name="new"><description>Air Dot (Euro)</description></software>')
            names = folder / 'names.txt'
            names.write_text('gba/Air Dot (USA).gba\ngba/Air Dot (Europe).gba\ngba/Sky Dot (Japan).gba\n')
            output = folder / 'index.json'
            self.assertEqual(build(folder, names, output), [('gba', 3, 2)])
            files = json.loads(output.read_bytes())['systems']['gba']['files']
            self.assertEqual(files['Air Dot (USA).gba']['g'], files['Sky Dot (Japan).gba']['g'])
            self.assertNotEqual(files['Air Dot (USA).gba']['g'], files['Air Dot (Europe).gba']['g'])

    def test_same_title(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            (folder / 'mame').mkdir()
            (folder / 'mame/nes.xml').write_text(
                '<software name="a"><description>Star Wars (USA)</description></software>'
                '<software name="b"><description>Star Wars (Japan, Namco)</description></software>')
            names = folder / 'names.txt'
            names.write_text('nes/Star Wars (USA).nes\nnes/Star Wars (Japan) (Namco).nes\n'
                             'nes/Star Wars (Japan) (Victor).nes\nnes/Final Fantasy III (Japan).nes\n'
                             'nes/Final Fantasy I, II (Japan).nes\nsnes/Sky Pebble (USA).sfc\n')
            output = folder / 'index.json'
            self.assertEqual(build(folder, names, output), [('snes', 1, 1), ('nes', 5, 4)])
            files = json.loads(output.read_bytes())['systems']['nes']['files']
            self.assertEqual(files['Star Wars (USA).nes']['g'], files['Star Wars (Japan) (Victor).nes']['g'])

    def test_default_release(self):
        for first, second in [
            ('X (USA)', 'X (USA) (Virtual Console)'),
            ('X (USA)', 'X (USA) (LodgeNet)'),
            ('X (USA)', 'X (USA) (Bonus Disc)'),
            ('X (USA)', 'X (USA) (Rev 9) (GameCube)'),
            ('X (World)', 'X (USA) (Demo)'),
            ('X (USA) (LodgeNet)', 'X (World)'),
            ('X (World) (Demo)', 'X (USA) (Pirate)'),
            ('X (World) (Pirate)', 'X (USA) [b]'),
        ]:
            with self.subTest(first=first, second=second):
                self.assertLess(rank(parse(first + '.gba')), rank(parse(second + '.gba')))

    def test_title(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            names = folder / 'names.txt'
            output = folder / 'index.json'
            names.write_text('gba/X (USA) (Rev 3) (Virtual Console).gba\ngba/The X (USA).gba\n')
            self.assertEqual(build(folder, names, output), [('gba', 2, 1)])
            files = json.loads(output.read_bytes())['systems']['gba']['files']
            self.assertEqual({f['t'] for f in files.values()}, {'The X'})

    def test_3ds(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            names = folder / 'names.txt'
            output = folder / 'index.json'
            names.write_text('3ds/Stone Rain (USA) (Kiosk Demo).3ds\n3ds/Fog Flower (USA).3DS\n3ds/Other.cci\n')
            self.assertEqual(build(folder, names, output), [('3ds', 2, 2)])
            files = json.loads(output.read_bytes())['systems']['3ds']['files']
            self.assertEqual(files['Stone Rain (USA) (Kiosk Demo).3ds']['c'], 'extras')

    def test_console_of_one_country(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            names = folder / 'names.txt'
            output = folder / 'index.json'
            names.write_text('fds/X (Japan).fds\nfds/Y (Japan) (Developer Card).fds\nfds/Z Dev Disk Lot - 1 (Japan).fds\nnes/X (Japan).nes\n')
            build(folder, names, output)
            systems = json.loads(output.read_bytes())['systems']
            self.assertEqual({n: f['c'] for n, f in systems['fds']['files'].items()},
                             {'X (Japan).fds': 'other', 'Y (Japan) (Developer Card).fds': 'extras',
                              'Z Dev Disk Lot - 1 (Japan).fds': 'extras'})
            self.assertEqual(systems['nes']['files']['X (Japan).nes']['c'], 'japan')

    def test_failures(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            names = folder / 'names.txt'
            output = folder / 'index.json'
            output.write_text('old')
            for data, message in [
                (None, 'Cannot read input or write output.'),
                ('', 'Empty names file.'),
                ('xyz/X.fds', 'No files to index.'),
                ('gba/X\u202e.gba', 'Invalid index input.'),
                ('Sky Pebble', 'Invalid index input.'),
            ]:
                if data is not None:
                    names.write_text(data)
                result = subprocess.run([sys.executable, Path(__file__).with_name('library_index.py'),
                                         folder, names, output], capture_output=True, text=True)
                self.assertEqual(result.returncode, 1)
                self.assertEqual(result.stdout, '')
                self.assertEqual(result.stderr, message + '\n')
                self.assertEqual(output.read_text(), 'old')

    def test_failed_sync_keeps_index(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            names = folder / 'names.txt'
            output = folder / 'index.json'
            names.write_text('gba/X (USA).gba')
            output.write_text('old')
            with patch('library_index.os.fsync', side_effect=OSError):
                with self.assertRaises(OSError):
                    build(folder, names, output)
            self.assertEqual(output.read_text(), 'old')
            self.assertEqual(set(folder.iterdir()), {names, output})

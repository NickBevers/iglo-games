#!/usr/bin/env python3
"""Build a private TV library index from local lists."""

import collections as C
import html
import json
import os
from pathlib import Path
import re
import sys
import tempfile
import unicodedata

SYSTEMS = ('gb', 'gbc', 'gba', 'nds', '3ds', 'n64', 'gc', 'snes', 'nes', 'fds')
LONG = {'gb': 'Game_Boy', 'gbc': 'Game_Boy_Color', 'gba': 'Game_Boy_Advance', 'nds': 'Nintendo_DS',
        '3ds': 'Nintendo_3DS', 'nes': 'Nintendo_Entertainment_System', 'fds': 'Family_Computer_Disk_System',
        'snes': 'Super_Nintendo_Entertainment_System', 'n64': 'Nintendo_64', 'gc': 'GameCube'}
GAMETDB = ('nds', 'gc')

REGIONS = {'usa': 'us', 'world': 'world', 'europe': 'eu', 'australia': 'en', 'united kingdom': 'en', 'uk': 'en',
           'canada': 'en', 'new zealand': 'en', 'ireland': 'en', 'japan': 'jp'}
OTHER = {'asia', 'taiwan', 'china', 'hong kong', 'korea', 'germany', 'france', 'spain', 'italy', 'netherlands', 'sweden',
         'russia', 'brazil', 'portugal', 'peru', 'unknown', 'scandinavia', 'denmark', 'norway', 'finland', 'greece',
         'poland', 'mexico', 'argentina', 'latin america', 'belgium', 'austria', 'switzerland', 'israel', 'turkey'}
EARLY = re.compile(r'^(Possible )?(Developer Card|National Tax Agency Demo|Beta|Proto(type)?|Demo|Sample|Kiosk|Tech Demo|Auto Demo|Taikenban Sample ROM|Debug|Program|'
                   r'Test Program|Wi-Fi Kiosk|Save Data|Promo|Earlier|Spaceworld)\b', re.I)
UNOFFICIAL = re.compile(r'^(Pirate|Aftermarket|Homebrew|Hack|GBA (Winter)?Jam|Extract|Multicart Rip)\b', re.I)
RERELEASE = re.compile(r'Virtual Console|Switch|Collection|Classic Mini|Evercade|Limited Run|Retro-Bit|Museum|Steam|NP$|'
                       r'Capcom Town|Classics|Animal Crossing|iam8bit|Digital|LodgeNet|FamicomBox|Not for Resale|'
                       r'Arcade|GameCube|e-Reader|Disk Writer|Wii|Alt|Club Nintendo|Piko|QUByte|Strictly Limited|Pokemon Box|'
                       r'Columbus Circle|Anthology|Project EGG|ModRetro|Disney Classic Games|Imagineer|Competition Cart', re.I)
LANG = re.compile(r'^[A-Z][a-z](-[A-Za-z]+)?([,+][A-Z][a-z](-[A-Za-z]+)?)*$')
DISC = re.compile(r'^(Disc|Disk|Side) ([0-9A-D]+)$', re.I)


def key(title):
    """The same key for every spelling of one title."""
    t = unicodedata.normalize('NFKD', title)
    t = ''.join(c for c in t if not unicodedata.combining(c)).lower()
    t = re.sub(r'^(.*?), (the|a|an|le|la|les|l\'|der|die|das|el|los|las|il)(?= - |: |$)', r'\2 \1', t)
    t = re.sub(r'^(the|a|an) (?=\S)', '', t)
    t = re.sub(r'\s(&|\+)\s', ' and ', t)
    return re.sub(r'[^\w]+', '', t) or t


def parse(name):
    stem = os.path.splitext(name)[0]
    bios = stem.startswith('[BIOS]')
    body = stem[6:].strip() if bios else stem
    title = re.split(r'\s[\(\[]', body, maxsplit=1)[0].strip() or stem
    tags = re.findall(r'[\(\[]([^\(\)\[\]]*)[\)\]]', body[len(title):])
    f = dict(name=name, stem=stem, title=title, tags=tags, bios=bios, disc=0, rev=(), langs=None, regions=[], re=False,
             early=False, unofficial=False, unl=False, bad='b' in tags, extra_tags=[])
    for t in tags:
        low = t.lower()
        parts = [p.strip() for p in low.split(',')]
        if not f['regions'] and all(p in REGIONS or p in OTHER for p in parts):
            f['regions'] = parts
        elif LANG.match(t):
            f['langs'] = re.split(r'[,+]', t)
        elif DISC.match(t):
            d = DISC.match(t)[2]
            f['disc'] = int(d) if d.isdigit() else ord(d[0].upper()) - 64
        elif re.match(r'^(rev|v)\s?[\d.]+\w?$', low) or re.match(r'^rev [a-z]$', low):
            f['rev'] = tuple(int(x) if x.isdigit() else ord(x) for x in re.findall(r'\d+|[a-z]$', low.replace('rev ', '')))
        elif low == 'unl':
            f['unl'] = True
        elif EARLY.match(t):
            f['early'] = True
            f['extra_tags'].append(t)
        elif UNOFFICIAL.match(t):
            f['unofficial'] = True
        else:
            f['re'] |= bool(RERELEASE.search(t))
            f['extra_tags'].append(t)
    f['early'] |= ' Dev Disk Lot ' in f['title']  # disks of a studio, each with its own number
    r = f['regions']
    if f['langs'] is not None:
        f['english'] = any(x.startswith('En') for x in f['langs'])
    else:
        f['english'] = any(REGIONS.get(p) in ('us', 'world', 'eu', 'en') for p in r)
    f['japanese'] = r == ['japan'] and not f['english']
    return f


def rank(f):
    """Lowest first. The first file of a game is its default version."""
    r = {REGIONS.get(p) for p in f['regions']}
    en = f['english']
    area = [en and 'us' in r, en and 'world' in r, en and 'eu' in r, en, True]
    return (f['bad'], f['unofficial'], f['early'], area.index(True), f['re'],
            [-x for x in f['rev']] + [1], f['disc'], len(f['tags']), f['name'])


def blocks(path):
    if os.path.exists(path):
        yield from ('\n' + Path(path).read_text(encoding='utf8')).split('\ngame (')[1:]


def field(b, k):
    m = re.search(r'\n\s*%s "?([^"\n]*)"?' % k, b)
    return m[1] if m else ''


def genres(folder, s):
    exact, titles = {}, {}
    sources = [folder / 'db' / f'genre.{s}']
    if s in GAMETDB:
        sources.append(folder / f'Nintendo_-_{LONG[s]}.dat')
    for source in sources:
        for block in blocks(source):
            name = field(block, 'comment') if source == sources[0] else field(block, 'name') or field(block, 'comment')
            genre = field(block, 'genre')
            if name and genre:
                exact.setdefault(name, genre)
                titles.setdefault(key(re.split(r'\s[([]', name, maxsplit=1)[0]), genre)
    return exact, titles


def code(s, serial):
    """The part of a serial that is the same in every region, or ''."""
    p = serial.upper().split('-')
    if s in ('gba', 'nds'):
        return p[0][:3] if len(p) == 1 and len(p[0]) == 4 else ''
    if s == 'gc':
        return p[2][:3] if len(p) > 2 and len(p[2]) == 4 else ''
    if s in ('nes', 'fds') or len(p) < 2:
        return ''           # the codes differ per region, so they prove nothing
    c = p[1]
    if len(c) < 2:
        return ''
    if len(c) == 4:
        return c[:3]
    if s == 'n64':
        return ''
    if len(c) == 3 and c[-1] == 'J' and s == 'gb':
        return c[:2]
    return c


def serials(folder, s):
    d = {}
    for p in (f'{folder}/no-intro-Nintendo_-_{LONG[s]}.dat', f'{folder}/redump-Nintendo_-_{LONG[s]}.dat', f'{folder}/serial-Nintendo_-_{LONG[s]}.dat'):
        for b in blocks(p):
            n = field(b, 'name') or field(b, 'comment')
            c = code(s, field(b, 'serial'))
            if n and c:
                d.setdefault(n, c)
    return d


MAME = {'gb': ['gameboy'], 'gbc': ['gbcolor'], 'gba': ['gba'], 'snes': ['snes'], 'n64': ['n64'], 'nes': ['nes', 'nes_ade'], 'fds': ['famicom_flop']}
AREA = {'euro': 'europe', 'jpn': 'japan', 'ger': 'germany', 'fra': 'france', 'spa': 'spain', 'ita': 'italy', 'aus': 'australia', 'kor': 'korea',
        'bra': 'brazil', 'tw': 'taiwan', 'chn': 'china', 'neth': 'netherlands', 'uk': 'united kingdom', 'swe': 'sweden'}


def families(folder, s):
    """stem -> family, where MAME says that sets are versions of one game.

    A file is found by its checksum, or else by title and region. The MAME
    lists keep NES carts as loose chips, so there only the name can match."""
    by_crc, by_name, by_title = {}, {}, C.defaultdict(set)
    for name in MAME.get(s, ()):
        source = folder / 'mame' / f'{name}.xml'
        if not source.exists():
            continue
        for m in re.finditer(r'<software name="([^"]+)"([^>]*)>(.*?)</software>', source.read_text(encoding='utf8'), re.S):
            parent = re.search(r'cloneof="([^"]+)"', m[2])
            fam = parent[1] if parent else m[1]
            for crc in re.findall(r'crc="([0-9a-f]+)"', m[3]):
                by_crc.setdefault(crc.upper().zfill(8), fam)
            d = html.unescape(re.search(r'<description>(.*?)</description>', m[3])[1])
            if re.search(r'pirate|bootleg|hack|prototype|demo|beta', d, re.I):
                continue
            t = key(re.split(r'\s[\(\[]', d, maxsplit=1)[0])
            for area in re.split(r',\s*', (re.search(r'\(([^)]*)\)', d) or ['', ''])[1].lower()):
                by_name.setdefault((t, AREA.get(area, area)), fam)
            by_title[t].add(fam)
    out = {}
    for b in blocks(f'{folder}/no-intro-Nintendo_-_{LONG[s]}.dat'):
        n = field(b, 'name')
        for crc in re.findall(r'crc ([0-9A-F]+)', b):
            if crc.zfill(8) in by_crc:
                out[n] = by_crc[crc.zfill(8)]
    def find(f):
        k = key(f['title'])
        hit = out.get(f['stem']) or next((by_name[k, r] for r in f['regions'] if (k, r) in by_name), '')
        return hit or (next(iter(by_title[k])) if len(by_title.get(k, ())) == 1 else '')
    return find


# Two games that carry one code in the lists. A person read all joins and split
# these. Each entry takes the named titles away from the rest of that code.
SPLIT = {
    ('gb', 'CN'): [['Spy vs Spy - Operation Boobytrap', 'Trappers Tengoku - Spy vs Spy']],
    ('gb', 'TK'): [['Yomihon Yumegoyomi - Tenjin Kaisen 2']],
    ('gbc', 'BCL'): [['Estpolis Denki - Yomigaeru Densetsu']],
    ('gbc', 'BGI'): [['Gaiamaster Duel - Card Attackers']],
    ('gbc', 'BGL'): [['Super Gals! Kotobuki Ran 2 - Miracle Getting']],
    ('gbc', 'BME'): [['Microsoft - The Best of Entertainment Pack']],
    ('gbc', 'BSO'): [['Sesame Street Sports']],
    ('gbc', 'BSU'): [['Ultimate Surfing']],
    ('gba', 'AQD'): [['Disney Princesas']],
    ('gba', 'ZMP'): [['GBA Jukebox']],
    ('gba', '2sadvpin'): [['Double Pack - Sonic Pinball Party & Sonic Battle']],
    ('gbc', 'tsurisn2'): [['Konchuu Hakase 2']],
    ('n64', 'CP2'): [['Pokemon Stadium (Japan)']],
    ('snes', 'WO'): [["Tony Meola's Sidekicks Soccer"]],
    ('snes', 'JM'): [["Pro Football '93"]],
    ('n64', 'NG5'): [['Ganbare Goemon - Dero Dero Douchuu Obake Tenkomori']],
    ('n64', 'NGM'): [['Mystical Ninja Starring Goemon']],
    ('snes', '28'): [['Mortal Kombat II']],
    ('snes', 'A3M'): [['Ultimate Mortal Kombat 3']],
    ('snes', 'A7P'): [['Super Puyo Puyo Tsuu Remix']],
    ('snes', 'A7S'): [['King of the Monsters 2']],
    ('snes', 'AF6'): [['Super Fire Pro Wrestling X Premium']],
    ('snes', 'AFP'): [['Honke Sankyo Fever 2 - Jikki Simulation'], ['Honke Sankyo Fever 3 - Jikki Simulation']],
    ('snes', 'AH8'): [['NHL 98']],
    ('snes', 'ASG'): [['PGA Tour 96']],
    ('snes', 'ASX'): [['Winter Gold']],
    ('snes', 'E3'): [["Hakunetsu Pro Yakyuu '94 - Ganba League 3"]],
    ('snes', 'FC'): [['Super F1 Circus Limited']],
    ('snes', 'G5'): [['Sengoku no Hasha - Tenkafubu e no Michi']],
    ('snes', 'HU'): [["Hebereke's Popoitto"]],
    ('snes', 'LV'): [['Lost Vikings 2', 'Lost Vikings II, The - Norse by Norsewest']],
    ('snes', 'PC'): [['Pachinko Wars II']],
    ('snes', 'PM'): [['Power Rangers']],
    ('snes', 'RB'): [['Rival Turf', 'Rushing Beat']],
    ('snes', 'SC'): [['SimCity 2000 - The Ultimate City Simulator']],
}
SPLIT = {k: [{t if ' (' in t else key(t) for t in p} for p in v] for k, v in SPLIT.items()}

# The same program with another hero, or another edition that a player looks for
# by its own name. The lists are right, but one tile would hide a game.
APART = {(s, key(t)) for s, l in {
    'gb': ['Hugo', 'The Real Ghostbusters', 'Garfield Labyrinth', 'Mickey Mouse', 'Mickey Mouse II', 'Mickey Mouse IV - Mahou no Labyrinth',
           'Agro Soar', 'Bamse', 'Baby T-Rex', "We're Back! - A Dinosaur's Story", 'McDonaldland'],
    'gbc': ['Elevator Action EX', 'Yogi Bear - Great Balloon Blast'], 'nes': ['Donald Duck', "Snoopy's Silly Sports Spectacular!"],
    'n64': ['Legend of Zelda, The - Ocarina of Time - Master Quest']}.items() for t in l}


# One title that MAME lists twice, though it is one game.
SAME = {(s, key(t)) for s, t in [
    ('gba', 'Megaman - Battle Network 3 - Blue Version'), ('gba', 'Megaman - Battle Network 3 - White Version'), ('gba', 'Silent Scope'),
    ('gba', 'Wakeboarding Unleashed Featuring Shaun Murray'), ('gba', 'Card e-Reader+'),
    ('nes', 'Final Fantasy III'), ('nes', 'Star Wars'), ('fds', 'Golf - Japan Course'), ('snes', 'JRA PAT'), ('snes', 'JRA PAT - Wide Taiouban')]}


# Another game with the same key. This tag, or its full title, tells it apart.
TAGGED = {(s, key(t)): tag for s, t, tag in [
    ('nes', 'Star Wars', 'Namco'), ('nes', 'Superman', 'Sunsoft'), ('nes', 'Tetris', 'Tengen'),
    ('nes', 'NHK Gakuen - Space School - Sansu 6 Nen', 'Ge'), ('snes', 'World Soccer', 'Proto'),
    ('nes', 'Final Fantasy III', 'Final Fantasy I, II')]}


def group(folder, s, names):
    by_stem, by_key = genres(folder, s)
    ser, family = serials(folder, s), families(folder, s)
    files = [parse(n) for n in names]
    retail = {key(f['title']) for f in files if not (f['early'] or f['unofficial'] or f['unl'] or f['bios'])}
    for f in files:
        f['serial'] = ser.get(f['stem'], '')
        k = key(f['title'])
        # Shops in the West sold some games without a licence, such as the
        # Tengen ones. The genre list knows them, so they count as games.
        west = any(REGIONS.get(p) in ('us', 'eu', 'en') for p in f['regions'])
        if f['unl'] and not (west and not f['unofficial'] and (f['stem'] in by_stem or k in by_key)):
            f['unofficial'] = True
        if f['unl'] and not f['unofficial'] and not f['early']:
            retail.add(k)
    # A node is one title with one game code. Files without a code come later.
    nodes, bare = C.defaultdict(list), []
    for f in files:
        k = key(f['title'])
        own = TAGGED.get((s, k)) in (f['title'], *f['tags'])
        if own:
            k += '#' + TAGGED[s, k]
        if f['bios']:
            k = 'bios:' + k
        elif f['unofficial'] and not (k in retail and f['re']):
            k = 'unofficial:' + k
        f['key'] = k
        plain = f['early'] or f['unofficial'] or f['bios'] or f['bad']
        c, m = ('', '') if plain or own else (f['serial'], family(f))
        ids = []
        for v in (c, m):
            for i, titles in enumerate(SPLIT.get((s, v), ()), 1):
                if k in titles or f['stem'] in titles:
                    v += f'#{i}'
            ids.append(v + '#' + k if v and (s, k) in APART else v)
        c, m = ids
        (nodes[k, c, m] if c or m else bare).append(f)
    parent = {n: n for n in nodes}
    def root(n):
        while parent[n] != n:
            n = parent[n]
        return n
    def names_in(r):
        """region -> titles, for all official files that hang under root r"""
        out = C.defaultdict(set)
        for n, fs in nodes.items():
            if root(n) == r:
                for f in fs:
                    for p in f['regions']:
                        out[p].add(n[0])
        return out
    def fams(r):
        return {n[2] for n in nodes if n[2] and root(n) == r}
    # 1. One game code is one game, whatever it is called. 2. MAME says so.
    for part in (1, 2):
        first = {}
        for n in sorted(nodes):
            if not n[part]:
                continue
            o = first.setdefault(n[part], n)
            a, b = root(o), root(n)
            if a == b:
                continue
            parent[b] = a
    # Keep separate families and conflicting names in the same region apart.
    first = {}
    for n in sorted(nodes):
        o = first.setdefault(n[0], n)
        a, b = root(o), root(n)
        if a != b:
            x, y = names_in(a), names_in(b)
            if any(not x[p] & y[p] for p in x.keys() & y.keys()) or fams(a) and fams(b) and (s, n[0]) not in SAME:
                continue
            parent[b] = a
    J = C.defaultdict(list)
    for n, fs in nodes.items():
        J[root(n)] += fs
    # Prefer the same region when several families share a title.
    at = C.defaultdict(list)
    for r, fs in J.items():
        for k in {f['key'] for f in fs}:
            at[k].append(r)
    for f in bare:
        rs = at.get(f['key'])
        if not rs:
            J[f['key'], ''].append(f)
            at[f['key']] = [(f['key'], '')]
        else:
            J[max(rs, key=lambda r: (any(set(f['regions']) & set(q['regions']) and q['key'] == f['key'] for q in J[r]), len(J[r])))].append(f)
    games = []
    for fs in J.values():
        fs.sort(key=rank)
        first = fs[0]
        good = [f for f in fs if not (f['early'] or f['unofficial'] or f['bios'] or f['bad'])]
        g = dict(files=fs, title=first['title'], names=list(dict.fromkeys(f['title'] for f in fs)))
        g['extra'] = not good
        # This console only came out in Japan, so there that says nothing.
        g['japan'] = s != 'fds' and bool(good) and all(f['japanese'] for f in good)
        votes = C.Counter(by_stem[f['stem']] for f in (good or fs) if f['stem'] in by_stem)
        g['genre'] = votes.most_common(1)[0][0] if votes else next(
            (by_key[key(n)] for n in g['names'] if key(n) in by_key), '')
        games.append(g)
    return games


STRATEGY = 'Strategy and simulation'
MAP = {
    'Platform': 'Platform', 'Action': 'Action', 'Adventure': 'Adventure', 'Role-playing (RPG)': 'Role playing',
    'Shooter': 'Shooting', "Shoot'em Up": 'Shooting', 'Lightgun Shooter': 'Shooting', 'Fighting': 'Fighting', "Beat'em Up": 'Fighting',
    'Racing': 'Racing', 'Sports': 'Sports', 'Sports with Animals': 'Sports', 'Hunting and Fishing': 'Sports',
    'Puzzle': 'Puzzle and board', 'Board': 'Puzzle and board', 'Card': 'Puzzle and board', 'Gambling': 'Puzzle and board',
    'Quiz': 'Puzzle and board', 'Thinking': 'Puzzle and board', 'Pinball': 'Puzzle and board', 'Casual Game': 'Puzzle and board',
    'Strategy': STRATEGY, 'Simulation': STRATEGY,
}


def category(genre):
    if not genre:
        return ''
    if genre in MAP:
        return MAP[genre]
    parts = [p.strip() for p in genre.split(' / ')]
    hits = [MAP.get(p) or MAP.get(p.capitalize()) for p in parts]
    hits = [h for h in hits if h]
    # Action comes first in nearly every GameTDB list. The next word says more.
    return next((h for h in hits if h != 'Action'), hits[0] if hits else '')


def shelf(g):
    if g['extra']:
        return 'Extras'
    if g['japan']:
        return 'Japan only'
    return category(g['genre']) or 'Other games'


def words(l):
    return ' and '.join([', '.join(l[:-1]), l[-1]] if len(l) > 1 else l)


TECH = re.compile(r'SGB|GB Compatible|NDSi Enhanced|Rumble Version|^MBC|^NP$|^Batteryless$')
NAMES = {'usa': 'USA', 'uk': 'United Kingdom'}
MONTHS = 'Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec'.split()


def label(f):
    """What a version is called on the TV: region first, then what sets it apart."""
    out = [words([NAMES.get(r, r.title()) for r in f['regions']]) or 'Unknown region']
    if f['rev'] or any(re.match(r'(?i)^(rev|v)[ \d.]', t) for t in f['tags']):
        t = next((t for t in f['tags'] if re.match(r'(?i)^(rev|v)\s?[\w.]+$', t)), '')
        out.append(re.sub(r'(?i)^rev ', 'revision ', re.sub(r'(?i)^v\s?(?=\d)', 'version ', t)))
    for t in f['tags']:
        d = re.match(r'^(\d{4})-(\d\d)-(\d\d)$', t)
        if d and 0 < int(d[2]) < 13:
            out.append(f'{int(d[3])} {MONTHS[int(d[2]) - 1]} {d[1]}')
        elif t == 'b':
            out.append('bad copy')
        elif t in f['extra_tags'] and not TECH.search(t) or UNOFFICIAL.match(t):
            out.append({'Proto': 'Prototype', 'Not for Resale': 'Not for sale'}.get(t, t).replace(' - ', ', '))
    return ', '.join(x for x in out if x)


def versions(g):
    """The versions of a game, default first. Discs of one version are one entry."""
    out = {}
    for f in g['files']:
        k = re.sub(r' \((Disc|Disk|Side) [0-9A-D]+\)', '', f['stem'], flags=re.I)
        v = out.setdefault(k, dict(files=[], label=label(f), f=f))
        v['files'].append(f['name'])
    out = list(out.values())
    for v in out:
        v['files'].sort()
    twins = C.Counter(v['label'] for v in out)
    for v in out:
        if twins[v['label']] > 1:
            f = v['f']
            more = ([f"{len(f['langs'])} languages" if len(f['langs']) > 1 else 'in ' + LANGS.get(f['langs'][0], f['langs'][0])] if f['langs'] else [])
            v['label'] += ''.join(', ' + m for m in more)
    twins = C.Counter(v['label'] for v in out)
    for v in out:
        if twins[v['label']] > 1:        # last resort: every tag as the file has it
            v['label'] = ', '.join(v['f']['tags']) or v['label']
    seen = C.Counter()
    for v in out:
        seen[v['label']] += 1
        if seen[v['label']] > 1:
            v['label'] += f", copy {seen[v['label']]}"
    return out


LANGS = {'En': 'English', 'Fr': 'French', 'De': 'German', 'Es': 'Spanish', 'It': 'Italian', 'Nl': 'Dutch', 'Ja': 'Japanese', 'Pt': 'Portuguese', 'Sv': 'Swedish', 'Ko': 'Korean', 'Zh': 'Chinese'}


IDS = {'Role playing': 'roleplaying', 'Puzzle and board': 'puzzle', STRATEGY: 'strategy',
       'Other games': 'other', 'Japan only': 'japan'}


class BuildError(ValueError):
    pass


def check(value, size=512):
    if (not value.strip() or len(value.encode()) > size or '\ufffd' in value
            or any(unicodedata.category(c) in ('Cc', 'Cf') for c in value)):
        raise ValueError


def build(folder, names, output):
    if not folder.is_dir():
        raise BuildError('Invalid lists directory.')
    inputs = C.defaultdict(set)
    with names.open(encoding='utf8') as lines:
        line_count = 0
        for line_count, line in enumerate(lines, 1):
            system, name = line.rstrip('\n').split('/', 1)
            if system not in SYSTEMS or system == '3ds' and not name.lower().endswith('.3ds'):
                continue
            check(name, 255)
            if '/' in name or '\\' in name or name in ('.', '..'):
                raise ValueError
            inputs[system].add(name)
        if not line_count:
            raise BuildError('Empty names file.')
    systems = {}
    counts = []
    for system in SYSTEMS:
        if not inputs[system]:
            continue
        files = {}
        games = group(folder, system, sorted(inputs[system]))
        for number, game in enumerate(games):
            title = game['title']
            category_name = shelf(game)
            category_id = IDS.get(category_name, category_name.lower())
            aliases = [n for n in game['names'] if n != title]
            for value in [title, *aliases]:
                check(value)
            for version in versions(game):
                check(version['label'])
                for name in version['files']:
                    files[name] = dict(g=str(number), t=title, c=category_id,
                                       l=version['label'], n=aliases)
        systems[system] = dict(files=files)
        counts.append((system, len(files), len(games)))
    if not any(system['files'] for system in systems.values()):
        raise BuildError('No files to index.')
    data = json.dumps(dict(version=1, systems=systems), ensure_ascii=False, separators=(',', ':')).encode()
    if len(data) > 8 << 20:
        raise BuildError('Index too large.')
    tmp = tempfile.NamedTemporaryFile(dir=output.parent, delete=False)
    try:
        with tmp:
            os.fchmod(tmp.fileno(), 0o600)
            tmp.write(data)
            tmp.flush()
            os.fsync(tmp.fileno())
        os.replace(tmp.name, output)
    except BaseException:
        Path(tmp.name).unlink(missing_ok=True)
        raise
    return counts


def main(args):
    if len(args) != 3:
        sys.exit('Expected three arguments.')
    try:
        for row in build(*map(Path, args)):
            print(*row, flush=True)
    except BuildError as error:
        sys.exit(str(error))
    except ValueError:
        sys.exit('Invalid index input.')
    except OSError:
        sys.exit('Cannot read input or write output.')
    except Exception:
        sys.exit('Index generation failed.')


if __name__ == '__main__':
    main(sys.argv[1:])

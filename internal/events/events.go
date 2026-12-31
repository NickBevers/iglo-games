// Package events pairs fixed distributions with save adapters.
package events

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/NickBevers/iglo-games/internal/emeraldgift"
	"github.com/NickBevers/iglo-games/internal/history"
	"github.com/NickBevers/iglo-games/internal/pokemongift"
	"github.com/NickBevers/iglo-games/internal/savefile"
)

var (
	ErrMissing     = errors.New("event_missing")
	ErrUnavailable = errors.New("events_unavailable")
	ErrPC          = errors.New("pc_full")
	ErrPocket      = errors.New("key_items_full")
	ErrWaiting     = errors.New("gift_waiting")
	ErrNormal      = errors.New("save_first")
	ID             = regexp.MustCompile("^[A-Za-z0-9-]{1,64}$")
	Digest         = regexp.MustCompile("^[0-9a-f]{64}$")
)

type Request struct{ Verb, Game, ID, Digest string }

func (q Request) Valid() bool {
	if !history.ValidID(q.Game) {
		return false
	}
	switch q.Verb {
	case "events", "backups":
		return q.ID == "" && q.Digest == ""
	case "preview", "restore":
		return ID.MatchString(q.ID) && q.Digest == ""
	case "apply":
		return ID.MatchString(q.ID) && Digest.MatchString(q.Digest)
	}
	return false
}

type Info struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Group  string `json:"group,omitempty"`
}
type List struct {
	Events    []Info `json:"events"`
	EventSave bool   `json:"event_save"`
}
type Preview struct {
	Digest  string   `json:"digest"`
	Title   string   `json:"title"`
	Changes []string `json:"changes"`
	Collect string   `json:"collect"`
}
type Applied struct {
	Collect string `json:"collect"`
	Backup  string `json:"backup_id"`
}
type Backups struct {
	Backups []savefile.Backup `json:"backups"`
}

type Adapter struct {
	Info
	Collect, Asset string
	Size           int
	Pokemon        *distribution
	Warnings       func([]byte) []string
	Apply          func([]byte, []byte) ([]byte, error)
}

const distributions = "Pokémon Event Distributions/"

const gen3 = "Event Files/Released/Gen 3/"
const cards = gen3 + "ENG/Wondercards/"
const ticketCollect = "Go upstairs in a Pokémon Center. Already there? Leave and return. Talk to the delivery man, get the ticket and save."

func IsTicket(id string) bool {
	for _, a := range fixed {
		if a.ID == id {
			return a.Group == "tickets"
		}
	}
	return false
}

const platinumCards = "Event Files/Released/Gen 4/Wondercards/ENG/"
const mart = "Talk to the delivery man in a Poké Mart. Already there? Leave and return. "

var platinumEvents = []Adapter{{
	Info:    Info{"azure-flute", "Azure Flute", "Enter the Hall of Fame and get the National Pokédex to use it at Spear Pillar.", ""},
	Collect: mart + "Play it one step up from the entrance.",
	Asset:   "Community Packs/203 Azure Flute EUR (unofficial) (DPPt).nds",
	Size:    pokemongift.AzureROMSize, Apply: pokemongift.ApplyAzureFlute,
}, {
	Info:    Info{"secret-key", "Secret Key", "Opens Rotom’s room in Eterna City’s Galactic building once Team Galactic leaves.", ""},
	Collect: mart + "Then check the top left wall on 1F.",
	Asset:   platinumCards + "017 Pt - Item Secret Key (NA) (ENG).wc4",
	Size:    pokemongift.CardSize, Apply: pokemongift.ApplySecretKey,
}, {
	Info:    Info{"member-card", "Member Card", "Opens Canalave’s Harbor Inn after the Hall of Fame, National Dex and Lunar Wing.", ""},
	Collect: mart + "Wake the boy in Canalave with a Lunar Wing.",
	Asset:   platinumCards + "018 Pt - Item Member Card (ENG).wc4",
	Size:    pokemongift.CardSize, Apply: pokemongift.ApplyMemberCard,
}, {
	Info:    Info{"oaks-letter", "Oak’s Letter", "Brings Professor Oak to Route 224 after the Hall of Fame and National Pokédex.", ""},
	Collect: mart + "See Professor Oak at the stone tablet.",
	Asset:   platinumCards + "020 Pt - Item Oak's Letter (ENG).wc4",
	Size:    pokemongift.CardSize, Apply: pokemongift.ApplyOaksLetter,
}}

var fixed = [...]Adapter{{
	Info:    Info{"aurora-ticket", "Aurora Ticket", "Queue the Aurora Ticket in English Pokémon Emerald.", "tickets"},
	Collect: ticketCollect, Asset: cards + "E - Item AuroraTicket (ENG) (UK).wc3",
	Size: emeraldgift.CardSize, Apply: emeraldgift.ApplyAurora, Warnings: emeraldgift.Warnings,
}, {
	Info:    Info{"mystic-ticket", "Mystic Ticket", "Queue the Mystic Ticket in English Pokémon Emerald.", "tickets"},
	Collect: ticketCollect, Asset: cards + "E - Item MysticTicket 2005 (ENG) (US).wc3",
	Size: emeraldgift.CardSize, Apply: emeraldgift.ApplyMystic, Warnings: emeraldgift.Warnings,
}, {
	Info:    Info{"old-sea-map", "Old Sea Map", "Queue a community Old Sea Map in English Pokémon Emerald.", "tickets"},
	Collect: strings.Replace(ticketCollect, "ticket", "map", 1), Asset: "Community Packs/Old Sea Map ENG (unofficial) (E).wc3",
	Size: emeraldgift.CardSize, Apply: emeraldgift.ApplySeaMap, Warnings: emeraldgift.Warnings,
}, {
	// LilycoveCity_Harbor/scripts.inc lines 12 and 101 to 105, same revision as ApplyEon.
	Info:    Info{"eon-ticket", "Eon Ticket", "Adds the Eon Ticket to Key Items at once. Enables travel to Southern Island.", "tickets"},
	Collect: "The ticket is in Key Items. Clear the game and show it to the ferry attendant at Lilycove Harbor.",
	Apply:   emeraldgift.ApplyEon,
}}

var registry = func() []Adapter {
	all := fixed[:]
	for i := range pokemon {
		p := &pokemon[i]
		group := "pokemon"
		if strings.HasPrefix(p.file, "Pokemon Box/") {
			group = "eggs"
		}
		all = append(all, Adapter{
			Info:    Info{p.id, p.title, fmt.Sprintf("Level %d. %s", p.level, p.detail), group},
			Collect: "Load the event save in the game. Open the PC to find your gift.",
			Asset:   gen3 + p.file, Size: emeraldgift.PK3Size, Pokemon: p,
		})
	}
	return all
}()

// The catalog and the host can run different versions. A fixed limit keeps a
// longer list readable for an older catalog.
const ListLimit = 64 << 10

// Each character takes at most six JSON bytes.
const PreviewLimit = 256 + 6*(60+4*100+120)
const BackupLimit = 32 + savefile.Limit*160

func text(s string, n int) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= n
}
func (a Adapter) valid() bool {
	groupOK := a.Group == "" || a.Group == "tickets" || a.Group == "pokemon" || a.Group == "eggs"
	return groupOK && ID.MatchString(a.ID) && text(a.Title, 60) && text(a.Detail, 80) && text(a.Collect, 120)
}

func directory(root *os.Root, dir string, checked map[string]bool) bool {
	if dir == "." {
		return true
	}
	if dir == "/" {
		return false
	}
	if ok, known := checked[dir]; known {
		return ok
	}
	if !directory(root, path.Dir(dir), checked) {
		return false
	}
	st, err := root.Lstat(dir)
	ok := err == nil && st.IsDir()
	if checked != nil {
		checked[dir] = ok
	}
	return ok
}

func regular(root *os.Root, name string) bool {
	if !directory(root, path.Dir(name), nil) {
		return false
	}
	st, err := root.Lstat(name)
	return err == nil && st.Mode().IsRegular()
}

func platinum(root *os.Root, rom string) bool {
	code := romCode(root, rom, "roms/nds", 0x0c)
	return code == "CPUE" || code == "CPUP"
}

func emerald(root *os.Root, rom string) bool {
	return romCode(root, rom, "roms/gba", 0xac) == "BPEE"
}

func romCode(root *os.Root, rom, folder string, offset int64) string {
	if path.Dir(rom) != folder || !regular(root, rom) {
		return ""
	}
	f, err := root.OpenFile(rom, syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	var code [4]byte
	_, err = f.ReadAt(code[:], offset)
	if err != nil {
		return ""
	}
	return string(code[:])
}

type Game struct {
	Store        savefile.Store
	library, rom string
}

func Open(library, profile, id, rom string) Game {
	name := path.Base(rom)
	store := savefile.Store{Profile: profile, Game: id, Name: strings.TrimSuffix(name, path.Ext(name)) + ".srm", Size: pokemongift.SaveSize}
	if path.Dir(rom) == "roms/gba" {
		store.Folder, store.Size = "mGBA", emeraldgift.SaveSize
	}
	return Game{store, library, rom}
}

func (g Game) adapters(root *os.Root) []Adapter {
	if emerald(root, g.rom) {
		return registry
	}
	if platinum(root, g.rom) {
		return platinumEvents
	}
	return nil
}

// Read each distribution directory once. Import rechecks the selected file.
func availableFiles(root *os.Root, dir string, checked map[string]bool) map[string]bool {
	if !directory(root, dir, checked) {
		return nil
	}
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return nil
	}
	files := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.Type().IsRegular() {
			files[entry.Name()] = true
		}
	}
	return files
}

func (g Game) List() (List, error) {
	list := List{Events: []Info{}}
	root, err := os.OpenRoot(g.library)
	if err != nil {
		return list, err
	}
	defer root.Close()
	all := g.adapters(root)
	list.EventSave = len(all) > 0 && g.Store.HasEvent()
	checked := map[string]bool{}
	dirs := map[string]map[string]bool{}
	for _, a := range all {
		if !a.valid() {
			return list, ErrUnavailable
		}
		if a.Asset == "" {
			list.Events = append(list.Events, a.Info)
			continue
		}
		name := distributions + a.Asset
		dir := path.Dir(name)
		if _, ok := dirs[dir]; !ok {
			dirs[dir] = availableFiles(root, dir, checked)
		}
		if dirs[dir][path.Base(name)] {
			list.Events = append(list.Events, a.Info)
		}
	}
	return list, nil
}

func (g Game) asset(id string) (Adapter, []byte, error) {
	root, err := os.OpenRoot(g.library)
	if err != nil {
		return Adapter{}, nil, err
	}
	defer root.Close()
	for _, a := range g.adapters(root) {
		name := distributions + a.Asset
		if a.ID != id {
			continue
		}
		if !a.valid() {
			return Adapter{}, nil, ErrUnavailable
		}
		if a.Asset == "" {
			return a, nil, nil
		}
		if !regular(root, name) {
			return Adapter{}, nil, ErrMissing
		}
		f, err := root.OpenFile(name, syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return Adapter{}, nil, err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, int64(a.Size)+1))
		if err != nil {
			return Adapter{}, nil, err
		}
		if len(b) != a.Size {
			if a.Pokemon != nil {
				return Adapter{}, nil, fmt.Errorf("%w: %w", ErrMissing, emeraldgift.ErrPokemon)
			}
			if IsTicket(id) {
				return Adapter{}, nil, fmt.Errorf("%w: %w", ErrMissing, emeraldgift.ErrCard)
			}
			return Adapter{}, nil, ErrMissing
		}
		return a, b, nil
	}
	for _, a := range registry {
		if a.ID == id {
			return Adapter{}, nil, fmt.Errorf("%w: %w", ErrMissing, emeraldgift.ErrROM)
		}
	}
	return Adapter{}, nil, ErrMissing
}

func (a Adapter) deliver(save, asset []byte) ([]byte, []string, error) {
	if p := a.Pokemon; p != nil {
		out, lines, err := emeraldgift.ApplyPokemon(save, asset, p.digest, p.level)
		return out, append([]string{a.Detail}, lines...), err
	}
	out, err := a.Apply(save, asset)
	if err != nil {
		return nil, nil, err
	}
	if a.Warnings != nil {
		return out, append([]string{a.Detail + " Start the event save, not a checkpoint."}, a.Warnings(save)...), nil
	}
	return out, []string{a.Detail, "Earlier checkpoints hold old save data. Start from your save in the game, not a checkpoint."}, nil
}

// refused gives a refusal the code that the TV has a text for.
func refused(refusal emeraldgift.Refusal) error {
	code := savefile.ErrUnsupported
	switch refusal {
	case emeraldgift.ErrCard, emeraldgift.ErrPokemon:
		code = ErrMissing
	case emeraldgift.ErrOwned, emeraldgift.ErrUsed, emeraldgift.ErrDuplicate:
		code = pokemongift.ErrApplied
	case emeraldgift.ErrFull:
		code = ErrPC
	case emeraldgift.ErrPocket:
		code = ErrPocket
	case emeraldgift.ErrWaiting, emeraldgift.ErrScript:
		code = ErrWaiting
	case emeraldgift.ErrNormal:
		code = ErrNormal
	}
	return fmt.Errorf("%w: %w", code, refusal)
}

// The caller holds admission through the final directory sync.
func (g Game) Import(id, expected string) (any, error) {
	a, asset, err := g.asset(id)
	if err != nil {
		return nil, err
	}
	old, err := g.Store.Read(true)
	first := errors.Is(err, savefile.ErrMissing)
	if first {
		old, err = g.Store.Read(false)
	}
	if err != nil {
		return nil, err
	}
	binding := fmt.Sprintf("%s:%s:%x:%t", old.Digest(), id, sha256.Sum256(asset), first)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(binding)))
	updated, changes, err := a.deliver(old.Data, asset)
	var refusal emeraldgift.Refusal
	if errors.As(err, &refusal) {
		if err = refused(refusal); errors.Is(err, ErrMissing) {
			return nil, err
		}
	}
	if errors.Is(err, pokemongift.ErrAsset) {
		return nil, ErrMissing
	}
	if expected != "" && digest != expected && !errors.Is(err, pokemongift.ErrApplied) {
		return nil, savefile.ErrChanged
	}
	if err != nil {
		return nil, err
	}
	if expected != "" {
		backup, err := g.Store.Replace(old, updated, id, "event")
		if errors.Is(err, savefile.ErrLimit) {
			return nil, ErrUnavailable
		}
		if err != nil {
			return nil, err
		}
		return Applied{a.Collect, backup}, nil
	}
	if !g.Store.Unchanged(old) || first && g.Store.HasEvent() {
		return nil, savefile.ErrChanged
	}
	if first {
		changes = append([]string{"Make an event copy. Your main save stays as it is."}, changes...)
	}
	if len(changes) > 4 {
		return nil, ErrUnavailable
	}
	for _, line := range changes {
		if !text(line, 100) {
			return nil, ErrUnavailable
		}
	}
	return Preview{digest, a.Title, changes, a.Collect}, nil
}

func (g Game) Supported() bool {
	root, err := os.OpenRoot(g.library)
	if err != nil {
		return false
	}
	defer root.Close()
	return len(g.adapters(root)) > 0
}

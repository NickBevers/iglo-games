// Package events pairs fixed distributions with save adapters.
package events

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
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
	Fits           func(*os.Root, string) bool
	Warnings       func([]byte) []string
	Apply          func([]byte, []byte) ([]byte, error)
}

const distributions = "Pokémon Event Distributions/"

const cards = "Event Files/Released/Gen 3/ENG/Wondercards/"
const ticketCollect = "Go upstairs in a Pokémon Center. Already there? Leave and return. Talk to the delivery man, get the ticket and save."

func IsTicket(id string) bool {
	return id == "aurora-ticket" || id == "mystic-ticket" || id == "old-sea-map"
}

var registry = [...]Adapter{{
	Info:    Info{"azure-flute", "Azure Flute", "Queue the Azure Flute Wonder Card in English Pokémon Platinum."},
	Collect: "Load your save in the game. Earlier checkpoints hold old data. Speak to the deliveryman in any Poké Mart.",
	Asset:   "Community Packs/203 Azure Flute EUR (unofficial) (DPPt).nds",
	Size:    pokemongift.AzureROMSize, Fits: platinum, Apply: pokemongift.ApplyAzureFlute,
}, {
	Info:    Info{"aurora-ticket", "Aurora Ticket", "Queue the Aurora Ticket in English Pokémon Emerald."},
	Collect: ticketCollect, Asset: cards + "E - Item AuroraTicket (ENG) (UK).wc3",
	Size: emeraldgift.CardSize, Fits: emerald, Apply: emeraldgift.ApplyAurora, Warnings: emeraldgift.Warnings,
}, {
	Info:    Info{"mystic-ticket", "Mystic Ticket", "Queue the Mystic Ticket in English Pokémon Emerald."},
	Collect: ticketCollect, Asset: cards + "E - Item MysticTicket 2005 (ENG) (US).wc3",
	Size: emeraldgift.CardSize, Fits: emerald, Apply: emeraldgift.ApplyMystic, Warnings: emeraldgift.Warnings,
}, {
	Info:    Info{"old-sea-map", "Old Sea Map", "Queue a community Old Sea Map in English Pokémon Emerald."},
	Collect: strings.Replace(ticketCollect, "ticket", "map", 1), Asset: "Community Packs/Old Sea Map ENG (unofficial) (E).wc3",
	Size: emeraldgift.CardSize, Fits: emerald, Apply: emeraldgift.ApplySeaMap, Warnings: emeraldgift.Warnings,
}}

// Each character takes at most six JSON bytes.
const ListLimit = 64 + len(registry)*(110+6*(60+80))
const PreviewLimit = 256 + 6*(60+4*100+120)
const BackupLimit = 32 + savefile.Limit*160

func text(s string, n int) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= n
}
func (a Adapter) valid() bool {
	return ID.MatchString(a.ID) && text(a.Title, 60) && text(a.Detail, 80) && text(a.Collect, 120)
}

func regular(root *os.Root, name string) bool {
	for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
		st, err := root.Lstat(parent)
		if err != nil || !st.IsDir() {
			return false
		}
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

func (g Game) List() (List, error) {
	list := List{Events: []Info{}}
	root, err := os.OpenRoot(g.library)
	if err != nil {
		return list, err
	}
	defer root.Close()
	for _, a := range registry {
		if !a.Fits(root, g.rom) {
			continue
		}
		list.EventSave = g.Store.HasEvent()
		if !a.valid() {
			return list, ErrUnavailable
		}
		if regular(root, distributions+a.Asset) {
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
	for _, a := range registry {
		name := distributions + a.Asset
		if a.ID != id {
			continue
		}
		if !a.Fits(root, g.rom) {
			if IsTicket(id) {
				return Adapter{}, nil, fmt.Errorf("%w: %w", ErrMissing, emeraldgift.ErrROM)
			}
			return Adapter{}, nil, ErrMissing
		}
		if !regular(root, name) {
			continue
		}
		if !a.valid() {
			return Adapter{}, nil, ErrUnavailable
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
			if IsTicket(id) {
				return Adapter{}, nil, fmt.Errorf("%w: %w", ErrMissing, emeraldgift.ErrCard)
			}
			return Adapter{}, nil, ErrMissing
		}
		return a, b, nil
	}
	return Adapter{}, nil, ErrMissing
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
	updated, err := a.Apply(old.Data, asset)
	var refusal emeraldgift.Refusal
	if errors.As(err, &refusal) {
		code := savefile.ErrUnsupported
		switch refusal {
		case emeraldgift.ErrCard:
			return nil, fmt.Errorf("%w: %w", ErrMissing, refusal)
		case emeraldgift.ErrOwned, emeraldgift.ErrUsed:
			code = pokemongift.ErrApplied
		}
		err = fmt.Errorf("%w: %w", code, refusal)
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
	changes := []string{}
	if first {
		changes = append(changes, "Make an event copy. Your main save stays as it is.")
	}
	if a.Warnings != nil {
		changes = append(changes, a.Detail+" Start the event save, not a checkpoint.")
		changes = append(changes, a.Warnings(old.Data)...)
	} else {
		changes = append(changes, a.Detail, "Earlier checkpoints hold old save data. Start from your save in the game, not a checkpoint.")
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
	for _, a := range registry {
		if a.Fits(root, g.rom) {
			return true
		}
	}
	return false
}

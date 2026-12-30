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
	Apply          func([]byte, []byte) ([]byte, error)
}

const distributions = "Pokémon Event Distributions/"

var registry = [...]Adapter{{
	Info:    Info{"azure-flute", "Azure Flute", "Queue the Azure Flute Wonder Card in English Pokémon Platinum."},
	Collect: "Load your save in the game. Earlier checkpoints hold old data. Speak to the deliveryman in any Poké Mart.",
	Asset:   "Community Packs/203 Azure Flute EUR (unofficial) (DPPt).nds",
	Size:    pokemongift.AzureROMSize, Fits: platinum, Apply: pokemongift.ApplyAzureFlute,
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
	if path.Dir(rom) != "roms/nds" || !regular(root, rom) {
		return false
	}
	f, err := root.OpenFile(rom, syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	var code [4]byte
	_, err = f.ReadAt(code[:], 0x0c)
	return err == nil && (string(code[:]) == "CPUE" || string(code[:]) == "CPUP")
}

type Game struct {
	Store        savefile.Store
	library, rom string
}

func Open(library, profile, id, rom string) Game {
	name := path.Base(rom)
	return Game{savefile.Store{Profile: profile, Game: id, Name: strings.TrimSuffix(name, path.Ext(name)) + ".srm", Size: pokemongift.SaveSize}, library, rom}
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
		if a.ID != id || !a.Fits(root, g.rom) || !regular(root, name) {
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
	changes = append(changes, a.Detail, "Earlier checkpoints hold old save data. Start from your save in the game, not a checkpoint.")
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

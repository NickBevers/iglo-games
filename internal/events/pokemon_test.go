package events

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/emeraldgift"
	"github.com/NickBevers/iglo-games/internal/savefile"
)

func TestDistributions(t *testing.T) {
	g := Open(t.TempDir(), t.TempDir(), "game", "roms/gba/Test.gba")
	put(t, g.library+"/"+g.rom, append(make([]byte, 0xac), "BPEE"...))
	ids, hashes := map[string]bool{}, map[string]bool{}
	for _, a := range registry {
		if !a.valid() || ids[a.ID] || strings.ToLower(a.ID) != a.ID {
			t.Fatal(a.ID)
		}
		ids[a.ID] = true
		if a.Asset != "" {
			put(t, g.library+"/"+distributions+a.Asset, make([]byte, a.Size))
		}
		if p := a.Pokemon; p != nil {
			if hashes[p.digest] || !Digest.MatchString(p.digest) || a.Size != 80 || p.level < 1 || p.level > 100 || !strings.HasPrefix(filepath.Base(p.file), "RSEFL - ") {
				t.Fatal(a.ID)
			}
			hashes[p.digest] = true
		}
	}
	list, err := g.List()
	if err != nil || len(list.Events) != 57 || len(list.Events) > 256 {
		t.Fatal(err, len(list.Events))
	}
	for i, a := range list.Events {
		want := "tickets"
		if i >= 4 {
			want = "pokemon"
		}
		if i >= 53 {
			want = "eggs"
		}
		if a.Group != want || a != registry[i+1].Info {
			t.Fatal(a)
		}
	}
	raw, err := json.Marshal(list)
	if err != nil || len(raw)+3 > ListLimit {
		t.Fatal(err, len(raw))
	}
	t.Logf("%d events, %d packet bytes, limit %d", len(list.Events), len(raw)+3, ListLimit)
}

func TestDirectImport(t *testing.T) {
	g := Open(t.TempDir(), t.TempDir(), "game", "roms/gba/Test.gba")
	put(t, g.library+"/"+g.rom, append(make([]byte, 0xac), "BPEE"...))
	le := binary.LittleEndian
	save := make([]byte, emeraldgift.SaveSize)
	for id := range 14 {
		sector := save[id*4096:]
		le.PutUint16(sector[0xff4:], uint16(id))
		le.PutUint32(sector[0xff8:], 0x08012025)
	}
	save[0xee1] = 255
	le.PutUint16(save[0xff6:], 0xff00)
	main := g.Store.Profile + "/saves/mGBA/Test.srm"
	put(t, main, save)
	p := &pokemon[0]
	original := p.digest
	t.Cleanup(func() { p.digest = original })
	pk := make([]byte, 80)
	pk[0], pk[4], pk[18], pk[19] = 11, 8, 2, 2
	le.PutUint16(pk[28:], 376)
	le.PutUint16(pk[32:], 376)
	put(t, g.library+"/"+distributions+gen3+p.file, pk)
	if _, err := g.Import(p.id, ""); !errors.Is(err, emeraldgift.ErrPokemon) {
		t.Fatal(err)
	}
	p.digest = fmt.Sprintf("%x", sha256.Sum256(pk))
	preview := func(id string) Preview {
		t.Helper()
		v, err := g.Import(id, "")
		if err != nil {
			t.Fatal(err)
		}
		review := v.(Preview)
		raw, err := json.Marshal(review)
		if err != nil || len(raw)+3 > PreviewLimit {
			t.Fatal(err, len(raw))
		}
		return review
	}
	apply := func(id, digest string) error {
		return savefile.Guard(g.Store.Profile, func() error { _, err := g.Import(id, digest); return err })
	}
	first := preview(p.id)
	if len(first.Changes) != 4 || !strings.Contains(first.Changes[2], "box 1, slot 1") || g.Store.HasEvent() {
		t.Fatal(first)
	}
	if err := apply("eon-ticket", preview("eon-ticket").Digest); err != nil {
		t.Fatal(err)
	}
	if err := apply(p.id, first.Digest); !errors.Is(err, savefile.ErrChanged) {
		t.Fatal(err)
	}
	if err := apply(p.id, preview(p.id).Digest); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Import(p.id, ""); !errors.Is(err, emeraldgift.ErrDuplicate) {
		t.Fatal(err)
	}
	if _, err := g.Import("eon-ticket", ""); !errors.Is(err, emeraldgift.ErrOwned) {
		t.Fatal(err)
	}
	if backups, err := g.Store.Backups(); err != nil || len(backups) != 2 {
		t.Fatal(err, len(backups))
	}
	if got, err := os.ReadFile(main); err != nil || !bytes.Equal(got, save) {
		t.Fatal("main save changed")
	}
}

// The TV sees only the code, so each problem that the player can fix has one.
func TestFixableRefusals(t *testing.T) {
	g := Open(t.TempDir(), t.TempDir(), "game", "roms/gba/Test.gba")
	put(t, g.library+"/"+g.rom, append(make([]byte, 0xac), "BPEE"...))
	le := binary.LittleEndian
	for _, tc := range []struct {
		change func(sector func(int) []byte)
		want   error
	}{
		{func(func(int) []byte) {}, nil},
		{func(s func(int) []byte) { s(0)[9] = 1 }, ErrNormal},
		{func(s func(int) []byte) {
			for i := 0x5d8; i < 0x650; i += 4 {
				le.PutUint16(s(1)[i:], 1)
			}
		}, ErrPocket},
	} {
		save := make([]byte, emeraldgift.SaveSize)
		sector := func(id int) []byte { return save[id*4096:][:4096] }
		sector(0)[0xee1] = 255
		tc.change(sector)
		for id := range 14 {
			s, end, sum := sector(id), 0xf80, uint32(0)
			switch id {
			case 0:
				end = 0xf2c
			case 4:
				end = 0xf08
			case 13:
				end = 0x7d0
			}
			for i := 0; i < end; i += 4 {
				sum += le.Uint32(s[i:])
			}
			le.PutUint16(s[0xff4:], uint16(id))
			le.PutUint16(s[0xff6:], uint16(sum)+uint16(sum>>16))
			le.PutUint32(s[0xff8:], 0x08012025)
		}
		put(t, g.Store.Profile+"/saves/mGBA/Test.srm", save)
		if _, err := g.Import("eon-ticket", ""); !errors.Is(err, tc.want) {
			t.Fatal(err, tc.want)
		}
	}
	for refusal, want := range map[emeraldgift.Refusal]error{
		emeraldgift.ErrFull: ErrPC, emeraldgift.ErrWaiting: ErrWaiting, emeraldgift.ErrScript: ErrWaiting,
		emeraldgift.ErrDamaged: savefile.ErrUnsupported,
	} {
		if err := refused(refusal); !errors.Is(err, want) || !errors.Is(err, refusal) {
			t.Fatal(err, want)
		}
	}
}

func TestPrivateDistributions(t *testing.T) {
	dir := os.Getenv("IGLO_EMERALD_CHECK")
	if dir == "" {
		t.Skip("set IGLO_EMERALD_CHECK to the local fixture root")
	}
	read := func(file string) []byte {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatalf("cannot read %s", file)
		}
		return data
	}
	save := read("warp/e.srm")
	before := bytes.Clone(save)
	total, eggs, warnings := 0, 0, 0
	for _, a := range registry {
		if a.Pokemon == nil {
			continue
		}
		pk := read("pk3/f/" + a.Pokemon.file)
		out, lines, err := a.deliver(save, pk)
		if err != nil || !bytes.Equal(before, save) {
			t.Fatal(a.ID, err)
		}
		if len(lines) > 3 {
			t.Fatal(a.ID)
		}
		for _, line := range lines {
			if !text(line, 100) {
				t.Fatal(a.ID)
			}
		}
		if len(lines) == 3 {
			warnings++
		}
		if a.Group == "eggs" {
			eggs++
		}
		if (a.Group == "eggs") != (pk[19]&4 != 0) {
			t.Fatal(a.ID)
		}
		if !bytes.Equal(decodeGift(t, before, out), pk) {
			t.Fatal(a.ID, "decode mismatch")
		}
		if _, _, err = a.deliver(out, pk); !errors.Is(err, emeraldgift.ErrDuplicate) {
			t.Fatal(a.ID, err)
		}
		total++
	}
	if total != 53 || eggs != 4 {
		t.Fatal(total, eggs)
	}
	if _, err := emeraldgift.ApplyEon(save, nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d decoded, %d eggs, %d duplicates refused, %d warnings, Eon passed", total, eggs, total, warnings)
}

// Locate the modified slot from sector footers. Read physical blocks in
// lexicographic order and undo the two XORs one byte at a time.
func decodeGift(t *testing.T, before, after []byte) []byte {
	t.Helper()
	le := binary.LittleEndian
	var result []byte
	for base := 0; base < 28*4096; base += 14 * 4096 {
		var old, pc [9 * 3968]byte
		for i := range 14 {
			off := base + i*4096
			id := int(le.Uint16(after[off+4084:]))
			if id < 5 || id > 13 {
				continue
			}
			copy(old[(id-5)*3968:], before[off:off+3968])
			copy(pc[(id-5)*3968:], after[off:off+3968])
		}
		for n := range 420 {
			start := 4 + n*80
			b := pc[start : start+80]
			if bytes.Equal(b, old[start:start+80]) {
				continue
			}
			if result != nil || old[start+19]&2 != 0 {
				t.Fatal("unexpected PC overwrite")
			}
			result = bytes.Clone(b)
			rank := int(le.Uint32(b) % 24)
			pool := "GAEM"
			for block, step := range []int{6, 2, 1, 1} {
				index := rank / step
				rank %= step
				dst := strings.IndexByte("GAEM", pool[index])
				pool = pool[:index] + pool[index+1:]
				for j := range 12 {
					result[32+12*dst+j] = b[32+12*block+j] ^ b[j%4] ^ b[4+j%4]
				}
			}
			var sum uint16
			for i := 32; i < 80; i += 2 {
				sum += le.Uint16(result[i:])
			}
			if sum != le.Uint16(result[28:]) {
				t.Fatal("invalid decoded checksum")
			}
		}
	}
	return result
}

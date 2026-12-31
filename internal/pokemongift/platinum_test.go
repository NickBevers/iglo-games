package pokemongift

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

var le = binary.LittleEndian

// Independent bit stream calculation for the expected image.
func referenceCRC(data []byte) uint16 {
	var sum uint16 = 0xffff
	for _, b := range data {
		for bit := byte(128); bit != 0; bit >>= 1 {
			feedback := (sum>>15 != 0) != (b&bit != 0)
			sum <<= 1
			if feedback {
				sum ^= 0x1021
			}
		}
	}
	return sum
}

func platinumFixture(active int) []byte {
	save := make([]byte, 0x80000)
	for _, base := range []int{0, 0x40000} {
		for id, block := range [][]byte{save[base:][:0xcf2c], save[base+0xcf2c:][:0x121e4]} {
			block[0x81] = 2
			footer := block[len(block)-20:]
			if base == active {
				footer[4] = 1
			}
			le.PutUint32(footer[8:], uint32(len(block)))
			le.PutUint32(footer[12:], 0x20060623)
			le.PutUint16(footer[16:], uint16(id))
			le.PutUint16(footer[18:], referenceCRC(block[:len(block)-20]))
		}
	}
	return save
}

func synthetic(d distribution) (distribution, []byte) {
	asset := make([]byte, d.size)
	card := asset[d.offset:][:856]
	for i := range card {
		card[i] = byte(i + int(d.id))
	}
	le.PutUint16(card, d.kind)
	le.PutUint16(card[336:], d.id)
	card[2] = 0xff
	d.digest = fmt.Sprintf("%x", sha256.Sum256(asset))
	return d, asset
}

func TestDistributions(t *testing.T) {
	for _, tc := range []struct {
		d      *distribution
		apply  func([]byte, []byte) ([]byte, error)
		digest string
	}{
		{&azure, ApplyAzureFlute, "81d96569838c875521ac308658e1e6b8ba2b8323593cd3f601f7efb1d1df4d41"},
		{&secret, ApplySecretKey, "d49751977a53aef547fe5dc3fa890b611b151134e9f840d5f7d5c2395b610b7e"},
		{&member, ApplyMemberCard, "83235f12adef400b57e7746fe0c33baf1d8715c12ad1aa1348ea4e88b988072d"},
		{&letter, ApplyOaksLetter, "667761c20ac0506280274af677d25b30b909475ec9d0fd58d4725c6bfe14de7f"},
	} {
		if tc.d.digest != tc.digest {
			t.Fatal(tc.d.id, "wrong digest")
		}
		d, asset := synthetic(*tc.d)
		tc.d.digest = d.digest
		_, err := tc.apply(platinumFixture(0), asset)
		tc.d.digest = tc.digest
		if err != nil {
			t.Fatal(d.id, err)
		}
	}
}

func TestAllOrders(t *testing.T) {
	for _, base := range []int{0, 0x40000} {
		var visit func([]byte, []distribution)
		visit = func(save []byte, left []distribution) {
			for i, event := range left {
				d, asset := synthetic(event)
				before, source := bytes.Clone(save), bytes.Clone(asset)
				got, err := d.apply(save, asset)
				if err != nil || !bytes.Equal(before, save) || !bytes.Equal(source, asset) {
					t.Fatal(base, d.id, err)
				}
				n := 4 - len(left)
				expected := before[base:]
				card := source[d.offset:][:856]
				if n < 3 {
					copy(expected[0xbde0+n*856:], card)
				}
				gift := expected[0xb5c0+n*260:]
				copy(gift, card[:260])
				gift[2] = 0xfc + byte(n)
				expected[0xb4c0+d.id/8] |= 1 << (d.id % 8)
				expected[0xb5bf] = 128
				expected[72] = 1
				le.PutUint16(expected[0xc7ec:], referenceCRC(expected[0xb4c0:0xc7ec]))
				le.PutUint16(expected[0xcf2a:], referenceCRC(expected[:0xcf18]))
				if !bytes.Equal(before, got) {
					t.Fatalf("image mismatch at partition %x gift %d card %d", base, n, d.id)
				}
				visit(got, append(left[:i:i], left[i+1:]...))
			}
		}
		visit(platinumFixture(base), []distribution{azure, secret, member, letter})
	}
}

func TestAzureLinks(t *testing.T) {
	d, asset := synthetic(member)
	for _, tc := range []struct{ slot, link, kind, id, next, want byte }{
		{0, 1, 10, 203, 0, 0}, {1, 2, 10, 203, 13, 1}, {2, 3, 10, 203, 0, 2},
		{1, 1, 10, 203, 0, 1}, {0, 1, 10, 203, 10, 1}, {0, 1, 10, 202, 0, 1}, {0, 1, 9, 203, 0, 1},
	} {
		save := platinumFixture(0)
		card := save[0xbde0+int(tc.slot)*856:]
		card[0], card[336] = tc.kind, tc.id
		if tc.slot < 2 {
			card[856] = tc.next
		}
		old := save[0xb5c0+6*260 : 0xbde0]
		old[0], old[2], old[260], old[262] = 13, 0xfc|tc.link, 10, 0xfc|tc.link
		want := bytes.Clone(old)
		want[262] = 0xfc | tc.want
		le.PutUint16(save[0xcf2a:], referenceCRC(save[:0xcf18]))
		out, err := d.apply(save, asset)
		if err != nil || !bytes.Equal(out[0xb5c0+6*260:0xbde0], want) || old[262] != 0xfc|tc.link {
			t.Fatal(tc, err)
		}
	}
}

func TestSlotTypes(t *testing.T) {
	d, asset := synthetic(secret)
	for _, kind := range []uint16{14, 15, 0xffff} {
		save := platinumFixture(0)
		for _, start := range []int{0xb5c0, 0xbde0} {
			le.PutUint16(save[start:], 13)
		}
		le.PutUint16(save[0xb5c0+260:], kind)
		le.PutUint16(save[0xbde0+856:], kind)
		le.PutUint16(save[0xcf2a:], referenceCRC(save[:0xcf18]))
		out, err := d.apply(save, asset)
		if err != nil || le.Uint16(out[0xb5c0:]) != 13 || le.Uint16(out[0xbde0:]) != 13 || le.Uint16(out[0xb5c0+260:]) != 12 || le.Uint16(out[0xbde0+856:]) != 12 {
			t.Fatal(kind, err)
		}
	}
}

func TestLoadCheck(t *testing.T) {
	d, asset := synthetic(secret)
	const backup = 0x40000
	const max = 0xffffffff
	// Negative counters mark an invalid block ID.
	for _, tc := range []struct {
		trainer, boxes [2]int64
		want           int
	}{
		{[2]int64{2, 1}, [2]int64{1, 1}, -1},
		{[2]int64{1, -1}, [2]int64{1, 2}, -1},
		{[2]int64{1, 2}, [2]int64{1, -1}, -1},
		{[2]int64{1, -1}, [2]int64{2, -1}, -1},
		{[2]int64{1, -1}, [2]int64{1, -1}, 0},
		{[2]int64{-1, 1}, [2]int64{-1, 1}, backup},
		{[2]int64{-1, 1}, [2]int64{1, -1}, backup},
		{[2]int64{1, 2}, [2]int64{2, 1}, backup},
		{[2]int64{max, 0}, [2]int64{0, -1}, backup},
		{[2]int64{0, max}, [2]int64{-1, 0}, 0},
		{[2]int64{1, max}, [2]int64{max, -1}, backup},
	} {
		save := platinumFixture(0)
		for end, counters := range map[int][2]int64{0xcf2c: tc.trainer, 0xcf2c + 0x121e4: tc.boxes} {
			for i, c := range counters {
				footer := save[i*backup+end-20:]
				if c < 0 {
					footer[16] ^= 1
				} else {
					le.PutUint32(footer, uint32(c))
				}
			}
		}
		out, err := d.apply(save, asset)
		if tc.want < 0 {
			if out != nil || !errors.Is(err, ErrUnsupported) {
				t.Fatal(tc, err)
			}
		} else if err != nil || out[tc.want+0xb5c0] != 12 || out[backup-tc.want+0xb5c0] != 0 {
			t.Fatal(tc, err)
		}
	}
}

func TestRefusals(t *testing.T) {
	save := platinumFixture(0)
	d, asset := synthetic(secret)
	reject := func(s, a []byte, want error) {
		t.Helper()
		before := bytes.Clone(s)
		if out, err := d.apply(s, a); out != nil || !errors.Is(err, want) || !bytes.Equal(s, before) {
			t.Fatal(want, err)
		}
	}
	reject(save, asset[:855], ErrAsset)
	reject(save[:100], asset, ErrUnsupported)
	for _, pos := range []int{0, 336, 855} {
		bad := bytes.Clone(asset)
		bad[pos]++
		reject(save, bad, ErrAsset)
		if pos != 855 {
			d.digest = fmt.Sprintf("%x", sha256.Sum256(bad))
			reject(save, bad, ErrAsset)
			d, asset = synthetic(secret)
		}
	}
	if _, err := ApplyAzureFlute(save, make([]byte, AzureROMSize)); !errors.Is(err, ErrAsset) {
		t.Fatal(err)
	}
	for _, offset := range []int{0, 0xcf2c} {
		bad := bytes.Clone(save)
		bad[offset]++
		bad[offset+0x40000]++
		reject(bad, asset, ErrUnsupported)
	}
	for _, tc := range []struct {
		offset int
		value  byte
		want   error
	}{
		{0x81, 3, ErrUnsupported}, {0xb4c2, 2, ErrApplied}, {0xb5c0 + 7*260, 12, ErrApplied}, {0xbde0 + 856, 12, ErrApplied}, {0xbde0 + 336, 17, ErrApplied}, {0, 0, ErrSlotsFull},
	} {
		b := bytes.Clone(save)
		b[0xbde0] = 1
		b[tc.offset] = tc.value
		if tc.want == ErrSlotsFull {
			for i := range 8 {
				b[0xb5c0+i*260] = 1
			}
		}
		le.PutUint16(b[0xcf2a:], referenceCRC(b[:0xcf18]))
		reject(b, asset, tc.want)
	}
	for item, event := range map[uint16]distribution{455: azure, 467: secret, 454: member, 452: letter} {
		d, asset = synthetic(event)
		b := bytes.Clone(save)
		le.PutUint32(b[0x8c4+49*4:], 65536+uint32(item))
		le.PutUint16(b[0xcf2a:], referenceCRC(b[:0xcf18]))
		reject(b, asset, ErrApplied)
	}
}

func TestPlatinumCheck(t *testing.T) {
	root := os.Getenv("IGLO_PLATINUM_CHECK")
	if root == "" {
		t.Skip("set IGLO_PLATINUM_CHECK to the local fixture root")
	}
	read := func(name string) []byte {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal("cannot read fixture")
		}
		return data
	}
	files, _ := filepath.Glob(filepath.Join(root, "*.srm"))
	var save []byte
	gameName := regexp.MustCompile(`^[a-z]+[.]srm$`)
	for _, file := range files {
		if gameName.MatchString(filepath.Base(file)) {
			if save != nil {
				t.Fatal("ambiguous game save")
			}
			save = read(file)
		}
	}
	if len(save) != SaveSize {
		t.Fatal("missing game save")
	}
	base, err := activeBlock(save, 0, generalSize)
	if err != nil {
		t.Fatal(err)
	}
	before := bytes.Clone(save)
	assets := map[string][]byte{}
	files, _ = filepath.Glob(filepath.Join(root, "*", "*.wc4"))
	for _, file := range files {
		a := read(file)
		assets[fmt.Sprintf("%x", sha256.Sum256(a))] = a
	}
	for _, d := range []distribution{secret, member, letter} {
		old := bytes.Clone(save)
		out, err := d.apply(save, assets[d.digest])
		if err != nil || !bytes.Equal(old, save) {
			t.Fatal(d.id, err)
		}
		save = out
	}
	b := save[base:]
	before[base+0xb5c2] &^= 3
	if !bytes.Equal(before[base+0xb5c0:][:260], b[0xb5c0:][:260]) || !bytes.Equal(before[base+0xbde0:][:856], b[0xbde0:][:856]) {
		t.Fatal("existing gift changed")
	}
	for i, d := range []distribution{azure, secret, member, letter} {
		gift := b[0xb5c0+i*260:]
		if le.Uint16(gift) != d.kind || int(gift[2]&3) != i || b[0xb4c0+d.id/8]&(1<<(d.id%8)) == 0 {
			t.Fatal("gift", d.id)
		}
		if i < 3 && le.Uint16(b[0xbde0+i*856+336:]) != d.id {
			t.Fatal("card", d.id)
		}
	}
	if referenceCRC(b[0xb4c0:0xc7ec]) != le.Uint16(b[0xc7ec:]) || referenceCRC(b[:0xcf18]) != le.Uint16(b[0xcf2a:]) {
		t.Fatal("invalid checksums")
	}
}

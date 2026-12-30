package emeraldgift

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func hashPK(pk []byte) string { return fmt.Sprintf("%x", sha256.Sum256(pk)) }

func specimen(pid uint32, egg bool) []byte {
	b := make([]byte, 80)
	le.PutUint32(b, pid)
	le.PutUint32(b[4:], 0x1234abcd)
	b[18], b[19], b[20], b[21], b[27] = 2, 2, 7, 255, 9
	for i := 32; i < 80; i++ {
		b[i] = byte(i * 3)
	}
	le.PutUint16(b[32:], 410)
	b[75] = 0
	if egg {
		b[18], b[19], b[75] = 1, 6, 64
	}
	var sum uint16
	for i := 32; i < 80; i += 2 {
		sum += le.Uint16(b[i:])
	}
	le.PutUint16(b[28:], sum)
	return b
}

// Enumerate physical order lexicographically, independently of GetSubstruct.
func referenceBox(pk []byte) []byte {
	out := bytes.Clone(pk[:32])
	pool := []int{0, 1, 2, 3}
	n := int(le.Uint32(pk) % 24)
	for _, factor := range []int{6, 2, 1, 1} {
		i := n / factor
		n %= factor
		start := 32 + 12*pool[i]
		out = append(out, pk[start:start+12]...)
		pool = append(pool[:i], pool[i+1:]...)
	}
	for i := 32; i < 80; i++ {
		out[i] ^= pk[i%4] ^ pk[4+i%4]
	}
	return out
}

func TestOrders(t *testing.T) {
	for pid := range uint32(24) {
		pk := specimen(pid, false)
		if !bytes.Equal(encode(pk), referenceBox(pk)) {
			t.Fatal(pid)
		}
	}
}

func TestPCBoundary(t *testing.T) {
	for r := range 14 {
		save := build(r, 7, 8)
		sector := func(b []byte, id int) []byte { return b[((r+id)%14)*4096:][:4096] }
		pc := sector(save, 5)
		pc[0] = 1
		for n := 30; n < 49; n++ {
			pc[4+80*n+19] = 2
		}
		seal(pc, 5)
		for _, egg := range []bool{false, true} {
			pk := specimen(uint32(24+r), egg)
			before, want := bytes.Clone(save), bytes.Clone(save)
			out, lines, err := ApplyPokemon(save, pk, hashPK(pk), 70)
			if err != nil || !bytes.Equal(before, save) || !strings.Contains(lines[0], "box 2, slot 20") || (len(lines) == 1) != egg {
				t.Fatal(r, err, lines)
			}
			box := referenceBox(pk)
			copy(sector(want, 5)[3924:], box[:44])
			copy(sector(want, 6), box[44:])
			if !egg {
				for _, loc := range [][2]int{{0, 0x28}, {0, 0x5c}, {1, 0x988}, {4, 0xca4}} {
					sector(want, loc[0])[loc[1]+48] |= 2
				}
				// The specimen has ribbons, which show the ribbon screen.
				sector(want, 2)[0x2f0+0x89b/8] |= 1 << (0x89b % 8)
			}
			for id := range 14 {
				seal(sector(want, id), id)
			}
			if !bytes.Equal(out, want) {
				t.Fatalf("unexpected edit at rotation %d egg %t", r, egg)
			}
			if _, _, err = ApplyPokemon(out, pk, hashPK(pk), 70); err != ErrDuplicate {
				t.Fatal(err)
			}
		}
	}
}

func TestRibbon(t *testing.T) {
	for _, tc := range []struct {
		word uint32
		egg  bool
		want bool
	}{{1 << 15, false, true}, {1 << 26, false, true}, {1 << 27, false, false}, {1 << 31, false, false}, {1 << 15, true, false}} {
		pk := specimen(3, tc.egg)
		le.PutUint32(pk[76:], tc.word)
		le.PutUint16(pk[28:], 0)
		var sum uint16
		for i := 32; i < 80; i += 2 {
			sum += le.Uint16(pk[i:])
		}
		le.PutUint16(pk[28:], sum)
		out, _, err := ApplyPokemon(build(0, 2), pk, hashPK(pk), 5)
		if err != nil || (out[0x2000+0x2f0+0x89b/8]&(1<<(0x89b%8)) != 0) != tc.want {
			t.Fatalf("%#x egg %t: %v", tc.word, tc.egg, err)
		}
	}
}

func TestLastSlotEgg(t *testing.T) {
	b := build(0, 2)
	b[0x5000] = 13
	seal(b[0x5000:], 5)
	for n := 390; n < 419; n++ {
		off := 4 + 80*n + 19
		b[(5+off/3968)*4096+off%3968] = 2
	}
	b[13*4096+0x720] = 0 // Remove the fixture marker from the last slot.
	seal(b[12*4096:], 12)
	seal(b[13*4096:], 13)
	pk := specimen(18, true)
	out, lines, err := ApplyPokemon(b, pk, hashPK(pk), 5)
	want := bytes.Clone(b)
	copy(want[13*4096+0x6f4:], referenceBox(pk))
	seal(want[13*4096:], 13)
	if err != nil || !bytes.Equal(want, out) || !strings.Contains(lines[0], "box 14, slot 30") {
		t.Fatal(err, lines)
	}
}

func TestPCRefusals(t *testing.T) {
	pk := specimen(22, false)
	check := func(b []byte, want error) {
		t.Helper()
		if _, _, err := ApplyPokemon(b, pk, hashPK(pk), 70); err != want {
			t.Fatal(err, want)
		}
	}
	for i := range 28 {
		b := build(4, 7, 8)
		b[i*4096+2] ^= 1
		check(b, ErrDamaged)
		if _, err := ApplyEon(b, nil); err != ErrDamaged {
			t.Fatal(err)
		}
	}
	b := build(0, 2)
	b[0x1234] = 1
	copy(b[0x1238:], referenceBox(pk))
	seal(b[4096:], 1)
	check(b, ErrDuplicate)
	b = build(0, 2)
	b[0x5000] = 14
	seal(b[0x5000:], 5)
	check(b, ErrDamaged)
	b[0x5000] = 13
	for n := range 420 {
		i := 4 + 80*n + 19
		b[(5+i/3968)*4096+i%3968] = 2
	}
	for id := 5; id <= 13; id++ {
		seal(b[id*4096:], id)
	}
	check(b, ErrFull)
	b[0x5017] = 0
	seal(b[0x5000:], 5)
	_, lines, err := ApplyPokemon(b, pk, hashPK(pk), 70)
	if err != nil || !strings.Contains(lines[0], "box 1, slot 1") {
		t.Fatal(lines, err)
	}
	if _, _, err = ApplyPokemon(b, pk, "", 70); err != ErrPokemon {
		t.Fatal(err)
	}
	for _, i := range []int{19, 28, 40, 75} {
		pk[i] ^= 1
		check(b, ErrPokemon)
		pk[i] ^= 1
	}
}

func TestObedience(t *testing.T) {
	pk := specimen(23, false)
	for badge, cap := range map[int]int{0: 10, 0x868: 30, 0x86a: 50, 0x86c: 70, 0x86e: 100} {
		b := build(0, 2)
		if badge != 0 {
			setFlag(b, badge)
		}
		for _, level := range []int{cap, min(100, cap+1)} {
			_, lines, err := ApplyPokemon(b, pk, hashPK(pk), level)
			if err != nil || (len(lines) == 2) != (level > cap) {
				t.Fatal(badge, level, err, lines)
			}
		}
	}
	b := build(0, 2)
	copy(b[10:], pk[4:8])
	for _, same := range []bool{false, true} {
		if same {
			copy(b, pk[20:22])
		}
		seal(b, 0)
		_, lines, err := ApplyPokemon(b, pk, hashPK(pk), 70)
		if err != nil || (len(lines) == 1) != same {
			t.Fatal(err, lines)
		}
	}
}

func TestEon(t *testing.T) {
	b := build(0, 2)
	le.PutUint32(b[0xac:], 0x1234abcd)
	b[0x15d8] = 3
	seal(b, 0)
	seal(b[4096:], 1)
	want := bytes.Clone(b)
	le.PutUint16(want[0x15dc:], 275)
	le.PutUint16(want[0x15de:], 0xabcc)
	seal(want[4096:], 1)
	setFlag(want, 0x8b3)
	out, err := ApplyEon(b, nil)
	if err != nil || !bytes.Equal(out, want) || b[0x15dc] != 0 {
		t.Fatal(err)
	}
	check := func(b []byte, want error) {
		t.Helper()
		if _, err := ApplyEon(b, nil); err != want {
			t.Fatal(err, want)
		}
	}
	for f, want := range map[int]error{0x8b3: ErrOwned, 0x1c8: ErrUsed, 0x1c9: ErrUsed, 0xce: nil} {
		b := build(0, 2)
		setFlag(b, f)
		check(b, want)
	}
	for _, pos := range []int{0x1498, 0x1560, 0x164c} {
		b := build(0, 2)
		le.PutUint16(b[pos:], 275)
		seal(b[4096:], 1)
		check(b, ErrOwned)
	}
	for i := 0x15d8; i < 0x1650; i += 4 {
		b[i] = 1
	}
	seal(b[4096:], 1)
	check(b, ErrPocket)
}

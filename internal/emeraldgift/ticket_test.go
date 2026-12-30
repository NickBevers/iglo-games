package emeraldgift

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"
)

func synthetic(tk ticket) (ticket, []byte) {
	w := make([]byte, CardSize)
	le.PutUint16(w[4:], tk.id)
	w[0x150], w[0x178] = 17, 23
	le.PutUint32(w[0x1a4:], 0xffffff33)
	le.PutUint32(w, crc(w[4:0x150]))
	le.PutUint32(w[0x1a0:], crc(w[0x1a4:]))
	tk.digest = fmt.Sprintf("%x", sha256.Sum256(w))
	return tk, w
}

func seal(data []byte, id int) {
	var sum uint32
	end := [14]int{0xf2c, 0xf80, 0xf80, 0xf80, 0xf08, 0xf80, 0xf80, 0xf80, 0xf80, 0xf80, 0xf80, 0xf80, 0xf80, 0x7d0}[id]
	for i := 0; i < end; i += 4 {
		sum += le.Uint32(data[i:])
	}
	le.PutUint16(data[0xff6:], uint16(sum+sum>>16))
}

func build(rotation int, counters ...uint32) []byte {
	b := bytes.Repeat([]byte{255}, SaveSize)
	for _, c := range counters {
		for id := range 14 {
			pos := int(c%2)*14 + (rotation+id)%14
			d := b[pos*4096:][:4096]
			clear(d)
			d[0x720] = byte(id + 1)
			if id == 0 {
				d[0xee1] = 255
			}
			if id == 4 {
				d[0x6e4], d[0x3ac] = 44, 66
			}
			le.PutUint16(d[0xff4:], uint16(id))
			le.PutUint32(d[0xff8:], 0x08012025)
			le.PutUint32(d[0xffc:], c)
			seal(d, id)
		}
	}
	return b
}

func TestRotations(t *testing.T) {
	tk, w := synthetic(aurora)
	for r := range 14 {
		for _, c := range [][]uint32{{7, 8}, {6, 7}, {0xffffffff, 0}, {1}, {2}} {
			save := build(r, c...)
			want := bytes.Clone(save)
			out, err := tk.apply(save, w)
			if err != nil || !bytes.Equal(save, want) {
				t.Fatalf("rotation %d counters %v: %v", r, c, err)
			}
			d := want[(int(c[len(c)-1]%2)*14+(r+4)%14)*4096:]
			copy(d[0x56c:], w[:0x150])
			copy(d[0x6bc:], w[0x150:0x178])
			copy(d[0x6f0:], w[0x178:0x1a0])
			copy(d[0x8a8:], w[0x1a0:])
			seal(d, 4)
			if !bytes.Equal(out, want) {
				t.Fatalf("unexpected edit at rotation %d counters %v", r, c)
			}
		}
	}
}

func TestBadSlots(t *testing.T) {
	tk, w := synthetic(mystic)
	check := func(b []byte, want error) {
		t.Helper()
		if _, err := tk.apply(b, w); !errors.Is(err, want) {
			t.Fatal(err, want)
		}
	}
	check(build(0), ErrEmpty)
	check(make([]byte, SaveSize-1), ErrSize)
	for i := range 28 {
		b := build(3, 8, 7)
		b[i*4096+50] ^= 1
		check(b, ErrDamaged)
	}
	for _, offset := range []int{0xff4, 0xff8, 0xffc} {
		b := build(0, 2)
		b[offset] ^= 1
		check(b, ErrDamaged)
	}
	// The game calls a slot empty when no sector has the signature.
	for n, c := range []uint32{2, 1} {
		other := (1 - n) * slotSize
		b := build(0, c)
		b[other+7] ^= 1
		check(b, nil)
		clear(b[other:][:slotSize])
		check(b, nil)
		le.PutUint32(b[other+3*sectorSize+0xff8:], signature)
		check(b, ErrDamaged)
	}
}

func setFlag(b []byte, f int) {
	b[0x2000+0x2f0+f/8] |= 1 << (f % 8)
	seal(b[0x2000:], 2)
}

func TestRefusals(t *testing.T) {
	for _, ticket := range []ticket{aurora, mystic, seaMap} {
		tk, w := synthetic(ticket)
		check := func(b []byte, want error) {
			t.Helper()
			if _, err := tk.apply(b, w); !errors.Is(err, want) {
				t.Fatal(err, want)
			}
		}
		if _, err := ticket.apply(build(0, 2), w); err != ErrCard {
			t.Fatal("unrecognized hash", err)
		}
		for _, test := range []struct {
			offset int
			value  uint16
			want   error
		}{
			{0xac, 1, ErrGame}, {0xee1, 0, ErrGame}, {9, 1, ErrNormal}, {0x252a, 1, ErrNormal},
			{0x1498, tk.item, ErrOwned}, {0x1560, tk.item, ErrOwned}, {0x164c, tk.item, ErrOwned},
			{0x48a8, 1, ErrScript}, {0x456c, 1, ErrWaiting},
		} {
			b := build(0, 2)
			le.PutUint16(b[test.offset:], test.value)
			id := test.offset / 4096
			seal(b[id*4096:], id)
			check(b, test.want)
		}
		for f, want := range map[int]error{tk.received: ErrOwned, tk.ship: ErrOwned, tk.usedA: ErrUsed, tk.usedB: ErrUsed} {
			b := build(0, 2)
			setFlag(b, f)
			check(b, want)
		}
	}
}

func TestCollection(t *testing.T) {
	a, w := synthetic(aurora)
	m, v := synthetic(mystic)
	b, err := a.apply(build(0, 2), w)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.apply(b, v); err != ErrWaiting {
		t.Fatal(err)
	}
	setFlag(b, 0x13a)
	setFlag(b, 0x864)
	if len(Warnings(b)) != 0 {
		t.Fatal(Warnings(b))
	}
	if _, err = m.apply(b, v); err != nil {
		t.Fatal(err)
	}
	b[0x456c] ^= 1
	seal(b[0x4000:], 4)
	if _, err = m.apply(b, v); err != ErrWaiting {
		t.Fatal(err)
	}
}

// The community card has text where the game expects a gift number.
func community(tk ticket) (ticket, []byte) {
	tk, w := synthetic(tk)
	le.PutUint16(w[4:], 46266)
	le.PutUint16(w[6:], 47550)
	le.PutUint32(w, crc(w[4:0x150]))
	tk.digest = fmt.Sprintf("%x", sha256.Sum256(w))
	return tk, w
}

func TestSeaMapNumber(t *testing.T) {
	tk, w := community(seaMap)
	// Item and flags from pokeemerald, not from the code under test.
	for f, want := range map[int]error{0x13c: ErrOwned, 0x8d6: ErrOwned, 0x1c7: ErrUsed, 0x1ca: ErrUsed, 0x1c8: nil} {
		b := build(0, 2)
		setFlag(b, f)
		if _, err := tk.apply(b, w); !errors.Is(err, want) {
			t.Fatalf("flag %#x: %v", f, err)
		}
	}
	owned := build(0, 2)
	le.PutUint16(owned[0x15d8:], 376)
	seal(owned[0x1000:], 1)
	if _, err := tk.apply(owned, w); err != ErrOwned {
		t.Fatal(err)
	}
	before := bytes.Clone(w)
	b, err := tk.apply(build(0, 2), w)
	if err != nil || !bytes.Equal(w, before) {
		t.Fatal("card changed or refused", err)
	}
	card := b[0x456c:]
	if le.Uint16(card[4:]) != 1002 || le.Uint16(card[6:]) != 151 || le.Uint16(card[0x15a:]) != 151 ||
		le.Uint32(card) != crc(card[4:0x150]) {
		t.Fatal("gift number not repaired")
	}
	a, v := synthetic(aurora)
	if _, err = a.apply(b, v); err != ErrWaiting {
		t.Fatal(err)
	}
	setFlag(b, 0x13c)
	if _, err = a.apply(b, v); err != nil {
		t.Fatal("collected map blocks the next gift", err)
	}
	if _, err = tk.apply(b, w); err != ErrOwned {
		t.Fatal(err)
	}
}

// The external integration test uses real adapters with temporary test digests.
func Fixtures(t *testing.T) (save, first, second, third []byte) {
	oldA, oldM, oldS := aurora, mystic, seaMap
	t.Cleanup(func() { aurora, mystic, seaMap = oldA, oldM, oldS })
	seaMap, third = community(seaMap)
	aurora, first = synthetic(aurora)
	mystic, second = synthetic(mystic)
	save = build(0, 2)
	for i := 0x15d8; i < 0x1650; i += 4 {
		save[i] = 1
	}
	seal(save[4096:], 1)
	return
}

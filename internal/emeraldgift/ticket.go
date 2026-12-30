package emeraldgift

import (
	"bytes"
	"crypto/sha256"
	"fmt"
)

type Refusal string

func (r Refusal) Error() string { return string(r) }

const (
	ErrSize    Refusal = "Expected a 128 KiB save."
	ErrEmpty   Refusal = "No save slot is in use."
	ErrDamaged Refusal = "A save slot is damaged."
	ErrROM     Refusal = "Use an English Emerald ROM."
	ErrGame    Refusal = "This save does not match Emerald."
	ErrNormal  Refusal = "Continue the game and save normally first."
	ErrOwned   Refusal = "You already have this ticket."
	ErrUsed    Refusal = "You already used this ticket."
	ErrWaiting Refusal = "Collect the waiting Wonder Card gift and save first."
	ErrScript  Refusal = "Another event is using the delivery script."
	ErrCard    Refusal = "This ticket file does not match the distribution."
	CardSize           = 1420
)

type ticket struct {
	id, item                     uint16
	received, ship, usedA, usedB int
	digest                       string
	// icon repairs a community card without a gift number. Zero leaves the card alone.
	icon uint16
}

var (
	aurora = ticket{1000, 371, 0x13a, 0x8d5, 0x1ac, 0x1ad, "6302c9b75005fca8ebe3b030a18dcc7350d44b2df8f7c56b6ab6b0251f5859d3", 0}
	mystic = ticket{1001, 370, 0x13b, 0x8e0, 0x91, 0x92, "9d1d3a9db7787cf29abadd254f2e9e79dc8c6d9c44cab0b0d84ce5134ab514d0", 0}
	// Nintendo gave the Old Sea Map to Japanese Emerald only. This is the
	// English card of Gen3-WCTool 0.1f, with 151 for Mew.
	seaMap = ticket{1002, 376, 0x13c, 0x8d6, 0x1c7, 0x1ca, "b591f638120503d2e3858b35286a9c3479ef6299c6857618d3227a3b735ef240", 151}
)

func ApplyAurora(save, card []byte) ([]byte, error) { return aurora.apply(save, card) }
func ApplyMystic(save, card []byte) ([]byte, error) { return mystic.apply(save, card) }
func ApplySeaMap(save, card []byte) ([]byte, error) { return seaMap.apply(save, card) }

// util.c stores the inverted CRC in a 32 bit field.
func crc(data []byte) uint32 {
	c := uint16(0x1121)
	for _, b := range data {
		c ^= uint16(b)
		for range 8 {
			low := c & 1
			c >>= 1
			if low != 0 {
				c ^= 0x8408
			}
		}
	}
	return uint32(^c)
}

func (t ticket) card(w []byte) ([]byte, bool) {
	if len(w) != CardSize || fmt.Sprintf("%x", sha256.Sum256(w)) != t.digest {
		return nil, false
	}
	if t.icon != 0 {
		// The game finds the received flag through the gift number. Without a
		// real one, a collected card would block every later gift.
		w = bytes.Clone(w)
		le.PutUint16(w[4:], t.id)
		le.PutUint16(w[6:], t.icon)
		le.PutUint16(w[0x15a:], t.icon)
		le.PutUint32(w, crc(w[4:0x150]))
	}
	style := w[12]
	return w, le.Uint16(w[4:]) == t.id && style&3 < 3 && (style>>2)&15 < 8 && style>>6 < 3 && w[13] <= 7 &&
		le.Uint32(w) == crc(w[4:0x150]) && le.Uint32(w[0x1a0:]) == crc(w[0x1a4:]) &&
		le.Uint32(w[0x1a4:]) == 0xffffff33
}

func available(gift, flags []byte) error {
	card := gift[0x56c:0x6bc]
	if len(bytes.Trim(card, "\x00")) == 0 {
		if len(bytes.Trim(gift[0x8a8:0xc94], "\x00")) != 0 {
			return ErrScript
		}
		return nil
	}
	// mystery_gift.c maps Aurora, Mystic and Old Sea Map to consecutive flags.
	id := int(le.Uint16(card[4:]))
	if id < 1000 || id > 1002 || le.Uint32(card) != crc(card[4:]) || !flag(flags, 0x13a+id-1000) {
		return ErrWaiting
	}
	return nil
}

func (t ticket) apply(save, w []byte) ([]byte, error) {
	w, ok := t.card(w)
	if !ok {
		return nil, ErrCard
	}
	s, err := editable(save)
	if err != nil {
		return nil, err
	}
	items, flags := s.section(save, 1), s.section(save, 2)
	if flag(flags, t.received) || flag(flags, t.ship) || contains(items[0x498:0x848], t.item) {
		return nil, ErrOwned
	}
	if flag(flags, t.usedA) || flag(flags, t.usedB) {
		return nil, ErrUsed
	}
	if err = available(s.section(save, 4), flags); err != nil {
		return nil, err
	}

	out := bytes.Clone(save)
	gift := s.section(out, 4)
	// The wc3 omits the questionnaire and news. Keep both in place.
	copy(gift[0x56c:0x6e4], w[:0x178])
	copy(gift[0x6f0:0x718], w[0x178:0x1a0])
	copy(gift[0x8a8:0xc94], w[0x1a0:])
	return s.finish(out, 4)
}

func Warnings(save []byte) []string {
	s, err := current(save)
	if err != nil {
		return nil
	}
	var lines []string
	if !flag(s.section(save, 2), 0x864) {
		lines = append(lines, "You have not cleared the game yet. Clear it before you sail.")
	}
	if !contains(s.section(save, 1)[0x5d8:0x650], 0) {
		lines = append(lines, "Key Items is full. The card will wait until you have room.")
	}
	return lines
}

// Checked 2026-12-30 with pret/pokeemerald d2e25d26edb99e4341377c8c42af1c41e452a635.
// ReceiveGiftItem, AddBagItem, global.h, constants/{items,flags}.h and
// SouthernIsland_Interior/scripts.inc. Only bag quantities use the key.
const ErrPocket Refusal = "Make room in Key Items first."

func ApplyEon(save, _ []byte) ([]byte, error) {
	const item, ship = 275, 0x8b3
	s, err := editable(save)
	if err != nil {
		return nil, err
	}
	items, flags := s.section(save, 1), s.section(save, 2)
	if flag(flags, ship) || contains(items[0x498:0x848], item) {
		return nil, ErrOwned
	}
	if flag(flags, 0x1c8) || flag(flags, 0x1c9) {
		return nil, ErrUsed
	}
	for i := 0x5d8; i < 0x650; i += 4 {
		if le.Uint16(items[i:]) != 0 {
			continue
		}
		out := bytes.Clone(save)
		dst := s.section(out, 1)[i:]
		le.PutUint16(dst, item)
		le.PutUint16(dst[2:], le.Uint16(s.section(save, 0)[0xac:])^1)
		enable(s.section(out, 2), ship)
		return s.finish(out, 1, 2)
	}
	return nil, ErrPocket
}

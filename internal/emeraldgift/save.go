// Package emeraldgift delivers events in English Pokémon Emerald.
package emeraldgift

import (
	"bytes"
	"encoding/binary"
)

// Checked on 2026-12-30 against pret/pokeemerald commit
// d2e25d26edb99e4341377c8c42af1c41e452a635 (2026-12-23), save.c and global.h.
const (
	SaveSize   = 128 * 1024
	chunkSize  = 0xf80
	sectorSize = 4096
	sections   = 14
	slotSize   = sections * sectorSize
	signature  = 0x08012025
)

var le = binary.LittleEndian

type slot struct {
	counter uint32
	offsets [sections]int
}

func checksum(id int, sector []byte) uint16 {
	end := chunkSize
	switch id {
	case 0:
		end = 0xf2c
	case 4:
		end = 0xf08
	case 13:
		end = 0x7d0
	}
	var sum uint32
	for i := 0; i < end; i += 4 {
		sum += le.Uint32(sector[i:])
	}
	return uint16(sum) + uint16(sum>>16)
}

// unused follows save.c GetSaveValidStatus. A slot without any signature is
// empty, whatever else it holds.
func unused(data []byte) bool {
	for i := range sections {
		if le.Uint32(data[i*sectorSize+0xff8:]) == signature {
			return false
		}
	}
	return true
}

func current(save []byte) (slot, error) {
	var active slot
	if len(save) != SaveSize {
		return active, ErrSize
	}
	found := false
	for n := range 2 {
		base := n * slotSize
		data := save[base : base+slotSize]
		if unused(data) {
			continue
		}
		s := slot{counter: le.Uint32(data[0xffc:])}
		if int(s.counter%2) != n {
			return slot{}, ErrDamaged
		}
		first := int(le.Uint16(data[0xff4:]))
		for i := range sections {
			sector := data[i*sectorSize:][:sectorSize]
			id := int(le.Uint16(sector[0xff4:]))
			if id != (first+i)%sections || le.Uint32(sector[0xff8:]) != signature ||
				le.Uint32(sector[0xffc:]) != s.counter || le.Uint16(sector[0xff6:]) != checksum(id, sector) {
				return slot{}, ErrDamaged
			}
			s.offsets[id] = base + i*sectorSize
		}
		// Only slot zero can hold counter zero. It wins after wrap.
		if !found || s.counter > active.counter && !(active.counter == 0 && s.counter == 0xffffffff) {
			active = s
		}
		found = true
	}
	if !found {
		return slot{}, ErrEmpty
	}
	return active, nil
}

func (s slot) section(save []byte, id int) []byte {
	start := s.offsets[id]
	return save[start : start+sectorSize]
}

func flag(section2 []byte, id int) bool {
	return section2[0x1270-0xf80+id/8]&(1<<(id%8)) != 0
}

func enable(section2 []byte, id int) {
	section2[0x1270-0xf80+id/8] |= 1 << (id % 8)
}

func contains(items []byte, id uint16) bool {
	for i := 0; i < len(items); i += 4 {
		if le.Uint16(items[i:]) == id {
			return true
		}
	}
	return false
}

func editable(save []byte) (slot, error) {
	s, err := current(save)
	if err != nil {
		return slot{}, err
	}
	trainer, flags := s.section(save, 0), s.section(save, 2)
	if le.Uint32(trainer[0xac:]) == 1 || bytes.IndexByte(trainer[0xee1:0xef1], 0xff) < 0 {
		return slot{}, ErrGame
	}
	if trainer[9]&1 != 0 || le.Uint16(flags[0x139c-0xf80+2*0x87:]) != 0 {
		return slot{}, ErrNormal
	}
	return s, nil
}

func (s slot) finish(out []byte, ids ...int) ([]byte, error) {
	for _, id := range ids {
		d := s.section(out, id)
		le.PutUint16(d[0xff6:], checksum(id, d))
	}
	if check, err := current(out); err != nil || check != s {
		return nil, ErrDamaged
	}
	return out, nil
}

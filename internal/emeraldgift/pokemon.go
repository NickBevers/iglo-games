package emeraldgift

import (
	"bytes"
	"crypto/sha256"
	"fmt"
)

// Checked 2026-12-30 with pret/pokeemerald d2e25d26edb99e4341377c8c42af1c41e452a635.
// pokemon.h, pokemon_storage_system.h, global.h, save.c and pokemon.c.
const (
	PK3Size              = 80
	boxCount             = 14
	boxSlots             = 30
	capacity             = boxCount * boxSlots
	ErrPokemon   Refusal = "This Pokémon file does not match the distribution."
	ErrDuplicate Refusal = "You already have this Pokémon in your party or PC."
	ErrFull      Refusal = "Make room in a PC box first."
)

// GetSubstruct gives the destination of each logical block.
var positions = [...]string{
	"0123", "0132", "0213", "0312", "0231", "0321",
	"1023", "1032", "2013", "3012", "2031", "3021",
	"1203", "1302", "2103", "3102", "2301", "3201",
	"1230", "1320", "2130", "3120", "2310", "3210",
}

func encode(pk []byte) []byte {
	out := bytes.Clone(pk)
	pid := le.Uint32(pk)
	key := pid ^ le.Uint32(pk[4:])
	for i, pos := range positions[pid%24] {
		for j := 0; j < 12; j += 4 {
			word := le.Uint32(pk[32+12*i+j:])
			le.PutUint32(out[32+12*int(pos-'0')+j:], word^key)
		}
	}
	return out
}

// SpeciesToNationalPokedexNum, constants/species.h and constants/pokedex.h.
// Only these Hoenn species occur in the pinned distributions.
func national(species int) int {
	if species <= 251 {
		return species
	}
	return map[int]int{282: 257, 288: 263, 315: 300, 358: 333, 376: 359, 399: 375, 407: 380, 408: 381, 409: 385, 410: 386}[species]
}

func (s slot) destination(save, pk []byte) (int, error) {
	party := s.section(save, 1)
	if party[0x234] > 6 {
		return 0, ErrDamaged
	}
	for i := range 6 {
		mon := party[0x238+100*i:]
		if (i < int(party[0x234]) || mon[19]&2 != 0) && bytes.Equal(mon[:8], pk[:8]) {
			return 0, ErrDuplicate
		}
	}
	var pc [4 + capacity*PK3Size]byte
	var empty [PK3Size]byte
	for i := range 9 {
		copy(pc[i*chunkSize:], s.section(save, 5+i)[:chunkSize])
	}
	if pc[0] >= boxCount {
		return 0, ErrDamaged
	}
	free := -1
	for i := range capacity {
		n := (int(pc[0])*boxSlots + i) % capacity
		off := 4 + n*PK3Size
		mon := pc[off : off+PK3Size]
		// ZeroBoxMonData clears all 80 bytes. Preserve damaged records and bad eggs.
		if bytes.Equal(mon, empty[:]) {
			if free < 0 {
				free = n
			}
		} else if bytes.Equal(mon[:8], pk[:8]) {
			return 0, ErrDuplicate
		}
	}
	if free < 0 {
		return 0, ErrFull
	}
	return free, nil
}

// IsOtherTrainer stops at the end of the OT name. IsMonDisobedient in
// battle_util.c checks the highest relevant badge in ordinary battles.
func disobedient(trainer, flags, pk []byte, level int) bool {
	name, _, _ := bytes.Cut(pk[20:27], []byte{0xff})
	if bytes.Equal(trainer[10:14], pk[4:8]) && bytes.HasPrefix(trainer, name) {
		return false
	}
	limit := 10
	for i, threshold := range []int{30, 50, 70, 100} {
		if flag(flags, 0x868+2*i) {
			limit = threshold
		}
	}
	return level > limit
}

func ApplyPokemon(save, pk []byte, digest string, level int) ([]byte, []string, error) {
	if len(pk) != PK3Size || fmt.Sprintf("%x", sha256.Sum256(pk)) != digest {
		return nil, nil, ErrPokemon
	}
	var sum uint16
	for i := 32; i < PK3Size; i += 2 {
		sum += le.Uint16(pk[i:])
	}
	dex := national(int(le.Uint16(pk[32:])))
	egg := pk[75]&0x40 != 0
	if dex == 0 || sum != le.Uint16(pk[28:]) || pk[19]&3 != 2 || (pk[19]&4 != 0) != egg {
		return nil, nil, ErrPokemon
	}
	s, err := editable(save)
	if err != nil {
		return nil, nil, err
	}
	n, err := s.destination(save, pk)
	if err != nil {
		return nil, nil, err
	}
	out := bytes.Clone(save)
	var changed []int
	off := 4 + n*PK3Size
	for data := encode(pk); len(data) > 0; {
		id := 5 + off/chunkSize
		written := copy(s.section(out, id)[off%chunkSize:chunkSize], data)
		changed = append(changed, id)
		data = data[written:]
		off += written
	}
	lines := []string{fmt.Sprintf("Place it in PC box %d, slot %d. Start the event save. Skip old checkpoints.", n/boxSlots+1, n%boxSlots+1)}
	if !egg {
		// script_pokemon_util.c sets both flags. pokedex.c keeps three seen copies.
		index, mask := (dex-1)/8, byte(1<<((dex-1)%8))
		for _, start := range [][]byte{
			s.section(out, 0)[0x28:], s.section(out, 0)[0x5c:],
			s.section(out, 1)[0x988:], s.section(out, 4)[0x3b24-3*chunkSize:],
		} {
			start[index] |= mask
		}
		changed = append(changed, 0, 1, 4)
		// trade.c shows the ribbon screen once a received Pokémon has a ribbon.
		if le.Uint32(pk[76:])&(1<<27-1) != 0 {
			enable(s.section(out, 2), 0x89b)
			changed = append(changed, 2)
		}
		if disobedient(s.section(save, 0), s.section(save, 2), pk, level) {
			lines = append(lines, "This Pokémon is from another trainer. At this level it may disobey until you earn more badges.")
		}
	}
	out, err = s.finish(out, changed...)
	return out, lines, err
}

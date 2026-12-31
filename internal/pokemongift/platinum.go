package pokemongift

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

var (
	ErrApplied     = errors.New("event_applied")
	ErrUnsupported = errors.New("save_unsupported")
	ErrAsset       = errors.New("unrecognized Platinum distribution")
	ErrSlotsFull   = errors.New("gift_slots_full")
)

// PKHeX 64cacb530903be80f5048c866e042cd58bc814ba, checked 22 December 2026.
// SAV4Pt and SAV4BlockDetection define the blocks. PCD and PGT define the records.
const (
	SaveSize      = 0x80000
	AzureROMSize  = 1610044
	CardSize      = 0x358
	partitionSize = 0x40000
	generalSize   = 0xcf2c
	storageSize   = 0x121e4
	footerSize    = 0x14
	mysteryOffset = 0xb4c0
	giftSize      = 0x104
	gifts         = mysteryOffset + 0x100
	cards         = gifts + 8*giftSize
	// pret/pokeplatinum e57ce1b02786, 29 December 2026. save_table.c,
	// savedata.c and bag.h put 165 ordinary items before 50 key items.
	keyItems = 0x630 + 165*4
)

type distribution struct {
	id, kind, item uint16
	size, offset   int
	digest         string
}

// Gift types and item numbers from mystery_gift.h and generated/items.txt at the same revision.
var (
	azure  = distribution{203, 10, 455, AzureROMSize, 0x16fc50, "81d96569838c875521ac308658e1e6b8ba2b8323593cd3f601f7efb1d1df4d41"}
	secret = distribution{17, 12, 467, CardSize, 0, "d49751977a53aef547fe5dc3fa890b611b151134e9f840d5f7d5c2395b610b7e"}
	member = distribution{18, 8, 454, CardSize, 0, "83235f12adef400b57e7746fe0c33baf1d8715c12ad1aa1348ea4e88b988072d"}
	letter = distribution{20, 9, 452, CardSize, 0, "667761c20ac0506280274af677d25b30b909475ec9d0fd58d4725c6bfe14de7f"}
)

func ApplyAzureFlute(save, rom []byte) ([]byte, error)  { return azure.apply(save, rom) }
func ApplySecretKey(save, card []byte) ([]byte, error)  { return secret.apply(save, card) }
func ApplyMemberCard(save, card []byte) ([]byte, error) { return member.apply(save, card) }
func ApplyOaksLetter(save, card []byte) ([]byte, error) { return letter.apply(save, card) }

func (d distribution) apply(save, asset []byte) ([]byte, error) {
	le := binary.LittleEndian
	if len(asset) != d.size || fmt.Sprintf("%x", sha256.Sum256(asset)) != d.digest {
		return nil, ErrAsset
	}
	card := asset[d.offset : d.offset+CardSize]
	if le.Uint16(card) != d.kind || le.Uint16(card[0x150:]) != d.id {
		return nil, ErrAsset
	}
	if len(save) != SaveSize {
		return nil, ErrUnsupported
	}
	general, err := activeBlock(save, 0, generalSize)
	if err != nil {
		return nil, fmt.Errorf("Platinum trainer data: %w", err)
	}
	boxes, err := activeBlock(save, generalSize, storageSize)
	if err != nil {
		return nil, fmt.Errorf("Platinum box data: %w", err)
	}
	// pret/pokeplatinum e57ce1b02786, src/savedata.c, SaveData_LoadCheck.
	// Require the current pair to agree even when the game can recover a stale block.
	if le.Uint32(save[general+generalSize-footerSize:]) != le.Uint32(save[boxes+storageSize-footerSize:]) {
		return nil, ErrUnsupported
	}
	if save[general+0x81] != 2 {
		return nil, fmt.Errorf("this card requires an English Pokémon Platinum save: %w", ErrUnsupported)
	}
	block := save[general : general+generalSize]
	if block[mysteryOffset+d.id/8]&(1<<(d.id%8)) != 0 {
		return nil, ErrApplied
	}
	for i := range 50 {
		entry := block[keyItems+i*4:]
		if le.Uint16(entry) == d.item && le.Uint16(entry[2:]) > 0 {
			return nil, ErrApplied
		}
	}
	giftSlot, cardSlot := 8, 3
	for i := range 8 {
		kind := le.Uint16(block[gifts+i*giftSize:])
		if kind == d.kind {
			return nil, ErrApplied
		}
		if !occupied(kind) && giftSlot == 8 {
			giftSlot = i
		}
	}
	for i := range 3 {
		slot := block[cards+i*CardSize:]
		kind := le.Uint16(slot)
		if !occupied(kind) {
			if cardSlot == 3 {
				cardSlot = i
			}
		} else if kind == d.kind || le.Uint16(slot[0x150:]) == d.id {
			return nil, ErrApplied
		}
	}
	if giftSlot == 8 {
		return nil, ErrSlotsFull
	}
	output := bytes.Clone(save)
	block = output[general : general+generalSize]
	repairAzureLinks(block)
	// mystery_gift.c passes the index directly. SaveReceivedGift in
	// mystery_gift_app.c uses 3 for a gift without a card.
	if cardSlot < 3 {
		copy(block[cards+cardSlot*CardSize:], card)
	}
	gift := block[gifts+giftSlot*giftSize:]
	copy(gift, card[:giftSize])
	gift[2] = gift[2]&^3 | byte(cardSlot)
	block[mysteryOffset+d.id/8] |= 1 << (d.id % 8)
	block[gifts-1] |= 0x80
	block[0x48] |= 1
	// SaveData_SetChecksum covers the table including four bytes of padding.
	const checksum = cards + 3*CardSize + 4
	le.PutUint16(block[checksum:], crc16(block[mysteryOffset:checksum]))
	le.PutUint16(block[generalSize-2:], crc16(block[:generalSize-footerSize]))
	return output, nil
}

// The old importer linked the flute to the following slot, including 3
// (no card). Inspect the original album before filling a free slot.
func repairAzureLinks(block []byte) {
	le := binary.LittleEndian
	for i := range 8 {
		gift := block[gifts+i*giftSize:]
		link := int(gift[2] & 3)
		if le.Uint16(gift) != azure.kind || link == 0 || link < 3 && le.Uint16(block[cards+link*CardSize:]) == azure.kind {
			continue
		}
		card := block[cards+(link-1)*CardSize:]
		if le.Uint16(card) == azure.kind && le.Uint16(card[0x150:]) == azure.id {
			gift[2]--
		}
	}
}

// src/mystery_gift.c, CheckIsValidWcType.
func occupied(kind uint16) bool { return kind > 0 && kind < 14 }

// src/savedata.c, SaveCheckInfo_CompareCounters.
func compareCounters(a, b uint32) int {
	if a == 0xffffffff && b == 0 {
		return -1
	}
	if a == 0 && b == 0xffffffff {
		return 1
	}
	return cmp.Compare(a, b)
}

// src/savedata.c, SaveBlockFooter_Validate and SaveCheckInfo_CompareSectors.
func activeBlock(save []byte, offset, size int) (int, error) {
	first := save[offset : offset+size]
	secondStart := offset + partitionSize
	second := save[secondStart : secondStart+size]
	var id uint16
	if offset == generalSize {
		id = 1
	}
	valid := func(data []byte) bool {
		return binary.LittleEndian.Uint32(data[size-12:]) == uint32(size) &&
			binary.LittleEndian.Uint32(data[size-8:]) == 0x20060623 &&
			binary.LittleEndian.Uint16(data[size-4:]) == id &&
			binary.LittleEndian.Uint16(data[size-2:]) == crc16(data[:size-footerSize])
	}
	firstValid := valid(first)
	secondValid := valid(second)
	switch {
	case firstValid && secondValid:
		a := first[size-footerSize:]
		b := second[size-footerSize:]
		for _, start := range []int{0, 4} {
			left := binary.LittleEndian.Uint32(a[start:])
			right := binary.LittleEndian.Uint32(b[start:])
			switch compareCounters(left, right) {
			case 1:
				return offset, nil
			case -1:
				return secondStart, nil
			}
		}
		return offset, nil
	case firstValid:
		return offset, nil
	case secondValid:
		return secondStart, nil
	default:
		return 0, fmt.Errorf("both save blocks failed format or checksum validation: %w", ErrUnsupported)
	}
}

func crc16(data []byte) uint16 {
	crc := uint16(0xffff)
	for _, b := range data {
		crc ^= uint16(b) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

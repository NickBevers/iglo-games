package pokemongift

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

var (
	ErrApplied     = errors.New("event_applied")
	ErrUnsupported = errors.New("save_unsupported")
	ErrAsset       = errors.New("unrecognized Azure Flute distribution ROM")
)

const (
	SaveSize     = 0x80000
	AzureROMSize = 1610044

	partitionSize = 0x40000
	generalSize   = 0xcf2c
	storageSize   = 0x121e4
	footerSize    = 0x14
	mysteryOffset = 0xb4c0
	giftSize      = 0x104
	cardSize      = 0x358
	azureCardID   = 203
	azureGiftType = 10
)

// The Platinum block layout was checked on 2026-12-22 against PKHeX
// 64cacb530903be80f5048c866e042cd58bc814ba, including SAV4, SAV4Pt,
// SAV4Sinnoh, SAV4BlockDetection, PCD and PGT.
func ApplyAzureFlute(save, rom []byte) ([]byte, error) {
	// This offset is specific to the English and European Gen IV Digiex pack.
	// A digest identifies the verified asset before using that layout.
	if len(rom) != AzureROMSize || fmt.Sprintf("%x", sha256.Sum256(rom)) != "81d96569838c875521ac308658e1e6b8ba2b8323593cd3f601f7efb1d1df4d41" {
		return nil, ErrAsset
	}
	const cardOffset = 0x16fc50
	return queueAzureFlute(save, rom[cardOffset:cardOffset+cardSize])
}

func queueAzureFlute(save, card []byte) ([]byte, error) {
	if len(save) != SaveSize {
		return nil, fmt.Errorf("expected a 512 KiB raw Pokémon Platinum save: %w", ErrUnsupported)
	}
	if len(card) != cardSize || binary.LittleEndian.Uint16(card) != azureGiftType ||
		binary.LittleEndian.Uint16(card[0x150:]) != azureCardID {
		return nil, fmt.Errorf("invalid Azure Flute Wonder Card")
	}
	general, err := activeBlock(save, 0, generalSize)
	if err != nil {
		return nil, fmt.Errorf("Platinum trainer data: %w", err)
	}
	if _, err := activeBlock(save, generalSize, storageSize); err != nil {
		return nil, fmt.Errorf("Platinum box data: %w", err)
	}
	if save[general+0x81] != 2 {
		return nil, fmt.Errorf("this card requires an English Pokémon Platinum save: %w", ErrUnsupported)
	}
	output := bytes.Clone(save)
	block := output[general : general+generalSize]
	flags := block[mysteryOffset : mysteryOffset+0x100]
	if flags[azureCardID/8]&(1<<(azureCardID%8)) != 0 {
		return nil, fmt.Errorf("the Azure Flute Wonder Card was already received: %w", ErrApplied)
	}

	gifts := block[mysteryOffset+0x100:]
	cards := gifts[8*giftSize:]
	giftSlot := emptySlot(gifts, giftSize, 8)
	cardSlot := emptySlot(cards, cardSize, 3)
	for i := range 3 {
		slot := cards[i*cardSize:]
		if binary.LittleEndian.Uint16(slot) != 0 && binary.LittleEndian.Uint16(slot[0x150:]) == azureCardID {
			return nil, fmt.Errorf("the Azure Flute Wonder Card is already present: %w", ErrApplied)
		}
	}
	if giftSlot == -1 || cardSlot == -1 {
		return nil, fmt.Errorf("Mystery Gift slots are full: %w", ErrUnsupported)
	}
	copy(cards[cardSlot*cardSize:], card)
	copy(gifts[giftSlot*giftSize:], card[:giftSize])
	gifts[giftSlot*giftSize+2] = byte(cardSlot + 1)
	flags[azureCardID/8] |= 1 << (azureCardID % 8)
	flags[255] |= 0x80
	block[72] |= 1
	binary.LittleEndian.PutUint16(block[generalSize-2:], crc16(block[:generalSize-footerSize]))
	return output, nil
}

func emptySlot(data []byte, size, count int) int {
	for i := range count {
		if binary.LittleEndian.Uint16(data[i*size:]) == 0 {
			return i
		}
	}
	return -1
}

func activeBlock(save []byte, offset, size int) (int, error) {
	first := save[offset : offset+size]
	secondStart := offset + partitionSize
	second := save[secondStart : secondStart+size]
	valid := func(data []byte) bool {
		return binary.LittleEndian.Uint32(data[size-12:]) == uint32(size) &&
			binary.LittleEndian.Uint32(data[size-8:]) == 0x20060623 &&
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
			if left == right {
				continue
			}
			if left == 0xffffffff && right != 0xfffffffe || right > left &&
				(right != 0xffffffff || left == 0xfffffffe) {
				return secondStart, nil
			}
			break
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

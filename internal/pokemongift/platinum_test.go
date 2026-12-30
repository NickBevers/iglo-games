package pokemongift

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func platinumFixture() []byte {
	save := make([]byte, SaveSize)
	for part := range 2 {
		start := part * partitionSize
		for _, data := range [][]byte{
			save[start : start+generalSize],
			save[start+generalSize : start+generalSize+storageSize],
		} {
			end := len(data)
			data[0x81] = 2
			binary.LittleEndian.PutUint32(data[end-footerSize:], uint32(part))
			binary.LittleEndian.PutUint32(data[end-12:], uint32(end))
			binary.LittleEndian.PutUint32(data[end-8:], 0x20060623)
			binary.LittleEndian.PutUint16(data[end-2:], crc16(data[:end-footerSize]))
		}
	}
	return save
}

func azureFixture() []byte {
	card := make([]byte, cardSize)
	card[0] = azureGiftType
	card[0x150] = azureCardID
	card[0x104] = 0x2b
	return card
}

func TestQueueAzureFlute(t *testing.T) {
	save := platinumFixture()
	original := bytes.Clone(save)
	out, err := queueAzureFlute(save, azureFixture())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(save, original) || !bytes.Equal(out[:partitionSize], original[:partitionSize]) ||
		!bytes.Equal(out[partitionSize+generalSize:], original[partitionSize+generalSize:]) {
		t.Fatal("source, backup and box data must remain intact")
	}
	start, err := activeBlock(out, 0, generalSize)
	if err != nil || start != partitionSize {
		t.Fatalf("edited trainer block must remain active and valid, got %x %v", start, err)
	}
	firstGift := start + mysteryOffset + 0x100
	if out[firstGift] != azureGiftType || out[firstGift+2] != 1 || out[firstGift+8*giftSize+0x150] != azureCardID {
		t.Fatal("missing card, linked pending gift or slot pointer")
	}
	if out[start+72]&1 == 0 || out[firstGift-1]&0x80 == 0 {
		t.Fatal("Mystery Gift menu or deliveryman are inactive")
	}
	if _, err := queueAzureFlute(out, azureFixture()); err == nil {
		t.Fatal("accepted a duplicate gift")
	}
	if _, err := ApplyAzureFlute(save, make([]byte, AzureROMSize)); err == nil {
		t.Fatal("accepted an unidentified ROM")
	}
}

func TestRejectInvalidAndFullSaves(t *testing.T) {
	save := platinumFixture()
	firstGift := partitionSize + mysteryOffset + 0x100
	for i := range 8 {
		save[firstGift+i*giftSize] = 1
	}
	block := save[partitionSize : partitionSize+generalSize]
	binary.LittleEndian.PutUint16(block[generalSize-2:], crc16(block[:generalSize-footerSize]))
	if _, err := queueAzureFlute(save, azureFixture()); err == nil {
		t.Fatal("accepted a save with no pending gift slots")
	}
	if _, err := queueAzureFlute(make([]byte, SaveSize), azureFixture()); err == nil {
		t.Fatal("accepted an invalid save")
	}
	if got := crc16([]byte("123456789")); got != 0x29b1 {
		t.Fatalf("standard CRC-16/CCITT-FALSE vector yielded %04x", got)
	}
}

func TestGiftErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"language", ErrUnsupported}, {"corrupt", ErrUnsupported}, {"full", ErrUnsupported}, {"duplicate", ErrApplied},
	} {
		save := platinumFixture()
		block := save[partitionSize : partitionSize+generalSize]
		switch tc.name {
		case "language":
			block[0x81] = 3
		case "full":
			for i := range 8 {
				block[mysteryOffset+0x100+i*giftSize] = 1
			}
		case "duplicate":
			block[mysteryOffset+azureCardID/8] |= 1 << (azureCardID % 8)
		}
		binary.LittleEndian.PutUint16(block[generalSize-2:], crc16(block[:generalSize-footerSize]))
		if tc.name == "corrupt" {
			block[0]++
			save[0]++
		}
		if _, err := queueAzureFlute(save, azureFixture()); !errors.Is(err, tc.want) {
			t.Fatal(tc.name, err)
		}
	}
}

package checkpoint

import (
	"bytes"
	"os"
	"testing"
)

func TestBatteryProgress(t *testing.T) {
	for _, fill := range []byte{0, 0xff, 0x52} {
		b := bytes.Repeat([]byte{fill}, 131072)
		for _, want := range []bool{false, true} {
			if got, err := progress(bytes.NewReader(b), 131072, false, false); err != nil || got != want {
				t.Fatal(fill, want, got, err)
			}
			b[len(b)-1]++
		}
	}
	for _, size := range []int64{0, 511, 513, 131071, 131073, 16 << 20} {
		if _, err := progress(bytes.NewReader(make([]byte, 131072)), size, false, false); err == nil {
			t.Fatal(size)
		}
	}
	if _, err := progress(bytes.NewReader(make([]byte, 511)), 512, false, false); err == nil {
		t.Fatal("short read")
	}
}

func TestMupenProgress(t *testing.T) {
	b := bytes.Repeat([]byte{255}, 296960)
	for i := range 4 {
		p := b[2048+i*32768 : 2048+(i+1)*32768]
		clear(p)
		for _, block := range []int{1, 3, 4, 6} {
			p[32*block] = byte(i + 1)
		}
		for _, start := range []int{256, 512} {
			for j := 5; j < 128; j++ {
				p[start+2*j+1] = 3
				p[start+1] += 3
			}
		}
	}
	if got, err := progress(bytes.NewReader(b), 296960, true, false); got || err != nil {
		t.Fatal(got, err)
	}
	if _, err := progress(bytes.NewReader(b[:131072]), 131072, true, false); err == nil {
		t.Fatal("wrong size")
	}
	for _, offset := range []int{0, 2047, 2048 + 267, 2048 + 32768 + 523, 2048 + 65536 + 768, 133119, 133120, 165887, 165888, 296959} {
		b[offset] ^= 1
		if got, err := progress(bytes.NewReader(b), 296960, true, false); !got || err != nil {
			t.Fatal(offset, err)
		}
		b[offset] ^= 1
	}
}

func TestDiskImage(t *testing.T) {
	const side = 65500
	d := DiskImage{t.TempDir(), "Reed.FDS"}
	for _, tc := range []struct {
		header               bool
		count, length, sides int
	}{
		{false, 0, 2 * side, 2}, {true, 2, 2 * side, 2}, {true, 0, side, 1}, {true, 9, 9 * side, 8}, {true, 2, side + 20, 2}, {false, 0, side + 5, 1},
	} {
		payload := bytes.Repeat([]byte{0x52}, tc.length)
		copy(payload[1:], "*NINTENDO-HVC*")
		file := payload
		if tc.header {
			h := make([]byte, 16)
			copy(h, "FDS\x1a")
			h[4] = byte(tc.count)
			file = append(h, payload...)
		}
		must(t, os.WriteFile(d.Library+"/"+d.ROM, file, 0600))
		save := make([]byte, tc.sides*side)
		copy(save, payload)
		size := int64(len(save))
		if changed, err := d.Changed(bytes.NewReader(save), size); err != nil || changed {
			t.Fatal(tc, changed, err)
		}
		save[len(save)-1]++
		if changed, err := d.Changed(bytes.NewReader(save), size); err != nil || !changed {
			t.Fatal(tc, changed, err)
		}
		for _, bad := range []int64{size - 1, size + side} {
			if _, err := d.Changed(bytes.NewReader(save), bad); err != ErrInvalid {
				t.Fatal(tc, bad, err)
			}
		}
	}
	if _, err := SaveID("roms/fds/Reed.fds", "event"); err == nil {
		t.Fatal("event checkpoint")
	}
}

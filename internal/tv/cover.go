package tv

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Limit memory used by simultaneous requests, including during catalog swaps.
var coverSlots = make(chan struct{}, 2)

func (c *Catalog) coverData(ctx context.Context, name string) ([]byte, string) {
	select {
	case coverSlots <- struct{}{}:
		defer func() { <-coverSlots }()
	case <-ctx.Done():
		return nil, ""
	}
	info, err := c.root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 10<<20 {
		return nil, ""
	}
	f, err := c.root.Open(name)
	if err != nil {
		return nil, ""
	}
	defer f.Close()
	data := make([]byte, info.Size())
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, ""
	}
	// Check the same bytes we decode. The TV reads at most 1 MiB of header.
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data[:min(len(data), 1<<20)]))
	w, h := cfg.Width, cfg.Height
	if err != nil || w < 1 || h < 1 || max(w, h) > 16384 || w*h > 16_000_000 {
		return nil, ""
	}
	if len(data) <= 2<<20 && w*h <= 8_000_000 {
		return data, "image/" + format
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ""
	}
	if edge := max(w, h); edge > 640 {
		w, h = max(1, w*640/edge), max(1, h*640/edge)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	if png.Encode(&buf, dst) != nil || buf.Len() > 2<<20 {
		return nil, ""
	}
	return buf.Bytes(), "image/png"
}

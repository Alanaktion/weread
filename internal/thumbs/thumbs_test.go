package thumbs

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"sync"
	"sync/atomic"
	"testing"
)

func testJPEG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), uint8(x ^ y), 255})
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95})
	return buf.Bytes()
}

func TestScale(t *testing.T) {
	src := testJPEG(1600, 2400)
	out, ext := Scale(src, "image/jpeg", 400)
	if ext != ".webp" {
		t.Fatalf("ext %s", ext)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || format != "webp" || cfg.Width != 400 || cfg.Height != 600 {
		t.Fatalf("got %s %+v %v", format, cfg, err)
	}
	if len(out) >= len(src)/4 {
		t.Errorf("thumbnail not much smaller: %d vs %d", len(out), len(src))
	}
	if !bytes.Contains(out[:16], []byte("VP8 ")) && !bytes.Contains(out[:40], []byte("VP8X")) {
		t.Errorf("not lossy webp: % x", out[:16])
	}
	// Transparent PNG: still lossy WebP, transparency kept.
	img := image.NewNRGBA(image.Rect(0, 0, 900, 900))
	for y := range 900 {
		for x := range 450 {
			img.Set(x, y, color.NRGBA{200, 50, 50, 255})
		}
	}
	var pbuf bytes.Buffer
	png.Encode(&pbuf, img)
	out, ext = Scale(pbuf.Bytes(), "image/png", 200)
	if ext != ".webp" || !bytes.Contains(out, []byte("VP8 ")) {
		t.Fatalf("transparent png: %s, lossy=%v", ext, bytes.Contains(out, []byte("VP8 ")))
	}
	dec, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := dec.At(190, 100).RGBA(); a != 0 {
		t.Errorf("transparent side has alpha %d", a)
	}
	if _, _, _, a := dec.At(10, 100).RGBA(); a < 0xf000 {
		t.Errorf("opaque side has alpha %d", a)
	}
	// Small covers become WebP too; SVG passes through.
	if _, ext := Scale(testJPEG(100, 150), "image/jpeg", 400); ext != ".webp" {
		t.Errorf("small cover: %s", ext)
	}
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)
	if out, ext := Scale(svg, "image/svg+xml", 200); !bytes.Equal(out, svg) || ext != ".svg" {
		t.Error("svg changed")
	}
	if Snap(1) != 200 || Snap(250) != 400 || Snap(5000) != 800 || Snap(0) != 0 {
		t.Error("Snap")
	}
}

func TestCacheLoadsOnce(t *testing.T) {
	c := &Cache{Dir: t.TempDir()}
	src := testJPEG(1200, 1800)
	var loads atomic.Int32
	load := func() ([]byte, string, error) { loads.Add(1); return src, "image/jpeg", nil }
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ct, err := c.Get(7, 200, "v1", load); err != nil || ct != "image/webp" {
				t.Errorf("%s %v", ct, err)
			}
		}()
	}
	wg.Wait()
	c.Get(7, 200, "v1", load)
	if n := loads.Load(); n != 1 {
		t.Errorf("loaded %d times", n)
	}
	// A new version replaces the old file.
	p, _, _ := c.Get(7, 200, "v2", load)
	if loads.Load() != 2 {
		t.Error("new version not loaded")
	}
	old, _, _ := c.Get(7, 200, "v2", load)
	if old != p || loads.Load() != 2 {
		t.Error("cache miss after new version")
	}
}

func BenchmarkScale(b *testing.B) {
	src := testJPEG(1600, 2400)
	for b.Loop() {
		Scale(src, "image/jpeg", 400)
	}
}

// The cache scales several covers at once; the encoder must allow that.
func TestScaleConcurrent(t *testing.T) {
	src := testJPEG(600, 900)
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if out, ext := Scale(src, "image/jpeg", 200); ext != ".webp" || len(out) == 0 {
				t.Errorf("got %s", ext)
			}
		}()
	}
	wg.Wait()
}

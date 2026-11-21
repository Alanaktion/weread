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
	if ext != ".jpg" {
		t.Fatalf("ext %s", ext)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width != 400 || cfg.Height != 600 {
		t.Fatalf("got %+v %v", cfg, err)
	}
	if len(out) >= len(src)/4 {
		t.Errorf("thumbnail not much smaller: %d vs %d", len(out), len(src))
	}
	// Transparent PNG stays PNG.
	img := image.NewNRGBA(image.Rect(0, 0, 900, 900))
	var pbuf bytes.Buffer
	png.Encode(&pbuf, img)
	if _, ext := Scale(pbuf.Bytes(), "image/png", 200); ext != ".png" {
		t.Errorf("transparent png became %s", ext)
	}
	// Small covers and SVG pass through.
	small := testJPEG(100, 150)
	if out, _ := Scale(small, "image/jpeg", 400); !bytes.Equal(out, small) {
		t.Error("small cover was re-encoded")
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
			if _, ct, err := c.Get(7, 200, "v1", load); err != nil || ct != "image/jpeg" {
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

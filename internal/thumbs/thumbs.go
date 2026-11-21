// Package thumbs makes small, web-friendly cover images on demand and keeps
// them in a disk cache. Nothing is rendered ahead of time: the first request
// for a size reads the cover from the book file, scales it and saves it;
// later requests are a file read. Entries are keyed by the book file's size
// and mtime, so a changed book gets a fresh thumbnail.
package thumbs

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	_ "golang.org/x/image/webp"
	_ "image/gif" // decoders

	xdraw "golang.org/x/image/draw"
)

// Widths are the sizes served, so the cache holds at most a few files per
// book. A request is rounded up to the next one.
var Widths = []int{200, 400, 800}

// Snap rounds a requested width up to a served one (0 for none).
func Snap(w int) int {
	if w <= 0 {
		return 0
	}
	for _, x := range Widths {
		if w <= x {
			return x
		}
	}
	return Widths[len(Widths)-1]
}

// maxPixels guards against decompression bombs and huge memory use: larger
// covers are passed through unscaled.
const maxPixels = 40_000_000

// Cache stores thumbnails under Dir.
type Cache struct {
	Dir string

	once     sync.Once
	sem      chan struct{} // bounds concurrent scaling
	mu       sync.Mutex
	inflight map[string]*call
}

type call struct {
	done  chan struct{}
	path  string
	ctype string
	err   error
}

// Source loads the original cover bytes and their content type.
type Source func() ([]byte, string, error)

// Get returns a cached file for book id at width, making it with load on a
// miss. version identifies the original (e.g. file size and mtime).
// Concurrent requests for the same thumbnail share one load.
func (c *Cache) Get(id int64, width int, version string, load Source) (string, string, error) {
	c.once.Do(func() {
		c.sem = make(chan struct{}, max(2, runtime.NumCPU()))
		c.inflight = map[string]*call{}
	})
	dir := filepath.Join(c.Dir, fmt.Sprintf("%02x", id%256))
	base := fmt.Sprintf("%d-w%d-%s", id, width, version)
	for _, ext := range []string{".jpg", ".png", ".svg", ".gif", ".webp"} {
		p := filepath.Join(dir, base+ext)
		if _, err := os.Stat(p); err == nil {
			return p, typeOf(ext), nil
		}
	}

	c.mu.Lock()
	if cl, ok := c.inflight[base]; ok {
		c.mu.Unlock()
		<-cl.done
		return cl.path, cl.ctype, cl.err
	}
	cl := &call{done: make(chan struct{})}
	c.inflight[base] = cl
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.inflight, base)
		c.mu.Unlock()
		close(cl.done)
	}()

	c.sem <- struct{}{}
	defer func() { <-c.sem }()
	data, ctype, err := load()
	if err != nil {
		cl.err = err
		return "", "", err
	}
	out, ext := Scale(data, ctype, width)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		cl.err = err
		return "", "", err
	}
	// Drop older versions of this size.
	old, _ := filepath.Glob(filepath.Join(dir, fmt.Sprintf("%d-w%d-*", id, width)))
	for _, o := range old {
		os.Remove(o)
	}
	p := filepath.Join(dir, base+ext)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		cl.err = err
		return "", "", err
	}
	if err := os.Rename(tmp, p); err != nil {
		cl.err = err
		return "", "", err
	}
	cl.path, cl.ctype = p, typeOf(ext)
	return cl.path, cl.ctype, nil
}

func typeOf(ext string) string {
	switch ext {
	case ".jpg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".svg":
		return "image/svg+xml"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return "application/octet-stream"
}

func extOf(ctype string) string {
	switch {
	case strings.Contains(ctype, "jpeg"), strings.Contains(ctype, "jpg"):
		return ".jpg"
	case strings.Contains(ctype, "png"):
		return ".png"
	case strings.Contains(ctype, "svg"):
		return ".svg"
	case strings.Contains(ctype, "gif"):
		return ".gif"
	case strings.Contains(ctype, "webp"):
		return ".webp"
	}
	return ".jpg"
}

// Scale returns the cover at most width pixels wide: JPEG for opaque
// images, PNG when there is transparency. Vector covers, images already
// small enough, and anything that can't be decoded are passed through.
func Scale(data []byte, ctype string, width int) ([]byte, string) {
	keep := func() ([]byte, string) { return data, extOf(ctype) }
	if strings.Contains(ctype, "svg") {
		return keep()
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
		return keep()
	}
	small := cfg.Width <= width
	if small && (strings.Contains(ctype, "jpeg") || strings.Contains(ctype, "png")) && len(data) < 40<<10 {
		return keep()
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return keep()
	}
	b := src.Bounds()
	w := min(width, b.Dx())
	h := max(1, b.Dy()*w/b.Dx())
	var img image.Image = src
	if w != b.Dx() {
		// Big sources are first shrunk by a whole factor with a box filter
		// (an area average, cheap and clean for JPEGs) or a quick bilinear
		// pass, then finished with Catmull-Rom, which would be slow over
		// millions of pixels on its own.
		if y, ok := src.(*image.YCbCr); ok && b.Dx()/w >= 2 {
			img = boxYCbCr(y, b.Dx()/w)
		} else if b.Dx() > 3*w {
			mid := image.NewRGBA(image.Rect(0, 0, 2*w, max(1, b.Dy()*2*w/b.Dx())))
			xdraw.ApproxBiLinear.Scale(mid, mid.Bounds(), img, b, draw.Src, nil)
			img = mid
		}
		if img.Bounds().Dx() != w {
			dst := image.NewRGBA(image.Rect(0, 0, w, h))
			xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
			img = dst
		}
	}
	var buf bytes.Buffer
	if o, ok := src.(interface{ Opaque() bool }); ok && !o.Opaque() {
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		if enc.Encode(&buf, img) == nil && (buf.Len() < len(data) || !small) {
			return buf.Bytes(), ".png"
		}
		return keep()
	}
	if jpeg.Encode(&buf, flatten(img), &jpeg.Options{Quality: 80}) == nil && (buf.Len() < len(data) || !small) {
		return buf.Bytes(), ".jpg"
	}
	return keep()
}

// flatten makes sure JPEG gets an RGBA image (some decoders return
// paletted or CMYK images the encoder handles poorly).
func flatten(img image.Image) image.Image {
	switch img.(type) {
	case *image.RGBA, *image.YCbCr, *image.Gray:
		return img
	}
	dst := image.NewRGBA(img.Bounds())
	draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Src)
	return dst
}

// boxYCbCr shrinks a decoded JPEG by an integer factor, averaging each
// f×f block in YCbCr and converting only the small result to RGB.
func boxYCbCr(src *image.YCbCr, f int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx()/f, b.Dy()/f
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	n := f * f
	for oy := range h {
		sy := b.Min.Y + oy*f
		for ox := range w {
			sx := b.Min.X + ox*f
			var ys, cbs, crs int
			for dy := range f {
				row := src.YOffset(sx, sy+dy)
				for dx := range f {
					ys += int(src.Y[row+dx])
				}
				for dx := 0; dx < f; dx++ {
					ci := src.COffset(sx+dx, sy+dy)
					cbs += int(src.Cb[ci])
					crs += int(src.Cr[ci])
				}
			}
			r, g, bl := color.YCbCrToRGB(uint8(ys/n), uint8(cbs/n), uint8(crs/n))
			di := oy*dst.Stride + ox*4
			dst.Pix[di], dst.Pix[di+1], dst.Pix[di+2], dst.Pix[di+3] = r, g, bl, 255
		}
	}
	return dst
}

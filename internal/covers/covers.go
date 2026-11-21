// Package covers stores book covers on disk as JPEG thumbnails.
package covers

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Width of the stored thumbnail. Large enough for a detail page on a
// high-density phone screen, small enough for a fast library grid.
const Width = 480

type Store struct{ Dir string }

func (s Store) Path(bookID int64) string {
	return filepath.Join(s.Dir, fmt.Sprintf("%d.jpg", bookID))
}

// Save decodes img, scales it to Width and writes it as JPEG. It returns the
// file name relative to Dir.
func (s Store) Save(bookID int64, data []byte) (string, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	b := src.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		return "", fmt.Errorf("empty image")
	}
	w, h := b.Dx(), b.Dy()
	if w > Width {
		h = h * Width / w
		w = Width
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// White background so transparent PNG covers do not turn black in JPEG.
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)

	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return "", err
	}
	path := s.Path(bookID)
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	if err := jpeg.Encode(f, dst, &jpeg.Options{Quality: 85}); err != nil {
		f.Close()
		os.Remove(tmp)
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return filepath.Base(path), os.Rename(tmp, path)
}

func (s Store) Remove(bookID int64) { os.Remove(s.Path(bookID)) }

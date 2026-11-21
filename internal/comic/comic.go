// Package comic reads comic books: CBZ (zip) and CBR (rar) archives, and
// plain folders of images. Pages are listed in natural name order and read
// one at a time straight out of the archive or folder; nothing is unpacked
// to disk.
package comic

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/Alanaktion/weread/internal/natural"
	"github.com/nwaples/rardecode/v2"
)

// Format ids. A "dir" comic is a folder of images; its book_file path is
// the folder.
const (
	CBZ = "cbz"
	CBR = "cbr"
	Dir = "imgdir"
)

// IsComic reports whether a format is read by this package.
func IsComic(format string) bool { return format == CBZ || format == CBR || format == Dir }

var imageExts = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".jfif": "image/jpeg",
	".png": "image/png", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".bmp": "image/bmp",
}

// IsImage reports whether a file name looks like a page image.
func IsImage(name string) bool {
	base := path.Base(name)
	if strings.HasPrefix(base, ".") {
		return false
	}
	_, ok := imageExts[strings.ToLower(path.Ext(base))]
	return ok
}

// maxPage bounds how much of one page is read into memory.
const maxPage = 64 << 20

// Pages lists a comic's page names in reading order: entry names inside an
// archive, or file names in a folder.
func Pages(full, format string) ([]string, error) {
	fi, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	key := cacheKey{full, fi.Size(), fi.ModTime().UnixNano()}
	if p, ok := cache.get(key); ok {
		return p, nil
	}
	var names []string
	switch format {
	case CBZ:
		names, err = zipPages(full)
	case CBR:
		names, err = rarPages(full)
	case Dir:
		names, err = dirPages(full)
	default:
		return nil, fmt.Errorf("not a comic format: %q", format)
	}
	if err != nil {
		return nil, err
	}
	sort.SliceStable(names, func(i, j int) bool { return natural.Less(names[i], names[j]) })
	cache.put(key, names)
	return names, nil
}

func skipEntry(name string) bool {
	return strings.HasPrefix(name, "__MACOSX/") || strings.Contains(name, "/.") || !IsImage(name)
}

func zipPages(full string) ([]string, error) {
	z, err := zip.OpenReader(full)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	var names []string
	for _, f := range z.File {
		if !f.FileInfo().IsDir() && !skipEntry(f.Name) {
			names = append(names, f.Name)
		}
	}
	return names, nil
}

func rarPages(full string) ([]string, error) {
	rfs, err := rardecode.OpenFS(full)
	if err != nil {
		return nil, err
	}
	var names []string
	err = fs.WalkDir(rfs, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && !skipEntry(p) {
			names = append(names, p)
		}
		return nil
	})
	return names, err
}

func dirPages(full string) ([]string, error) {
	entries, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && IsImage(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// ReadPage returns one page's bytes and MIME type.
func ReadPage(full, format, name string) ([]byte, string, error) {
	var data []byte
	var err error
	switch format {
	case CBZ:
		data, err = readZip(full, name)
	case CBR:
		data, err = readRar(full, name)
	case Dir:
		if name != path.Base(name) || !IsImage(name) {
			return nil, "", os.ErrNotExist
		}
		var f *os.File
		if f, err = os.Open(filepath.Join(full, name)); err == nil {
			defer f.Close()
			data, err = io.ReadAll(io.LimitReader(f, maxPage))
		}
	default:
		return nil, "", os.ErrNotExist
	}
	if err != nil {
		return nil, "", err
	}
	ctype := http.DetectContentType(data)
	if !strings.HasPrefix(ctype, "image/") {
		// Sniffing doesn't know every format (AVIF); trust the extension then.
		ctype = imageExts[strings.ToLower(path.Ext(name))]
		if ctype == "" {
			return nil, "", errors.New("page is not an image")
		}
	}
	return data, ctype, nil
}

func readZip(full, name string) ([]byte, error) {
	z, err := zip.OpenReader(full)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name == name {
			if f.UncompressedSize64 > maxPage {
				return nil, errors.New("page too large")
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, maxPage))
		}
	}
	return nil, os.ErrNotExist
}

func readRar(full, name string) ([]byte, error) {
	rfs, err := rardecode.OpenFS(full)
	if err != nil {
		return nil, err
	}
	f, err := rfs.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxPage))
}

// Info is what a comic says about itself (ComicInfo.xml, the de facto
// standard written by ComicRack, Mylar, Kavita and others).
type Info struct {
	Title       string `xml:"Title"`
	Series      string `xml:"Series"`
	Number      string `xml:"Number"`
	Volume      string `xml:"Volume"`
	Summary     string `xml:"Summary"`
	Year        int    `xml:"Year"`
	Month       int    `xml:"Month"`
	Writer      string `xml:"Writer"`
	Penciller   string `xml:"Penciller"`
	Publisher   string `xml:"Publisher"`
	Genre       string `xml:"Genre"`
	Tags        string `xml:"Tags"`
	LanguageISO string `xml:"LanguageISO"`
	Manga       string `xml:"Manga"` // "YesAndRightToLeft" means read right to left
	// Pages is the number of pages found (not read from the XML).
	Pages int `xml:"-"`
	// Cover is the first page's name.
	Cover string `xml:"-"`
}

// RightToLeft reports whether the comic says it's read right to left.
func (i *Info) RightToLeft() bool { return strings.EqualFold(i.Manga, "YesAndRightToLeft") }

// ReadInfo lists the pages and reads ComicInfo.xml when there is one.
func ReadInfo(full, format string) (*Info, error) {
	pages, err := Pages(full, format)
	if err != nil {
		return nil, err
	}
	info := &Info{Pages: len(pages)}
	if len(pages) > 0 {
		info.Cover = pages[0]
	}
	var raw []byte
	switch format {
	case CBZ:
		raw, _ = readNamed(func(match func(string) bool) ([]byte, error) {
			z, err := zip.OpenReader(full)
			if err != nil {
				return nil, err
			}
			defer z.Close()
			for _, f := range z.File {
				if match(f.Name) {
					rc, err := f.Open()
					if err != nil {
						return nil, err
					}
					defer rc.Close()
					return io.ReadAll(io.LimitReader(rc, 1<<20))
				}
			}
			return nil, os.ErrNotExist
		})
	case CBR:
		raw, _ = readNamed(func(match func(string) bool) ([]byte, error) {
			rfs, err := rardecode.OpenFS(full)
			if err != nil {
				return nil, err
			}
			entries, err := rfs.ReadDir(".")
			if err != nil {
				return nil, err
			}
			for _, e := range entries {
				if !e.IsDir() && match(e.Name()) {
					f, err := rfs.Open(e.Name())
					if err != nil {
						return nil, err
					}
					defer f.Close()
					return io.ReadAll(io.LimitReader(f, 1<<20))
				}
			}
			return nil, os.ErrNotExist
		})
	case Dir:
		raw, _ = os.ReadFile(filepath.Join(full, "ComicInfo.xml"))
	}
	if len(raw) > 0 {
		if err := xml.Unmarshal(raw, info); err != nil {
			return info, nil // a broken ComicInfo.xml is ignored, the pages still count
		}
	}
	return info, nil
}

func readNamed(open func(match func(string) bool) ([]byte, error)) ([]byte, error) {
	return open(func(name string) bool { return strings.EqualFold(name, "ComicInfo.xml") })
}

// --- page list cache --------------------------------------------------------

// Listing a big archive for every page request would be wasteful, so the
// last few page lists are kept in memory, keyed by file size and mtime.
type cacheKey struct {
	path        string
	size, mtime int64
}

type pageCache struct {
	mu    sync.Mutex
	items map[cacheKey][]string
	order []cacheKey
}

const cacheSize = 64

var cache = &pageCache{items: map[cacheKey][]string{}}

func (c *pageCache) get(k cacheKey) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.items[k]
	return p, ok
}

func (c *pageCache) put(k cacheKey, p []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[k]; ok {
		return
	}
	if len(c.order) >= cacheSize {
		delete(c.items, c.order[0])
		c.order = c.order[1:]
	}
	c.items[k] = p
	c.order = append(c.order, k)
}

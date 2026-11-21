package store

import (
	"context"
	"encoding/json"
	"path"
	"path/filepath"

	"github.com/Alanaktion/weread/internal/comic"
	"github.com/Alanaktion/weread/internal/meta"
)

// ComicChapter is one file of a comic: an archive or a folder of images.
// A single CBZ is a comic with one chapter.
type ComicChapter struct {
	FileID int64  `json:"fileId"`
	Title  string `json:"title"`
	Format string `json:"format"`
	Pages  int    `json:"pages"`
	Start  int    `json:"start"` // index of the chapter's first page in the book
	Path   string `json:"-"`
	Mtime  int64  `json:"-"`
}

// Comic is what the comic reader needs to page through a book.
type Comic struct {
	BookID    int64          `json:"bookId"`
	Pages     int            `json:"pages"`
	Direction string         `json:"direction"` // "ltr" or "rtl"
	Chapters  []ComicChapter `json:"chapters"`
	Root      string         `json:"-"`
}

// Comic returns a book's chapters in reading order. pageCount fills in
// chapters whose page count isn't known yet (indexed before comics were).
func (s *Store) Comic(ctx context.Context, bookID int64, pageCount func(full, format string) int) (*Comic, error) {
	files, err := s.BookFiles(ctx, bookID)
	if err != nil {
		return nil, err
	}
	var root, typ, key, raw string
	err = s.R.QueryRowContext(ctx, `SELECT src.path, src.type, b.source_key, IFNULL((SELECT raw FROM book_meta WHERE book_id = b.id), '')
		FROM book b JOIN library_source src ON src.id = b.source_id WHERE b.id = ?`, bookID).Scan(&root, &typ, &key, &raw)
	if err != nil {
		return nil, ErrNotFound
	}
	c := &Comic{BookID: bookID, Root: root, Direction: "ltr", Chapters: []ComicChapter{}}
	if typ == TypeManga {
		c.Direction = "rtl"
	}
	var m meta.Metadata
	if json.Unmarshal([]byte(raw), &m) == nil && m.Direction == "rtl" {
		c.Direction = "rtl"
	}
	folder := IsFolderKey(key)
	for _, f := range files {
		if !comic.IsComic(f.Format) {
			continue
		}
		ch := ComicChapter{FileID: f.ID, Format: f.Format, Pages: f.Pages, Path: f.Path, Start: c.Pages}
		ch.Title = stripExt(path.Base(f.Path))
		if ch.Pages == 0 && pageCount != nil {
			ch.Pages = pageCount(filepath.Join(root, filepath.FromSlash(f.Path)), f.Format)
		}
		c.Chapters = append(c.Chapters, ch)
		c.Pages += ch.Pages
		if !folder {
			break // other files are the same comic in another format
		}
	}
	if len(c.Chapters) == 0 {
		return nil, ErrNotFound
	}
	return c, nil
}

// Page finds the chapter holding page n (0-based) and the page's index
// within it.
func (c *Comic) Page(n int) (*ComicChapter, int, bool) {
	for i := range c.Chapters {
		ch := &c.Chapters[i]
		if n >= ch.Start && n < ch.Start+ch.Pages {
			return ch, n - ch.Start, true
		}
	}
	return nil, 0, false
}

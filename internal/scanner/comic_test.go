package scanner

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Alanaktion/weread/internal/store"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 4, 6))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func writeCBZ(t *testing.T, p string, pages int, comicInfo string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	img := pngBytes(t)
	for i := pages; i >= 1; i-- { // out of order on purpose
		w, _ := z.Create(filepath.Join("pages", "p"+itoa(i)+".png"))
		w.Write(img)
	}
	if comicInfo != "" {
		w, _ := z.Create("ComicInfo.xml")
		io.WriteString(w, comicInfo)
	}
	z.Close()
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func itoa(i int) string { return string(rune('0'+i/10)) + string(rune('0'+i%10)) }

// Comics: archives, folders of images grouped as chapters by default, and
// regrouping through folder layouts; plus several libraries side by side.
func TestComicsAndLibraries(t *testing.T) {
	books, comics := t.TempDir(), filepath.Join(t.TempDir(), "comics")
	img := pngBytes(t)
	put := func(root, rel string, data []byte) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(books, "Novel.txt", []byte("a short novel"))
	put(books, "Art/cover.jpg", img) // a book library skips folders of images
	for _, p := range []string{"Chapter 1/001.png", "Chapter 1/002.png", "Chapter 10/001.png", "Chapter 2/001.png", "Chapter 2/002.png", "Chapter 2/003.png"} {
		put(comics, "Big Title/"+p, img)
	}
	put(comics, "Oneshot/01.png", img)
	writeCBZ(t, filepath.Join(comics, "Saga 01.cbz"), 3, `<ComicInfo><Title>Chapter One</Title><Series>Saga</Series><Number>1</Number><Writer>Brian K. Vaughan</Writer><Manga>YesAndRightToLeft</Manga></ComicInfo>`)
	writeCBZ(t, filepath.Join(comics, "Volumes/Vol 1.cbz"), 2, "")
	writeCBZ(t, filepath.Join(comics, "Volumes/Vol 2.cbz"), 2, "")

	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.SyncSources(ctx, []store.SourceConfig{{Path: books}, {Path: comics}}); err != nil {
		t.Fatal(err)
	}
	libs, _ := st.Libraries(ctx)
	if len(libs) != 2 || libs[0].Type != "books" || libs[1].Type != "comics" {
		t.Fatalf("libraries: %+v", libs)
	}
	comicLib := libs[1].ID
	sc := &Scanner{Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Workers: 2}
	scan := func() {
		t.Helper()
		if err := sc.ScanAll(ctx); err != nil {
			t.Fatal(err)
		}
		st.WaitRebuild()
	}
	titles := func(lib int64) map[string]int {
		rows, _ := st.DB.Query(`SELECT title, page_count FROM book WHERE missing_at IS NULL AND source_id = ?`, lib)
		defer rows.Close()
		out := map[string]int{}
		for rows.Next() {
			var title string
			var pages int
			rows.Scan(&title, &pages)
			out[title] = pages
		}
		return out
	}
	scan()

	if got := titles(libs[0].ID); len(got) != 1 {
		t.Fatalf("book library: %v", got)
	}
	got := titles(comicLib)
	want := map[string]int{"Big Title": 6, "Oneshot": 1, "Chapter One": 3, "Vol 1": 2, "Vol 2": 2}
	if len(got) != len(want) {
		t.Fatalf("comics: %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("comics: %v, want %v", got, want)
		}
	}

	bookID := func(title string) int64 {
		var id int64
		st.DB.QueryRow(`SELECT id FROM book WHERE title = ? AND missing_at IS NULL`, title).Scan(&id)
		return id
	}
	// Chapters come in natural order, with page offsets.
	c, err := st.Comic(ctx, bookID("Big Title"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Chapters) != 3 || c.Chapters[0].Title != "Chapter 1" || c.Chapters[1].Title != "Chapter 2" ||
		c.Chapters[2].Title != "Chapter 10" || c.Chapters[2].Start != 5 || c.Pages != 6 || c.Direction != "ltr" {
		t.Fatalf("chapters: %+v", c)
	}
	// ComicInfo: series, number, author and reading direction.
	b, err := st.GetBook(ctx, store.DefaultUserID, bookID("Chapter One"))
	if err != nil {
		t.Fatal(err)
	}
	if b.Series == nil || b.Series.Name != "Saga" || *b.Series.Index != 1 || len(b.Authors) != 1 || !b.HasCover || b.Pages != 3 {
		t.Fatalf("comic info: %+v", b)
	}
	if c, _ := st.Comic(ctx, b.ID, nil); c.Direction != "rtl" {
		t.Fatalf("direction: %s", c.Direction)
	}
	// Covers come from the first page.
	cov, err := st.Cover(ctx, bookID("Big Title"))
	if err != nil || cov.Path != "Big Title/Chapter 1" || cov.Ref != "001.png" {
		t.Fatalf("cover: %+v %v", cov, err)
	}

	// Organize: chapters as separate books, archives as chapters.
	if err := st.SetFolderLayout(ctx, comicLib, "Big Title", "books"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetFolderLayout(ctx, comicLib, "Volumes", "chapters"); err != nil {
		t.Fatal(err)
	}
	scan()
	got = titles(comicLib)
	if _, ok := got["Big Title"]; ok || got["Chapter 2"] != 3 || got["Volumes"] != 4 || len(got) != 6 {
		t.Fatalf("after regrouping: %v", got)
	}
	var dupes int
	st.DB.QueryRow(`SELECT COUNT(*) FROM (SELECT path FROM book_file GROUP BY path HAVING COUNT(*) > 1)`).Scan(&dupes)
	if dupes != 0 {
		t.Fatalf("%d files belong to more than one book", dupes)
	}

	// Back to the default, and an unchanged rescan does no work.
	st.SetFolderLayout(ctx, comicLib, "Big Title", "")
	scan()
	if got := titles(comicLib); got["Big Title"] != 6 || len(got) != 4 {
		t.Fatalf("back to chapters: %v", got)
	}
	scan()
	if s := sc.Status(); s.Added != 0 || s.Updated != 0 {
		t.Fatalf("unchanged rescan: %+v", s)
	}

	// A new page in a chapter folder is picked up.
	time.Sleep(10 * time.Millisecond)
	put(comics, "Big Title/Chapter 10/002.png", img)
	os.Chtimes(filepath.Join(comics, "Big Title/Chapter 10"), time.Now().Add(time.Minute), time.Now().Add(time.Minute))
	scan()
	if got := titles(comicLib); got["Big Title"] != 7 {
		t.Fatalf("new page: %v", got)
	}

	// Library filter.
	_, n, _ := st.ListBooks(ctx, store.DefaultUserID, store.ListParams{Library: comicLib, WithTotal: true})
	if n != 4 {
		t.Fatalf("library filter: %d", n)
	}
}

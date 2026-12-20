package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func libNames(t *testing.T, s *Store) string {
	t.Helper()
	libs, err := s.Libraries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range libs {
		out = append(out, l.Name+"/"+l.Type+"/"+l.NameSource)
	}
	return strings.Join(out, ", ")
}

func TestLibraryNames(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	check := func(want string) {
		t.Helper()
		if got := libNames(t, s); got != want {
			t.Fatalf("got  %s\nwant %s", got, want)
		}
	}

	// Default names come from the type, numbered in order.
	cfg := []SourceConfig{{Path: "/srv/a"}, {Path: "/mnt/b", Type: TypeBooks}, {Path: "/x/manga"}, {Path: "/y", Type: TypeManga}, {Path: "/z", Type: TypeComics}}
	if err := s.SyncSources(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	check("Books/books/default, Books 2/books/default, Manga/manga/default, Manga 2/manga/default, Comics/comics/default")

	// A configured name wins; defaults skip names that are taken.
	cfg[1].Name = "Books"
	if err := s.SyncSources(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	check("Books 2/books/default, Books/books/config, Manga/manga/default, Manga 2/manga/default, Comics/comics/default")

	// Renames in the web app, duplicates refused, empty goes back to default.
	libs, _ := s.Libraries(ctx)
	ln := "Light novels"
	if _, err := s.UpdateLibrary(ctx, libs[0].ID, &ln, nil); err != nil {
		t.Fatal(err)
	}
	dup := "manga"
	if _, err := s.UpdateLibrary(ctx, libs[0].ID, &dup, nil); err == nil {
		t.Fatal("duplicate name accepted")
	}
	check("Light novels/books/custom, Books/books/config, Manga/manga/default, Manga 2/manga/default, Comics/comics/default")

	// A default name follows a type change, and numbering closes up.
	comics := TypeComics
	if _, err := s.UpdateLibrary(ctx, libs[2].ID, nil, &comics); err != nil {
		t.Fatal(err)
	}
	check("Light novels/books/custom, Books/books/config, Comics/comics/default, Manga/manga/default, Comics 2/comics/default")
	empty := ""
	if _, err := s.UpdateLibrary(ctx, libs[0].ID, &empty, nil); err != nil {
		t.Fatal(err)
	}
	// Dropping the configured name makes it a default name again; the
	// removed library's name is free again.
	cfg[1].Name = ""
	if err := s.SyncSources(ctx, cfg[:2]); err != nil {
		t.Fatal(err)
	}
	check("Books/books/default, Books 2/books/default")
}

func TestLegacyLibraryNames(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	// Before names came from types: folder-based defaults and a hand rename.
	s.DB.Exec(`INSERT INTO library_source (kind, path, name, type) VALUES
		('directory', '/srv/ebooks', 'Ebooks', 'books'),
		('directory', '/srv/manga', 'My manga', 'manga')`)
	if err := s.SyncSources(ctx, []SourceConfig{{Path: "/srv/ebooks"}, {Path: "/srv/manga"}}); err != nil {
		t.Fatal(err)
	}
	if got := libNames(t, s); got != "Books/books/default, My manga/manga/custom" {
		t.Fatal(got)
	}
	// Stable on the next start.
	s.SyncSources(ctx, []SourceConfig{{Path: "/srv/ebooks"}, {Path: "/srv/manga"}})
	if got := libNames(t, s); got != "Books/books/default, My manga/manga/custom" {
		t.Fatal(got)
	}
}

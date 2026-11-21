package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestProgressLastWriteWins(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	s.DB.Exec(`INSERT INTO library_source (id, kind, path, name) VALUES (1, 'directory', '/b', 'b')`)
	s.DB.Exec(`INSERT INTO book (id, source_id, source_key, title, sort_title) VALUES (1, 1, 'x', 'X', 'X')`)

	loc, pct := "cfi-a", 0.5
	p, err := s.SaveProgress(ctx, DefaultUserID, 1, ProgressUpdate{Locator: &loc, Percent: &pct})
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != "reading" || p.StartedAt == nil {
		t.Errorf("reading position should mark the book as reading: %+v", p)
	}
	// An older update (offline device) must not overwrite the newer position.
	old := time.Now().Add(-time.Hour)
	loc2, pct2 := "cfi-old", 0.1
	p, _ = s.SaveProgress(ctx, DefaultUserID, 1, ProgressUpdate{Locator: &loc2, Percent: &pct2, UpdatedAt: &old})
	if p.Locator != "cfi-a" {
		t.Errorf("stale update applied: %+v", p)
	}
	fin := "finished"
	p, _ = s.SaveProgress(ctx, DefaultUserID, 1, ProgressUpdate{Status: &fin})
	if p.FinishedAt == nil || p.Locator != "cfi-a" {
		t.Errorf("finish: %+v", p)
	}
	if _, err := s.SaveProgress(ctx, DefaultUserID, 99, ProgressUpdate{Status: &fin}); err != ErrNotFound {
		t.Errorf("missing book: %v", err)
	}
}

func TestFTSQuery(t *testing.T) {
	if got := ftsQuery(`le guin "dark`); got != `"le" "guin" "dark"*` {
		t.Errorf("got %s", got)
	}
}

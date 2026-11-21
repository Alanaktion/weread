package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/Alanaktion/weread/internal/meta"
)

func TestRuleMatch(t *testing.T) {
	cases := []struct {
		folder, pattern, rel string
		want                 map[string]string
	}{
		{"", "{author}/**", "Jane Doe/Stories/One.txt", map[string]string{"author": "Jane Doe"}},
		{"", "{author}/**", "loose.txt", nil},
		{"Fic", "{author}/{series}/{index} - {title}", "Fic/Ann/Saga/02 - The Middle.epub", map[string]string{"author": "Ann", "series": "Saga", "index": "02", "title": "The Middle"}},
		{"Fic", "**/{author} - {title}", "Fic/a/b/Bob Roe - Tale.kepub.epub", map[string]string{"author": "Bob Roe", "title": "Tale"}},
		{"Fic", "**/{author} - {title}", "Other/Bob Roe - Tale.txt", nil},
		{"", "{*}/{title} ({year})", "x/Dune (1965).epub", map[string]string{"title": "Dune", "year": "1965"}},
	}
	for _, c := range cases {
		r := &Rule{Folder: c.folder, Pattern: c.pattern}
		if err := r.compile(); err != nil {
			t.Fatalf("%s: %v", c.pattern, err)
		}
		got, ok := r.match(c.rel)
		if (c.want == nil) != !ok {
			t.Errorf("%s on %s: matched=%v", c.pattern, c.rel, ok)
			continue
		}
		for k, v := range c.want {
			if got[k] != v {
				t.Errorf("%s on %s: %s=%q want %q", c.pattern, c.rel, k, got[k], v)
			}
		}
	}
	if err := (&Rule{Pattern: "{autor}/**"}).compile(); err == nil {
		t.Error("unknown placeholder should be rejected")
	}
	if err := (&Rule{}).compile(); err == nil {
		t.Error("empty rule should be rejected")
	}
}

func TestRulesApply(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	s.DB.Exec(`INSERT INTO library_source (id, kind, path, name) VALUES (1, 'directory', '/b', 'b')`)
	add := func(id int64, rel string, raw *meta.Metadata) {
		tx, _ := s.DB.BeginTx(ctx, nil)
		tx.ExecContext(ctx, `INSERT INTO book (id, source_id, source_key, title, sort_title) VALUES (?, 1, ?, '', '')`, id, rel)
		tx.ExecContext(ctx, `INSERT INTO book_file (book_id, format, path, size, mtime) VALUES (?, 'txt', ?, 1, 1)`, id, rel)
		SaveRawMeta(ctx, tx, id, raw)
		if err := s.ApplyMeta(ctx, tx, id, raw, rel); err != nil {
			t.Fatal(err)
		}
		tx.Commit()
	}
	add(1, "Fanfic/Jane_Doe/first_story.txt", &meta.Metadata{})
	add(2, "Fanfic/Jane_Doe/Second.txt", &meta.Metadata{})
	add(3, "Fanfic/Bob/real.epub", &meta.Metadata{Title: "Real", Authors: []string{"Real Author"}})
	add(4, "Other/x.txt", &meta.Metadata{})

	r := &Rule{Folder: "Fanfic", Pattern: "{author}/**", Tags: []string{"fanfic"}, Enabled: true}
	p, err := s.PreviewRule(ctx, r, 10)
	if err != nil || p.InFolder != 3 || p.Matched != 3 || p.Samples[2].After.Authors[0] != "Jane Doe" || len(p.Samples[2].Before.Authors) != 0 {
		t.Fatalf("preview: %v %+v", err, p)
	}
	saved, n, err := s.SaveRule(ctx, r)
	if err != nil || n != 3 || saved.ID == 0 {
		t.Fatalf("save: %v %d", err, n)
	}
	s.WaitRebuild()
	b, _ := s.GetBook(ctx, DefaultUserID, 1)
	if b.Authors[0].Name != "Jane Doe" || b.Title != "first story" {
		t.Errorf("book 1: %+v %q", b.Authors, b.Title)
	}
	b, _ = s.GetBook(ctx, DefaultUserID, 3)
	if b.Authors[0].Name != "Real Author" {
		t.Errorf("fill mode must keep the file's author: %+v", b.Authors)
	}
	if _, n, _ := s.ListBooks(ctx, DefaultUserID, ListParams{Query: "tag:fanfic", WithTotal: true}); n != 3 {
		t.Errorf("rule tag: %d", n)
	}
	// Replace mode wins over the file; the user's own edit still wins.
	s.EditBooks(ctx, []int64{2}, map[string]json.RawMessage{"authors": json.RawMessage(`["Me"]`)}, false)
	saved.Mode = "replace"
	s.SaveRule(ctx, saved)
	s.WaitRebuild()
	b3, _ := s.GetBook(ctx, DefaultUserID, 3)
	b2, _ := s.GetBook(ctx, DefaultUserID, 2)
	if b3.Authors[0].Name != "Bob" || b2.Authors[0].Name != "Me" {
		t.Errorf("replace: %+v %+v", b3.Authors, b2.Authors)
	}
	if _, n, _ := s.ListBooks(ctx, DefaultUserID, ListParams{Folder: "Fanfic/Jane_Doe", WithTotal: true}); n != 2 {
		t.Errorf("folder filter: %d", n)
	}
	folders, loose, _ := s.Folders(ctx, 0, "")
	if len(folders) != 2 || folders[0].Name != "Fanfic" || folders[0].Books != 3 || loose != 0 {
		t.Errorf("folders: %+v %d", folders, loose)
	}
	// Deleting the rule restores what the files say.
	if n, err := s.DeleteRule(ctx, saved.ID); err != nil || n != 3 {
		t.Errorf("delete: %d %v", n, err)
	}
	s.WaitRebuild()
	b, _ = s.GetBook(ctx, DefaultUserID, 1)
	if len(b.Authors) != 0 {
		t.Errorf("after delete: %+v", b.Authors)
	}
}

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/Alanaktion/weread/internal/meta"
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

func TestListsAndFavorites(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	s.DB.Exec(`INSERT INTO library_source (id, kind, path, name) VALUES (1, 'directory', '/b', 'b')`)
	for i, title := range []string{"Alpha", "Bravo", "Charlie"} {
		s.DB.Exec(`INSERT INTO book (id, source_id, source_key, title, sort_title) VALUES (?, 1, ?, ?, ?)`, i+1, title, title, title)
	}
	l, err := s.CreateList(ctx, DefaultUserID, "  To read  ", "", "")
	if err != nil || l.Name != "To read" {
		t.Fatalf("create: %v %+v", err, l)
	}
	if _, err := s.CreateList(ctx, DefaultUserID, " ", "", ""); err == nil {
		t.Error("empty name should fail")
	}
	for _, id := range []int64{3, 1, 2, 1} {
		if err := s.AddToList(ctx, DefaultUserID, l.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	titles := func() []string {
		books, total, err := s.ListBooks(ctx, DefaultUserID, ListParams{ListID: l.ID, WithTotal: true})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, b := range books {
			out = append(out, b.Title)
		}
		if total != len(out) {
			t.Errorf("total %d != %d", total, len(out))
		}
		return out
	}
	if got := fmt.Sprint(titles()); got != "[Charlie Alpha Bravo]" {
		t.Errorf("list order = %s", got)
	}
	if err := s.MoveInList(ctx, DefaultUserID, l.ID, 2, 0); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(titles()); got != "[Bravo Charlie Alpha]" {
		t.Errorf("after move = %s", got)
	}
	s.RemoveFromList(ctx, DefaultUserID, l.ID, 3)
	got, _ := s.GetList(ctx, DefaultUserID, l.ID)
	if got.Count != 2 || len(got.Preview) != 0 {
		t.Errorf("list = %+v", got)
	}
	if err := s.AddToList(ctx, DefaultUserID+1, l.ID, 1); err != ErrNotFound {
		t.Errorf("other user's list: %v", err)
	}

	if err := s.SetFavorite(ctx, DefaultUserID, 2, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFavorite(ctx, DefaultUserID, 99, true); err != ErrNotFound {
		t.Errorf("missing book: %v", err)
	}
	favs, _, _ := s.ListBooks(ctx, DefaultUserID, ListParams{Favorite: true})
	if len(favs) != 1 || favs[0].ID != 2 || !favs[0].Favorite {
		t.Errorf("favorites = %+v", favs)
	}
	b, _ := s.GetBook(ctx, DefaultUserID, 2)
	if !b.Favorite || len(b.Lists) != 1 || b.Lists[0].Name != "To read" {
		t.Errorf("book = %+v", b)
	}
}

func TestHomeUpNext(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	s.DB.Exec(`INSERT INTO library_source (id, kind, path, name) VALUES (1, 'directory', '/b', 'b')`)
	s.DB.Exec(`INSERT INTO series (id, name, sort_name) VALUES (1, 'Saga', 'Saga')`)
	for i := 1; i <= 4; i++ {
		s.DB.Exec(`INSERT INTO book (id, source_id, source_key, title, sort_title, series_id, series_index) VALUES (?, 1, ?, ?, ?, 1, ?)`,
			i, fmt.Sprint(i), fmt.Sprint("Book ", i), fmt.Sprint("Book ", i), i)
	}
	s.DB.Exec(`INSERT INTO book (id, source_id, source_key, title, sort_title) VALUES (5, 1, '5', 'Loose', 'Loose')`)
	fin := "finished"
	s.SaveProgress(ctx, DefaultUserID, 2, ProgressUpdate{Status: &fin})
	l, _ := s.CreateList(ctx, DefaultUserID, "Pile", "", "")
	s.AddToList(ctx, DefaultUserID, l.ID, 5)

	h, err := s.Home(ctx, DefaultUserID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, u := range h.UpNext {
		got = append(got, u.Book.Title+" / "+u.Reason)
	}
	if fmt.Sprint(got) != "[Book 3 / Next in Saga Loose / Next in Pile]" {
		t.Errorf("up next = %v", got)
	}
	if len(h.Recent) != 5 {
		t.Errorf("recent = %d", len(h.Recent))
	}
}

func TestParseQuery(t *testing.T) {
	f := parseQuery(`dragons author:"le guin" is:unread format:.EPUB tag:fantasy note:x is:bogus`)
	if f.text != "dragons note:x is:bogus" || f.author[0] != "le guin" || f.status != "unread" ||
		f.format[0] != "epub" || f.tag[0] != "fantasy" {
		t.Errorf("got %+v", f)
	}
	if f := parseQuery("is:fav"); !f.favorite || f.text != "" {
		t.Errorf("got %+v", f)
	}
}

func TestFieldFilters(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	s.DB.Exec(`INSERT INTO library_source (id, kind, path, name) VALUES (1, 'directory', '/b', 'b')`)
	s.DB.Exec(`INSERT INTO author (id, name, sort_name) VALUES (1, 'Ursula K. Le Guin', 'Le Guin'), (2, 'Frank Herbert', 'Herbert')`)
	s.DB.Exec(`INSERT INTO book (id, source_id, source_key, title, sort_title, language) VALUES
		(1, 1, 'a', 'A Wizard of Earthsea', 'Wizard', 'en'), (2, 1, 'b', 'Dune', 'Dune', 'en-US'), (3, 1, 'c', 'Der Wüstenplanet', 'Der', 'de')`)
	s.DB.Exec(`INSERT INTO book_author (book_id, author_id) VALUES (1, 1), (2, 2), (3, 2)`)
	s.DB.Exec(`INSERT INTO book_file (book_id, format, path, size, mtime) VALUES (1, 'epub', 'a.epub', 1, 1), (2, 'mobi', 'b.mobi', 1, 1), (3, 'epub', 'c.epub', 1, 1)`)
	for id := int64(1); id <= 3; id++ {
		ReindexFTS(ctx, s.DB, id)
	}
	fin := "finished"
	s.SaveProgress(ctx, DefaultUserID, 3, ProgressUpdate{Status: &fin})
	cases := map[string]string{
		`author:herbert`:            "[Der Wüstenplanet Dune]",
		`author:herbert lang:en`:    "[Dune]",
		`format:epub is:unread`:     "[A Wizard of Earthsea]",
		`author:"le guin" earthsea`: "[A Wizard of Earthsea]",
		`is:finished`:               "[Der Wüstenplanet]",
	}
	for q, want := range cases {
		books, _, err := s.ListBooks(ctx, DefaultUserID, ListParams{Query: q})
		if err != nil {
			t.Fatal(q, err)
		}
		var got []string
		for _, b := range books {
			got = append(got, b.Title)
		}
		if fmt.Sprint(got) != want {
			t.Errorf("%s: got %v want %s", q, got, want)
		}
	}
}

func TestTagsAndBulk(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	s.DB.Exec(`INSERT INTO library_source (id, kind, path, name) VALUES (1, 'directory', '/b', 'b')`)
	for i := 1; i <= 3; i++ {
		s.DB.Exec(`INSERT INTO book (id, source_id, source_key, title, sort_title) VALUES (?, 1, ?, ?, ?)`, i, fmt.Sprint(i), fmt.Sprint("B", i), fmt.Sprint("B", i))
		ReindexFTS(ctx, s.DB, int64(i))
	}
	tag, err := s.AddTag(ctx, DefaultUserID, 1, "  comfort   read ")
	if err != nil || tag.Name != "comfort read" {
		t.Fatalf("add tag: %v %+v", err, tag)
	}
	if n, err := s.Bulk(ctx, DefaultUserID, BulkAction{BookIDs: []int64{1, 2, 3, 99}, Action: "tag", Tag: "comfort read"}); err != nil || n != 3 {
		t.Errorf("bulk tag: %d %v", n, err)
	}
	books, _, _ := s.ListBooks(ctx, DefaultUserID, ListParams{Query: "tag:comfort"})
	if len(books) != 3 {
		t.Errorf("tag filter found %d", len(books))
	}
	if books, _, _ := s.ListBooks(ctx, DefaultUserID, ListParams{Query: "comfort"}); len(books) != 3 {
		t.Errorf("user tags should be searchable, found %d", len(books))
	}
	tags, total, _ := s.Tags(ctx, FacetParams{})
	if total != 1 || tags[0].Count != 3 || tags[0].Detail != "Your tag" {
		t.Errorf("tags = %+v", tags)
	}
	s.Bulk(ctx, DefaultUserID, BulkAction{BookIDs: []int64{1, 2, 3}, Action: "untag", Tag: "comfort read"})
	if _, total, _ := s.Tags(ctx, FacetParams{}); total != 0 {
		t.Errorf("unused user tags should be removed, total %d", total)
	}
	if n, _ := s.Bulk(ctx, DefaultUserID, BulkAction{BookIDs: []int64{1, 2}, Action: "favorite"}); n != 2 {
		t.Errorf("bulk favorite %d", n)
	}
	if n, _ := s.Bulk(ctx, DefaultUserID, BulkAction{BookIDs: []int64{1, 2}, Action: "status", Status: "finished"}); n != 2 {
		t.Errorf("bulk status %d", n)
	}
	if _, err := s.Bulk(ctx, DefaultUserID, BulkAction{BookIDs: []int64{1}, Action: "explode"}); err == nil {
		t.Error("unknown action should fail")
	}
}

func TestJumpAndSimilar(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	s.DB.Exec(`INSERT INTO library_source (id, kind, path, name) VALUES (1, 'directory', '/b', 'b')`)
	titles := []string{"1984", "apple", "Avalanche", "banana", "Cherry", "zebra"}
	descs := []string{"", "dragons and wizards", "glaciers mountains", "dragons wizardry kingdom", "", ""}
	for i, title := range titles {
		id := i + 1
		s.DB.Exec(`INSERT INTO book (id, source_id, source_key, title, sort_title, description) VALUES (?, 1, ?, ?, ?, ?)`,
			id, fmt.Sprint(id), title, title, descs[i])
		ReindexFTS(ctx, s.DB, int64(id))
	}
	jumps, err := s.JumpLetters(ctx, DefaultUserID, ListParams{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]int{}
	for _, j := range jumps {
		got[j.Letter] = [2]int{j.Offset, j.Count}
	}
	want := map[string][2]int{"#": {0, 1}, "A": {1, 2}, "B": {3, 1}, "C": {4, 1}, "D": {5, 0}, "Z": {5, 1}}
	for l, w := range want {
		if got[l] != w {
			t.Errorf("%s = %v, want %v", l, got[l], w)
		}
	}
	// Offsets must match ListBooks paging.
	page, _, _ := s.ListBooks(ctx, DefaultUserID, ListParams{Limit: 1, Offset: got["B"][0]})
	if len(page) != 1 || page[0].Title != "banana" {
		t.Errorf("offset for B lands on %+v", page)
	}

	s.Bulk(ctx, DefaultUserID, BulkAction{BookIDs: []int64{2, 3, 4}, Action: "tag", Tag: "fantasy"})
	narrow, err := s.JumpLetters(ctx, DefaultUserID, ListParams{Query: "tag:fantasy"})
	if err != nil || narrow[1].Count != 2 || narrow[2].Offset != 2 || narrow[2].Count != 1 {
		t.Errorf("narrow jumps: %v %+v", err, narrow[:3])
	}
	sim, err := s.Similar(ctx, DefaultUserID, 2, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(sim) < 2 || sim[0].ID != 4 {
		t.Errorf("similar to 2: %+v", sim)
	}
}

func TestSmartListsFacetsStats(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	s.DB.Exec(`INSERT INTO library_source (id, kind, path, name) VALUES (1, 'directory', '/b', 'b')`)
	for i := 1; i <= 4; i++ {
		lang := "en"
		if i == 4 {
			lang = "de-DE"
		}
		s.DB.Exec(`INSERT INTO book (id, source_id, source_key, title, sort_title, language) VALUES (?, 1, ?, ?, ?, ?)`, i, fmt.Sprint(i), fmt.Sprint("B", i), fmt.Sprint("B", i), lang)
		s.DB.Exec(`INSERT INTO book_file (book_id, path, format, size, mtime, hash) VALUES (?, ?, 'epub', 1, 0, '')`, i, fmt.Sprint(i, ".epub"))
		ReindexFTS(ctx, s.DB, int64(i))
	}
	s.Bulk(ctx, DefaultUserID, BulkAction{BookIDs: []int64{1, 2, 3}, Action: "tag", Tag: "space"})
	s.Bulk(ctx, DefaultUserID, BulkAction{BookIDs: []int64{1}, Action: "status", Status: "finished"})

	if _, err := s.CreateList(ctx, DefaultUserID, "Nothing", "", "sort=added"); err == nil {
		t.Error("smart list without a filter should be rejected")
	}
	l, err := s.CreateList(ctx, DefaultUserID, "Space", "", "q=tag%3Aspace&sort=title&limit=3")
	if err != nil {
		t.Fatal(err)
	}
	if l.Query != "q=tag%3Aspace&sort=title" || l.Count != 3 || l.Unread != 2 {
		t.Errorf("smart list = %+v", l)
	}
	books, total, _ := s.ListBooks(ctx, DefaultUserID, ListParams{ListID: l.ID, WithTotal: true, Status: "unread"})
	if total != 2 || len(books) != 2 {
		t.Errorf("smart list books: %d", total)
	}
	if err := s.AddToList(ctx, DefaultUserID, l.ID, 4); !errors.Is(err, ErrInvalid) {
		t.Errorf("adding to a smart list: %v", err)
	}

	f, err := s.Facets(ctx, DefaultUserID, ListParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Formats) != 1 || f.Formats[0].Count != 4 || len(f.Languages) != 2 || f.Languages[0] != (FacetCount{"en", "", 3}) || f.Tags[0].Count != 3 {
		t.Errorf("facets = %+v", f)
	}
	if _, n, _ := s.ListBooks(ctx, DefaultUserID, ListParams{Language: "de", Format: "epub", WithTotal: true}); n != 1 {
		t.Errorf("lang+format filter: %d", n)
	}

	st, err := s.ReadingStats(ctx, DefaultUserID)
	if err != nil {
		t.Fatal(err)
	}
	if st.FinishedTotal != 1 || st.FinishedThisYear != 1 || st.DaysRead != 1 || st.CurrentStreak != 1 || len(st.PerMonth) != 12 || st.PerMonth[11].Count != 1 {
		t.Errorf("stats = %+v", st)
	}
}

func TestStreaks(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.Local)
	cur, long := streaks([]string{"2026-03-01", "2026-03-02", "2026-03-03", "2026-03-07", "2026-03-08", "2026-03-09"}, now)
	if cur != 3 || long != 3 {
		t.Errorf("streaks = %d %d", cur, long)
	}
	if cur, _ := streaks([]string{"2026-03-05"}, now); cur != 0 {
		t.Errorf("stale streak = %d", cur)
	}
}

func TestLengthAndSizeFilters(t *testing.T) {
	for _, c := range []struct {
		in    string
		bytes bool
		want  numRange
		ok    bool
	}{
		{">200k", false, numRange{200001, 0}, true},
		{"40k-100k", false, numRange{40000, 100000}, true},
		{"<1mb", true, numRange{0, 1<<20 - 1}, true},
		{"5", true, numRange{}, false},
		{"2-", true, numRange{2 << 20, 0}, true},
		{"abc", false, numRange{}, false},
	} {
		got, ok := parseRange(c.in, c.bytes)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("parseRange(%q) = %+v %v", c.in, got, ok)
		}
	}

	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	s.DB.Exec(`INSERT INTO library_source (id, kind, path, name) VALUES (1, 'directory', '/b', 'b')`)
	words := []int{0, 20000, 80000, 300000}
	sizes := []int64{500 << 10, 2 << 20, 3 << 20, 30 << 20}
	for i := range words {
		s.DB.Exec(`INSERT INTO book (id, source_id, source_key, title, sort_title, word_count, file_size) VALUES (?, 1, ?, ?, ?, ?, ?)`,
			i+1, fmt.Sprint(i), fmt.Sprint("B", i), fmt.Sprint("B", i), words[i], sizes[i])
		ReindexFTS(ctx, s.DB, int64(i+1))
	}
	s.Bulk(ctx, DefaultUserID, BulkAction{BookIDs: []int64{2, 3, 4}, Action: "tag", Tag: "a"})
	s.Bulk(ctx, DefaultUserID, BulkAction{BookIDs: []int64{3, 4}, Action: "tag", Tag: "b"})
	tags, _, _ := s.Tags(ctx, FacetParams{})
	var ta, tb int64
	for _, tg := range tags {
		if tg.Name == "a" {
			ta = tg.ID
		} else {
			tb = tg.ID
		}
	}
	count := func(p ListParams) int {
		p.WithTotal = true
		_, n, err := s.ListBooks(ctx, DefaultUserID, p)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(ListParams{Words: "<40k"}); n != 1 {
		t.Errorf("short books: %d (unknown length must not count)", n)
	}
	if n := count(ListParams{Query: "words:>50k size:<5mb"}); n != 1 {
		t.Errorf("query ranges: %d", n)
	}
	if n := count(ListParams{Size: ">20mb"}); n != 1 {
		t.Errorf("big files: %d", n)
	}
	if n := count(ListParams{TagIDs: []int64{ta, tb}}); n != 2 {
		t.Errorf("both tags: %d", n)
	}
	books, _, _ := s.ListBooks(ctx, DefaultUserID, ListParams{Sort: "shortest", Limit: 2})
	if books[0].Words != 20000 {
		t.Errorf("shortest first: %+v", books[0])
	}
	f, _ := s.Facets(ctx, DefaultUserID, ListParams{TagIDs: []int64{ta}})
	if f.Length[0].Count != 1 || f.Length[3].Count != 1 || f.Size[1].Count != 2 || len(f.SelectedTags) != 1 || f.SelectedTags[0].Label != "a" {
		t.Errorf("facets: %+v", f)
	}
}

func TestOverrides(t *testing.T) {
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
		if err := SaveRawMeta(ctx, tx, id, raw); err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyMeta(ctx, tx, id, raw, rel); err != nil {
			t.Fatal(err)
		}
		tx.Commit()
	}
	add(1, "Loose/chapter_one.txt", &meta.Metadata{})
	add(2, "Loose/two.txt", &meta.Metadata{Title: "Two", Authors: []string{"File Author"}})

	b, _ := s.GetBook(ctx, DefaultUserID, 1)
	if b.Title != "chapter one" {
		t.Errorf("file-name title = %q", b.Title)
	}
	if _, n, _ := s.ListBooks(ctx, DefaultUserID, ListParams{Query: "missing:metadata", WithTotal: true}); n != 1 {
		t.Errorf("missing:metadata = %d", n)
	}
	if _, n, _ := s.ListBooks(ctx, DefaultUserID, ListParams{Query: "missing:author", WithTotal: true}); n != 1 {
		t.Errorf("missing:author = %d", n)
	}

	ch := map[string]json.RawMessage{"authors": json.RawMessage(`["Jane Doe"]`), "series": json.RawMessage(`"Loose Ends"`)}
	if n, err := s.EditBooks(ctx, []int64{2, 1}, ch, true); err != nil || n != 2 {
		t.Fatalf("edit: %d %v", n, err)
	}
	b, _ = s.GetBook(ctx, DefaultUserID, 1)
	if len(b.Authors) != 1 || b.Authors[0].Name != "Jane Doe" || b.Series == nil || *b.Series.Index != 2 {
		t.Errorf("after edit: %+v %+v", b.Authors, b.Series)
	}
	if books, _, _ := s.ListBooks(ctx, DefaultUserID, ListParams{Query: "doe"}); len(books) != 2 {
		t.Errorf("search after edit found %d", len(books))
	}
	// Clearing the edit brings back what the file says.
	s.EditBooks(ctx, []int64{2}, map[string]json.RawMessage{"authors": json.RawMessage(`null`)}, false)
	d, err := s.Details(ctx, 2)
	if err != nil || d.Effective.Authors[0] != "File Author" || d.Override.Series == nil || d.Override.Authors != nil {
		t.Errorf("details: %v %+v", err, d)
	}
	if _, err := s.EditBooks(ctx, []int64{1}, map[string]json.RawMessage{"title": json.RawMessage(`""`)}, false); err == nil {
		t.Error("empty title should be rejected")
	}
	if _, err := s.EditBooks(ctx, []int64{1}, map[string]json.RawMessage{"bogus": json.RawMessage(`1`)}, false); err == nil {
		t.Error("unknown field should be rejected")
	}
}

package scanner

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Alanaktion/weread/internal/store"
)

// Combining text files into one book must survive rescans, part edits and
// moves, and splitting must give every file its own book again.
func TestCombinedBooksAcrossScans(t *testing.T) {
	lib := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(lib, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"1", "2", "10"} {
		write("Jane Doe/Saga/Saga "+n+".txt", strings.Repeat("word ", 100)+"chapter "+n)
	}
	write("Jane Doe/Other.txt", "other book")

	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.SyncSources(ctx, []store.SourceConfig{{Path: lib}}); err != nil {
		t.Fatal(err)
	}
	sc := &Scanner{Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Workers: 2}
	scan := func() {
		t.Helper()
		if err := sc.ScanAll(ctx); err != nil {
			t.Fatal(err)
		}
	}
	count := func() int {
		var n int
		st.DB.QueryRow(`SELECT COUNT(*) FROM book WHERE missing_at IS NULL`).Scan(&n)
		return n
	}
	scan()
	if n := count(); n != 4 {
		t.Fatalf("books after first scan: %d", n)
	}

	plan, err := st.PlanCombine(ctx, nil, 0, "Jane Doe/Saga")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Parts) != 3 || plan.Title != "Saga" || plan.Parts[2].Path != "Jane Doe/Saga/Saga 10.txt" {
		t.Fatalf("plan: %+v", plan)
	}
	var ids []int64
	for _, p := range plan.Parts {
		ids = append(ids, p.BookID)
	}
	st.DB.Exec(`INSERT INTO favorite (user_id, book_id) VALUES (1, ?)`, ids[1])
	id, err := st.Combine(ctx, store.CombineInput{BookIDs: ids, Title: "The Saga", Authors: []string{"Jane Doe"}})
	if err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 2 {
		t.Fatalf("books after combining: %d", n)
	}
	var fav, words int
	st.DB.QueryRow(`SELECT COUNT(*) FROM favorite WHERE book_id = ?`, id).Scan(&fav)
	st.DB.QueryRow(`SELECT word_count FROM book WHERE id = ?`, id).Scan(&words)
	if fav != 1 || words < 300 {
		t.Errorf("favorite %d, words %d", fav, words)
	}

	// Rescans keep the parts with the combined book.
	scan()
	if n := count(); n != 2 {
		t.Fatalf("books after rescan: %d", n)
	}
	// A changed part updates the book's totals; a moved part keeps its place.
	write("Jane Doe/Saga/Saga 2.txt", strings.Repeat("word ", 500))
	future := time.Now().Add(time.Minute)
	os.Chtimes(filepath.Join(lib, "Jane Doe/Saga/Saga 2.txt"), future, future)
	os.Rename(filepath.Join(lib, "Jane Doe/Saga/Saga 10.txt"), filepath.Join(lib, "Jane Doe/Saga/Saga 3.txt"))
	scan()
	if n := count(); n != 2 {
		t.Fatalf("books after edit and move: %d", n)
	}
	parts, err := st.BundleParts(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 3 || !strings.HasSuffix(parts[2].Path, "Saga 3.txt") {
		t.Fatalf("parts after move: %+v", parts)
	}
	st.DB.QueryRow(`SELECT word_count FROM book WHERE id = ?`, id).Scan(&words)
	if words < 600 {
		t.Errorf("words after edit: %d", words)
	}

	// Reorder, then split one part off, then the rest.
	if err := st.ReorderParts(ctx, id, []int64{parts[2].FileID, parts[0].FileID, parts[1].FileID}); err != nil {
		t.Fatal(err)
	}
	got, _ := st.BundleParts(ctx, id)
	if got[0].FileID != parts[2].FileID {
		t.Errorf("order: %+v", got)
	}
	if _, err := st.Split(ctx, id, []int64{parts[0].FileID}); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 3 {
		t.Fatalf("books after splitting one part: %d", n)
	}
	newIDs, err := st.Split(ctx, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(newIDs) != 2 || count() != 4 {
		t.Fatalf("split: %v, %d books", newIDs, count())
	}
	st.DB.QueryRow(`SELECT COUNT(*) FROM favorite WHERE book_id IN (?, ?)`, newIDs[0], newIDs[1]).Scan(&fav)
	if fav != 2 {
		t.Errorf("favorites copied to split books: %d", fav)
	}
	scan()
	if n := count(); n != 4 {
		t.Fatalf("books after final scan: %d", n)
	}
	var total int
	st.DB.QueryRow(`SELECT COUNT(*) FROM book`).Scan(&total)
	if total != 4 {
		t.Errorf("leftover book rows: %d", total)
	}
}

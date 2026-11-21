package store

// Combined books: several plain-text files (usually one per chapter) read as
// a single book. The combined book is an ordinary book row that owns the
// files, numbered by book_file.part. Nothing on disk changes: combining moves
// the files' rows to a new book, and splitting gives each file its own book
// again. The scanner keeps combined parts with their book (see scanner).

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Alanaktion/weread/internal/meta"
)

// maxParts caps one combined book; more than this is almost certainly a
// mistake (a whole library selected) and would make a huge reader file.
const maxParts = 2000

// bundleRel is the path rules and the file-name fallback see for a combined
// book: a file named after the book, next to its first part. So a rule like
// {author}/** still works, and the first chapter's name doesn't leak into
// the book's details.
func bundleRel(firstPart, title string) string {
	dir := path.Dir(firstPart)
	name := strings.ReplaceAll(title, "/", "-")
	if name == "" {
		name = "Untitled"
	}
	if dir == "." {
		return name + ".txt"
	}
	return dir + "/" + name + ".txt"
}

// IsBundleKey reports whether a book's source key marks a combined book.
func IsBundleKey(k string) bool { return strings.HasPrefix(k, "bundle:") }

// PartTitle names a part from its file name: "03 - The Storm.txt" is
// "The Storm", "Chapter 3.txt" stays "Chapter 3".
func PartTitle(rel string) string {
	name := tidy(stripExt(path.Base(rel)))
	if rest := leadingNumRe.ReplaceAllString(name, ""); rest != "" && rest != name {
		return rest
	}
	return name
}

var leadingNumRe = regexp.MustCompile(`^\d+\s*[-.)_:]\s*`)

// CombinePart is one file in a planned combined book.
type CombinePart struct {
	BookID int64  `json:"bookId"`
	FileID int64  `json:"fileId"`
	Title  string `json:"title"`
	Path   string `json:"path"`
	Words  int    `json:"words"`
	Size   int64  `json:"size"`
}

// CombinePlan is what combining a set of books would produce, for review.
type CombinePlan struct {
	Parts    []CombinePart `json:"parts"`
	Title    string        `json:"title"`
	Authors  []string      `json:"authors"`
	Skipped  []string      `json:"skipped"`  // books that can't be parts (not plain text)
	Combined int           `json:"combined"` // already-combined books among them, which get merged
}

type partRow struct {
	CombinePart
	sourceID int64
	format   string
	nfiles   int
	bundle   bool
}

// partsOf loads candidate parts for the given books, in the given order;
// combined books expand to their parts.
func partsOf(ctx context.Context, q querier, bookIDs []int64) ([]partRow, []string, error) {
	var out []partRow
	var skipped []string
	seen := map[int64]bool{}
	for _, id := range bookIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		rows, err := q.QueryContext(ctx, `SELECT b.id, f.id, b.title, f.path, CASE WHEN f.part > 0 THEN f.words ELSE b.word_count END,
				f.size, b.source_id, f.format, f.part > 0,
				(SELECT COUNT(*) FROM book_file x WHERE x.book_id = b.id)
			FROM book b JOIN book_file f ON f.book_id = b.id
			WHERE b.id = ? AND b.missing_at IS NULL ORDER BY f.part, f.id`, id)
		if err != nil {
			return nil, nil, err
		}
		var got []partRow
		for rows.Next() {
			var p partRow
			if err := rows.Scan(&p.BookID, &p.FileID, &p.Title, &p.Path, &p.Words, &p.Size, &p.sourceID, &p.format, &p.bundle, &p.nfiles); err != nil {
				rows.Close()
				return nil, nil, err
			}
			if p.bundle {
				p.Title = PartTitle(p.Path)
			}
			got = append(got, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
		if len(got) == 0 {
			continue
		}
		if !got[0].bundle && (got[0].nfiles != 1 || got[0].format != "txt") {
			skipped = append(skipped, got[0].Title)
			continue
		}
		out = append(out, got...)
	}
	return out, skipped, nil
}

// PlanCombine previews combining books, or the plain-text books directly
// in folder when bookIDs is empty. Parts come back in natural file-name
// order ("2" before "10"), which the caller may change.
func (s *Store) PlanCombine(ctx context.Context, bookIDs []int64, folder string) (*CombinePlan, error) {
	if len(bookIDs) == 0 {
		folder = strings.Trim(folder, "/")
		c, args := "1", []any(nil)
		if folder != "" {
			lo, hi := prefixRange(folder)
			c, args = `f.path >= ? AND f.path < ?`, []any{lo, hi}
		}
		rows, err := s.R.QueryContext(ctx, `SELECT DISTINCT b.id, f.path FROM book b JOIN book_file f ON f.book_id = b.id
			WHERE b.missing_at IS NULL AND (f.format = 'txt' OR f.part > 0) AND `+c, args...)
		if err != nil {
			return nil, err
		}
		seen := map[int64]bool{}
		for rows.Next() {
			var id int64
			var p string
			if err := rows.Scan(&id, &p); err != nil {
				rows.Close()
				return nil, err
			}
			rest := p
			if folder != "" {
				rest = strings.TrimPrefix(p, folder+"/")
			}
			if !strings.Contains(rest, "/") && !seen[id] {
				seen[id] = true
				bookIDs = append(bookIDs, id)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	parts, skipped, err := partsOf(ctx, s.R, bookIDs)
	if err != nil {
		return nil, err
	}
	plan := &CombinePlan{Parts: []CombinePart{}, Authors: []string{}, Skipped: skipped}
	if skipped == nil {
		plan.Skipped = []string{}
	}
	sort.SliceStable(parts, func(i, j int) bool { return naturalLess(parts[i].Path, parts[j].Path) })
	bundles := map[int64]bool{}
	titles := make([]string, 0, len(parts))
	for _, p := range parts {
		plan.Parts = append(plan.Parts, p.CombinePart)
		titles = append(titles, PartTitle(p.Path))
		if p.bundle {
			bundles[p.BookID] = true
		}
	}
	plan.Combined = len(bundles)
	if len(parts) == 0 {
		return plan, nil
	}
	// A combined book among them keeps its name; otherwise guess one from
	// what the file names share, or the folder.
	first := parts[0]
	for _, p := range parts {
		if p.bundle {
			first = p
			break
		}
	}
	if first.bundle {
		s.R.QueryRowContext(ctx, `SELECT title FROM book WHERE id = ?`, first.BookID).Scan(&plan.Title)
	} else {
		plan.Title = suggestTitle(titles, path.Dir(parts[0].Path))
	}
	rows, err := s.R.QueryContext(ctx, `SELECT a.name FROM book_author ba JOIN author a ON a.id = ba.author_id
		WHERE ba.book_id = ? ORDER BY ba.position`, first.BookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a string
		rows.Scan(&a)
		plan.Authors = append(plan.Authors, a)
	}
	return plan, rows.Err()
}

var trailingJunkRe = regexp.MustCompile(`(?i)[\s\-_.,:;#(\[]*(\b(chapter|chap|ch|part|pt|episode|ep|vol|volume|book|section)\b)?[\s\-_.,:;#(\[]*\d*$`)

// suggestTitle guesses a combined book's title: the start the parts' names
// share ("Dragon Saga 01", "Dragon Saga 02" → "Dragon Saga"), else the
// folder's name.
func suggestTitle(titles []string, dir string) string {
	if len(titles) > 1 {
		prefix := []rune(titles[0])
		for _, t := range titles[1:] {
			r := []rune(t)
			n := 0
			for n < len(prefix) && n < len(r) && unicode.ToLower(prefix[n]) == unicode.ToLower(r[n]) {
				n++
			}
			prefix = prefix[:n]
		}
		p := string(prefix)
		for {
			q := strings.TrimSpace(trailingJunkRe.ReplaceAllString(p, ""))
			if q == p {
				break
			}
			p = q
		}
		if len([]rune(p)) >= 3 {
			return p
		}
	}
	if dir != "." && dir != "" {
		return tidy(path.Base(dir))
	}
	if len(titles) > 0 {
		return titles[0]
	}
	return "Untitled"
}

// naturalLess compares strings with runs of digits as numbers, so
// "Chapter 2" sorts before "Chapter 10".
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		da, db := digitRun(a), digitRun(b)
		if da > 0 && db > 0 {
			na := strings.TrimLeft(a[:da], "0")
			nb := strings.TrimLeft(b[:db], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digitRun(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// CombineInput says which books to combine. Parts are read in the order of
// FileIDs when given (every part once), else in the order of BookIDs.
type CombineInput struct {
	BookIDs []int64  `json:"bookIds"`
	FileIDs []int64  `json:"fileIds"`
	Title   string   `json:"title"`
	Authors []string `json:"authors"`
}

// Combine makes one book from plain-text books, in the order given. Books
// that are already combined contribute all their parts. Favorites, list
// places, your tags and reading status carry over to the new book.
func (s *Store) Combine(ctx context.Context, in CombineInput) (int64, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return 0, invalid("give the combined book a title")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	parts, skipped, err := partsOf(ctx, tx, in.BookIDs)
	if err != nil {
		return 0, err
	}
	if len(skipped) > 0 {
		return 0, invalid("only plain-text books can be combined: " + strings.Join(skipped, ", "))
	}
	if len(in.FileIDs) > 0 {
		byFile := map[int64]partRow{}
		for _, p := range parts {
			byFile[p.FileID] = p
		}
		if len(in.FileIDs) != len(parts) {
			return 0, invalid("the order must list every part once")
		}
		ordered := make([]partRow, 0, len(parts))
		for _, f := range in.FileIDs {
			p, ok := byFile[f]
			if !ok {
				return 0, invalid("the order must list every part once")
			}
			delete(byFile, f)
			ordered = append(ordered, p)
		}
		parts = ordered
	}
	if len(parts) < 2 {
		return 0, invalid("pick at least two plain-text books to combine")
	}
	if len(parts) > maxParts {
		return 0, invalid(fmt.Sprintf("a combined book can have at most %d parts", maxParts))
	}
	var oldIDs []int64
	seen := map[int64]bool{}
	var words int
	var size int64
	for _, p := range parts {
		if p.sourceID != parts[0].sourceID {
			return 0, invalid("books from different libraries can't be combined")
		}
		if !seen[p.BookID] {
			seen[p.BookID] = true
			oldIDs = append(oldIDs, p.BookID)
		}
		words += p.Words
		size += p.Size
	}

	var lang string
	tx.QueryRowContext(ctx, `SELECT language FROM book WHERE id = ?`, parts[0].BookID).Scan(&lang)
	authors := cleanList(in.Authors)
	now := time.Now().UTC().Format(time.RFC3339)
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO book (source_id, source_key, title, sort_title, updated_at, word_count, file_size)
		VALUES (?,?,'','',?,?,?) RETURNING id`, parts[0].sourceID, "bundle:"+randomKey(), now, words, size).Scan(&id); err != nil {
		return 0, err
	}
	for i, p := range parts {
		if _, err := tx.ExecContext(ctx, `UPDATE book_file SET book_id = ?, part = ?, words = ? WHERE id = ?`,
			id, i+1, p.Words, p.FileID); err != nil {
			return 0, err
		}
	}
	if err := moveUserData(ctx, tx, oldIDs, []int64{id}, now); err != nil {
		return 0, err
	}
	if err := deleteBooks(ctx, tx, oldIDs); err != nil {
		return 0, err
	}
	raw := &meta.Metadata{Title: title, Authors: authors, Language: lang, Words: words}
	if err := SaveRawMeta(ctx, tx, id, raw); err != nil {
		return 0, err
	}
	if err := s.ApplyMeta(ctx, tx, id, raw, bundleRel(parts[0].Path, title)); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func cleanList(in []string) []string {
	var out []string
	for _, a := range in {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

func randomKey() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// moveUserData copies favorites, list places, your tags and a reading status
// from books in from to every book in to.
func moveUserData(ctx context.Context, tx *sql.Tx, from, to []int64, now string) error {
	ph, args := inList(from)
	for _, t := range to {
		a := append([]any{t}, args...)
		for _, q := range []string{
			`INSERT OR IGNORE INTO favorite (user_id, book_id, created_at)
				SELECT user_id, ?, MIN(created_at) FROM favorite WHERE book_id IN (` + ph + `) GROUP BY user_id`,
			`INSERT OR IGNORE INTO reading_list_item (list_id, book_id, position, added_at)
				SELECT list_id, ?, MIN(position), MIN(added_at) FROM reading_list_item WHERE book_id IN (` + ph + `) GROUP BY list_id`,
			`INSERT OR IGNORE INTO book_tag (book_id, tag_id, user_id)
				SELECT DISTINCT ?, tag_id, user_id FROM book_tag WHERE book_id IN (` + ph + `) AND user_id IS NOT NULL`,
		} {
			if _, err := tx.ExecContext(ctx, q, a...); err != nil {
				return err
			}
		}
		// Reading status: finished only if every source book was finished;
		// otherwise started. Positions don't carry over: the text changed.
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO progress (user_id, book_id, status, started_at, finished_at, updated_at)
			SELECT user_id, ?,
				CASE WHEN COUNT(*) = ? AND MIN(status = 'finished') = 1 THEN 'finished' ELSE 'reading' END,
				MIN(started_at),
				CASE WHEN COUNT(*) = ? AND MIN(status = 'finished') = 1 THEN MAX(finished_at) END,
				?
			FROM progress WHERE book_id IN (`+ph+`) AND status != 'unread' GROUP BY user_id`,
			append([]any{t, len(from), len(from), now}, args...)...); err != nil {
			return err
		}
	}
	return nil
}

func inList(ids []int64) (string, []any) {
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i], args[i] = "?", id
	}
	return strings.Join(ph, ","), args
}

// deleteBooks removes books outright (their files have moved elsewhere).
func deleteBooks(ctx context.Context, tx *sql.Tx, ids []int64) error {
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `DELETE FROM book_fts WHERE rowid = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM book WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

// bundleFiles returns a combined book's parts and its library root.
func bundleFiles(ctx context.Context, q querier, bookID int64) (string, int64, []partRow, error) {
	var root string
	var sourceID int64
	var key string
	err := q.QueryRowContext(ctx, `SELECT src.path, b.source_id, b.source_key FROM book b JOIN library_source src ON src.id = b.source_id
		WHERE b.id = ?`, bookID).Scan(&root, &sourceID, &key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil, ErrNotFound
	} else if err != nil {
		return "", 0, nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id, path, size, words FROM book_file WHERE book_id = ? AND part > 0 ORDER BY part, id`, bookID)
	if err != nil {
		return "", 0, nil, err
	}
	defer rows.Close()
	var parts []partRow
	for rows.Next() {
		p := partRow{sourceID: sourceID}
		p.BookID = bookID
		if err := rows.Scan(&p.FileID, &p.Path, &p.Size, &p.Words); err != nil {
			return "", 0, nil, err
		}
		p.Title = PartTitle(p.Path)
		parts = append(parts, p)
	}
	if err := rows.Err(); err != nil {
		return "", 0, nil, err
	}
	if len(parts) == 0 || !IsBundleKey(key) {
		return "", 0, nil, invalid("this book isn't a combined book")
	}
	return root, sourceID, parts, nil
}

// BundlePart is one file of a combined book, for reading.
type BundlePart struct {
	FileID int64
	Path   string // absolute
	Title  string
}

// BundleParts lists a combined book's files in reading order.
func (s *Store) BundleParts(ctx context.Context, bookID int64) ([]BundlePart, error) {
	root, _, parts, err := bundleFiles(ctx, s.R, bookID)
	if err != nil {
		return nil, err
	}
	out := make([]BundlePart, len(parts))
	for i, p := range parts {
		out[i] = BundlePart{FileID: p.FileID, Path: filepath.Join(root, filepath.FromSlash(p.Path)), Title: p.Title}
	}
	return out, nil
}

// ReorderParts sets a combined book's reading order. fileIDs must list
// every part exactly once.
func (s *Store) ReorderParts(ctx context.Context, bookID int64, fileIDs []int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, _, parts, err := bundleFiles(ctx, tx, bookID)
	if err != nil {
		return err
	}
	have := map[int64]bool{}
	for _, p := range parts {
		have[p.FileID] = true
	}
	if len(fileIDs) != len(parts) {
		return invalid("list every part once")
	}
	for i, fid := range fileIDs {
		if !have[fid] {
			return invalid("list every part once")
		}
		delete(have, fid)
		if _, err := tx.ExecContext(ctx, `UPDATE book_file SET part = ? WHERE id = ? AND book_id = ?`, i+1, fid, bookID); err != nil {
			return err
		}
	}
	if err := s.ApplyMeta(ctx, tx, bookID, nil, ""); err != nil {
		return err
	}
	return tx.Commit()
}

// Split takes parts out of a combined book and makes each its own book
// again, read fresh from its file. With no fileIDs, or when fewer than two
// parts would remain, the whole book is split and removed. Favorites, list
// places and your tags are copied to the new books. It returns their ids.
func (s *Store) Split(ctx context.Context, bookID int64, fileIDs []int64) ([]int64, error) {
	root, sourceID, parts, err := bundleFiles(ctx, s.R, bookID)
	if err != nil {
		return nil, err
	}
	want := map[int64]bool{}
	for _, f := range fileIDs {
		want[f] = true
	}
	var out, keep []partRow
	for _, p := range parts {
		if len(want) == 0 || want[p.FileID] {
			out = append(out, p)
		} else {
			keep = append(keep, p)
		}
	}
	if len(out) == 0 {
		return nil, invalid("those files aren't parts of this book")
	}
	whole := len(keep) < 2
	if whole {
		out, keep = parts, nil
	}
	// Read the files before taking the write lock.
	metas := make([]*meta.Metadata, len(out))
	for i, p := range out {
		m, err := meta.Read(filepath.Join(root, filepath.FromSlash(p.Path)), "txt")
		if err != nil || m == nil {
			m = &meta.Metadata{Words: p.Words}
		}
		metas[i] = m
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339)
	var ids []int64
	for i, p := range out {
		var id int64
		key := strings.TrimSuffix(p.Path, path.Ext(p.Path))
		if err := tx.QueryRowContext(ctx, `INSERT INTO book (source_id, source_key, title, sort_title, updated_at, word_count, file_size)
			VALUES (?,?,'','',?,?,?) ON CONFLICT(source_id, source_key) DO UPDATE SET missing_at = NULL, word_count = excluded.word_count,
			file_size = excluded.file_size RETURNING id`, sourceID, key, now, metas[i].Words, p.Size).Scan(&id); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE book_file SET book_id = ?, part = 0, words = 0 WHERE id = ?`, id, p.FileID); err != nil {
			return nil, err
		}
		if err := copyUserData(ctx, tx, bookID, []int64{id}); err != nil {
			return nil, err
		}
		if err := SaveRawMeta(ctx, tx, id, metas[i]); err != nil {
			return nil, err
		}
		if err := s.ApplyMeta(ctx, tx, id, metas[i], p.Path); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if whole {
		if err := deleteBooks(ctx, tx, []int64{bookID}); err != nil {
			return nil, err
		}
	} else {
		var words int
		var size int64
		for i, p := range keep {
			words += p.Words
			size += p.Size
			if _, err := tx.ExecContext(ctx, `UPDATE book_file SET part = ? WHERE id = ?`, i+1, p.FileID); err != nil {
				return nil, err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE book SET word_count = ?, file_size = ? WHERE id = ?`, words, size, bookID); err != nil {
			return nil, err
		}
		if err := s.ApplyMeta(ctx, tx, bookID, nil, ""); err != nil {
			return nil, err
		}
	}
	return ids, tx.Commit()
}

// copyUserData gives each of to the favorites, list places and your tags of
// from (reading status stays with the combined book).
func copyUserData(ctx context.Context, tx *sql.Tx, from int64, to []int64) error {
	for _, t := range to {
		for _, q := range []string{
			`INSERT OR IGNORE INTO favorite (user_id, book_id, created_at) SELECT user_id, ?1, created_at FROM favorite WHERE book_id = ?2`,
			`INSERT OR IGNORE INTO reading_list_item (list_id, book_id, position, added_at) SELECT list_id, ?1, position, added_at FROM reading_list_item WHERE book_id = ?2`,
			`INSERT OR IGNORE INTO book_tag (book_id, tag_id, user_id) SELECT ?1, tag_id, user_id FROM book_tag WHERE book_id = ?2 AND user_id IS NOT NULL`,
		} {
			if _, err := tx.ExecContext(ctx, q, t, from); err != nil {
				return err
			}
		}
	}
	return nil
}

func invalid(msg string) error { return fmt.Errorf("%w: %s", ErrInvalid, msg) }

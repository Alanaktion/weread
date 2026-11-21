package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Alanaktion/weread/internal/meta"
)

// Book metadata is layered, and files are never written:
//
//  1. raw: what the book's file says (book_meta.raw, saved by the scanner)
//  2. folder rules: fill in or replace fields from the file's path
//  3. the file name, for a title that is still missing
//  4. overrides: the user's own edits (book_override), which always win
//
// The book row holds the result. It is rebuilt from the layers whenever
// one changes, so clearing an edit brings back what the file says.

// Override holds a user's edits to one book. A nil field is not edited.
type Override struct {
	Title       *string   `json:"title,omitempty"`
	Subtitle    *string   `json:"subtitle,omitempty"`
	Authors     *[]string `json:"authors,omitempty"`
	Series      *string   `json:"series,omitempty"`
	SeriesIndex *float64  `json:"seriesIndex,omitempty"`
	Language    *string   `json:"language,omitempty"`
	Publisher   *string   `json:"publisher,omitempty"`
	Published   *string   `json:"published,omitempty"`
	ISBN        *string   `json:"isbn,omitempty"`
	Description *string   `json:"description,omitempty"`
}

func (o *Override) empty() bool { return *o == Override{} }

// Merge applies changes: a key with null clears that edit, a key with a
// value sets it, and absent keys are left alone.
func (o *Override) Merge(changes map[string]json.RawMessage) error {
	str := func(dst **string, raw json.RawMessage, max int) error {
		if string(raw) == "null" {
			*dst = nil
			return nil
		}
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		v = strings.TrimSpace(v)
		if len(v) > max {
			return fmt.Errorf("%w: value too long", ErrInvalid)
		}
		*dst = &v
		return nil
	}
	for k, raw := range changes {
		var err error
		switch k {
		case "title":
			err = str(&o.Title, raw, 1000)
			if err == nil && o.Title != nil && *o.Title == "" {
				return fmt.Errorf("%w: title can't be empty", ErrInvalid)
			}
		case "subtitle":
			err = str(&o.Subtitle, raw, 1000)
		case "series":
			err = str(&o.Series, raw, 500)
		case "language":
			err = str(&o.Language, raw, 50)
		case "publisher":
			err = str(&o.Publisher, raw, 500)
		case "published":
			err = str(&o.Published, raw, 50)
		case "isbn":
			err = str(&o.ISBN, raw, 50)
		case "description":
			err = str(&o.Description, raw, 100_000)
		case "authors":
			if string(raw) == "null" {
				o.Authors = nil
				continue
			}
			var v []string
			if err = json.Unmarshal(raw, &v); err == nil {
				clean := []string{}
				for _, a := range v {
					if a = strings.Join(strings.Fields(a), " "); a != "" && len(a) <= 500 {
						clean = append(clean, a)
					}
				}
				o.Authors = &clean
			}
		case "seriesIndex":
			if string(raw) == "null" {
				o.SeriesIndex = nil
				continue
			}
			var f float64
			if err = json.Unmarshal(raw, &f); err == nil {
				o.SeriesIndex = &f
			}
		default:
			return fmt.Errorf("%w: unknown field %q", ErrInvalid, k)
		}
		if err != nil {
			return fmt.Errorf("%w: %s: %v", ErrInvalid, k, err)
		}
	}
	return nil
}

// apply lays the edits over m.
func (o *Override) apply(m *meta.Metadata) {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&m.Title, o.Title)
	set(&m.Subtitle, o.Subtitle)
	set(&m.Language, o.Language)
	set(&m.Publisher, o.Publisher)
	set(&m.Published, o.Published)
	set(&m.ISBN, o.ISBN)
	set(&m.Description, o.Description)
	if o.Authors != nil {
		m.Authors = *o.Authors
	}
	if o.Series != nil {
		m.Series = *o.Series
		m.SeriesIndex = nil
	}
	if o.SeriesIndex != nil {
		f := *o.SeriesIndex
		m.SeriesIndex = &f
	}
	if m.Series == "" {
		m.SeriesIndex = nil
	}
}

type querier interface {
	execer
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Resolve builds a book's effective metadata from its layers.
func (s *Store) resolve(ctx context.Context, q querier, bookID int64, raw *meta.Metadata, rel string) (m meta.Metadata, guessed bool, err error) {
	m = *raw
	m.Authors = append([]string(nil), raw.Authors...)
	m.Subjects = append([]string(nil), raw.Subjects...)
	rules, err := s.rulesFor(ctx, q, bookID)
	if err != nil {
		return m, false, err
	}
	var src int64
	if len(rules) > 0 {
		q.QueryRowContext(ctx, `SELECT source_id FROM book WHERE id = ?`, bookID).Scan(&src)
	}
	for _, r := range rules {
		r.apply(&m, src, rel)
	}
	guessed = strings.TrimSpace(m.Title) == ""
	meta.FillFromFilename(&m, rel)
	o, err := loadOverride(ctx, q, bookID)
	if err != nil {
		return m, false, err
	}
	if o.Title != nil {
		guessed = false
	}
	o.apply(&m)
	return m, guessed, nil
}

func loadOverride(ctx context.Context, q querier, bookID int64) (*Override, error) {
	var fields string
	err := q.QueryRowContext(ctx, `SELECT fields FROM book_override WHERE book_id = ?`, bookID).Scan(&fields)
	o := &Override{}
	if errors.Is(err, sql.ErrNoRows) {
		return o, nil
	}
	if err != nil {
		return nil, err
	}
	return o, json.Unmarshal([]byte(fields), o)
}

func saveOverride(ctx context.Context, tx *sql.Tx, bookID int64, o *Override) error {
	if o.empty() {
		_, err := tx.ExecContext(ctx, `DELETE FROM book_override WHERE book_id = ?`, bookID)
		return err
	}
	b, _ := json.Marshal(o)
	_, err := tx.ExecContext(ctx, `INSERT INTO book_override (book_id, fields, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(book_id) DO UPDATE SET fields = excluded.fields, updated_at = excluded.updated_at`, bookID, string(b), now())
	return err
}

// SaveRawMeta records what a book's file says. The scanner calls it, then
// ApplyMeta.
func SaveRawMeta(ctx context.Context, tx *sql.Tx, bookID int64, raw *meta.Metadata) error {
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO book_meta (book_id, raw) VALUES (?, ?)
		ON CONFLICT(book_id) DO UPDATE SET raw = excluded.raw`, bookID, string(b))
	return err
}

// loadRaw returns a book's raw file metadata, the path rules see (its main
// file, or the folder of a comic made of a folder) and its library.
// Books indexed before raw metadata was kept fall back to their current
// row, which is what the file said plus the file-name fallback.
func loadRaw(ctx context.Context, q querier, bookID int64) (*meta.Metadata, string, int64, error) {
	var rel, key string
	var part int
	var src int64
	err := q.QueryRowContext(ctx, `SELECT b.source_id, b.source_key, IFNULL(f.path, ''), IFNULL(f.part, 0) FROM book b
		LEFT JOIN book_file f ON f.id = (SELECT id FROM book_file WHERE book_id = b.id ORDER BY part, id LIMIT 1)
		WHERE b.id = ?`, bookID).Scan(&src, &key, &rel, &part)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", 0, ErrNotFound
	} else if err != nil {
		return nil, "", 0, err
	}
	if IsFolderKey(key) {
		rel = FolderKeyRel(key)
	}
	var raw string
	err = q.QueryRowContext(ctx, `SELECT raw FROM book_meta WHERE book_id = ?`, bookID).Scan(&raw)
	if err == nil {
		m := &meta.Metadata{}
		if err := json.Unmarshal([]byte(raw), m); err != nil {
			return nil, "", 0, err
		}
		if part > 0 {
			rel = bundleRel(rel, m.Title)
		}
		return m, rel, src, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, "", 0, err
	}
	m := &meta.Metadata{}
	var sname sql.NullString
	var sidx sql.NullFloat64
	if err := q.QueryRowContext(ctx, `SELECT b.title, b.subtitle, b.description, b.language, b.publisher, b.published_at, b.isbn,
			s.name, b.series_index, b.word_count
		FROM book b LEFT JOIN series s ON s.id = b.series_id WHERE b.id = ?`, bookID).Scan(&m.Title, &m.Subtitle, &m.Description,
		&m.Language, &m.Publisher, &m.Published, &m.ISBN, &sname, &sidx, &m.Words); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", 0, ErrNotFound
		}
		return nil, "", 0, err
	}
	m.Series = sname.String
	if sidx.Valid {
		m.SeriesIndex = &sidx.Float64
	}
	rows, err := q.QueryContext(ctx, `SELECT a.name FROM book_author ba JOIN author a ON a.id = ba.author_id WHERE ba.book_id = ? ORDER BY ba.position`, bookID)
	if err != nil {
		return nil, "", 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var a string
		rows.Scan(&a)
		m.Authors = append(m.Authors, a)
	}
	rows.Close()
	tags, err := q.QueryContext(ctx, `SELECT t.name FROM book_tag bt JOIN tag t ON t.id = bt.tag_id WHERE bt.book_id = ? AND bt.user_id IS NULL`, bookID)
	if err != nil {
		return nil, "", 0, err
	}
	defer tags.Close()
	for tags.Next() {
		var t string
		tags.Scan(&t)
		m.Subjects = append(m.Subjects, t)
	}
	return m, rel, src, tags.Err()
}

// ApplyMeta resolves a book's layers and writes the result to its row,
// authors, series, source tags and search index. raw may be nil to use
// the saved raw metadata.
func (s *Store) ApplyMeta(ctx context.Context, tx *sql.Tx, bookID int64, raw *meta.Metadata, rel string) error {
	if raw == nil {
		var err error
		if raw, rel, _, err = loadRaw(ctx, tx, bookID); err != nil {
			return err
		}
	}
	m, guessed, err := s.resolve(ctx, tx, bookID, raw, rel)
	if err != nil {
		return err
	}
	return writeMeta(ctx, tx, bookID, &m, guessed)
}

func writeMeta(ctx context.Context, tx *sql.Tx, bookID int64, m *meta.Metadata, guessed bool) error {
	var seriesID sql.NullInt64
	seriesSort := ""
	if m.Series != "" {
		seriesSort = meta.SortTitle(m.Series)
		if err := tx.QueryRowContext(ctx, `INSERT INTO series (name, sort_name) VALUES (?, ?)
			ON CONFLICT(name) DO UPDATE SET name = name RETURNING id`, m.Series, seriesSort).Scan(&seriesID); err != nil {
			return err
		}
	}
	authorSort := ""
	if len(m.Authors) > 0 {
		authorSort = meta.SortName(m.Authors[0])
	}
	if _, err := tx.ExecContext(ctx, `UPDATE book SET title=?, sort_title=?, subtitle=?, description=?,
		language=?, publisher=?, published_at=?, isbn=?, series_id=?, series_index=?, author_sort=?, series_sort=?,
		title_guessed=?, updated_at=? WHERE id=?`,
		m.Title, meta.SortTitle(m.Title), m.Subtitle, m.Description, m.Language, m.Publisher,
		m.Published, m.ISBN, seriesID, m.SeriesIndex, authorSort, seriesSort, guessed,
		time.Now().UTC().Format(time.RFC3339), bookID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM book_author WHERE book_id = ?`, bookID); err != nil {
		return err
	}
	for i, a := range m.Authors {
		var aid int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO author (name, sort_name) VALUES (?, ?)
			ON CONFLICT(name) DO UPDATE SET name = name RETURNING id`, a, meta.SortName(a)).Scan(&aid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO book_author (book_id, author_id, position) VALUES (?,?,?)`, bookID, aid, i); err != nil {
			return err
		}
	}
	// Source tags (EPUB subjects, rule tags) are replaced; user tags stay.
	if _, err := tx.ExecContext(ctx, `DELETE FROM book_tag WHERE book_id = ? AND user_id IS NULL`, bookID); err != nil {
		return err
	}
	for _, t := range m.Subjects {
		var tid int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO tag (name, origin) VALUES (?, 'source')
			ON CONFLICT(name, origin) DO UPDATE SET name = name RETURNING id`, t).Scan(&tid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO book_tag (book_id, tag_id) VALUES (?, ?)`, bookID, tid); err != nil {
			return err
		}
	}
	return ReindexFTS(ctx, tx, bookID)
}

// BookDetails is what the edit form shows: what the file says (after
// folder rules and the file-name fallback), the user's edits, and the
// result.
type BookDetails struct {
	File      meta.Metadata `json:"file"`
	Override  Override      `json:"override"`
	Effective meta.Metadata `json:"effective"`
	Path      string        `json:"path"`
}

func (s *Store) Details(ctx context.Context, bookID int64) (*BookDetails, error) {
	raw, rel, src, err := loadRaw(ctx, s.R, bookID)
	if err != nil {
		return nil, err
	}
	d := &BookDetails{Path: rel}
	// A combined book's rel is made up; show where its first part is.
	s.R.QueryRowContext(ctx, `SELECT f.path FROM book_file f JOIN book b ON b.id = f.book_id
		WHERE f.book_id = ? AND f.part > 0 ORDER BY f.part, f.id LIMIT 1`, bookID).Scan(&d.Path)
	d.File = *raw
	rules, err := s.rulesFor(ctx, s.R, bookID)
	if err != nil {
		return nil, err
	}
	for _, r := range rules {
		r.apply(&d.File, src, rel)
	}
	meta.FillFromFilename(&d.File, rel)
	o, err := loadOverride(ctx, s.R, bookID)
	if err != nil {
		return nil, err
	}
	d.Override = *o
	d.Effective, _, err = s.resolve(ctx, s.R, bookID, raw, rel)
	return d, err
}

// EditBooks merges the same changes into each book's edits and rebuilds
// them. With numberSeries, books get series numbers 1, 2, 3... in the
// order given.
func (s *Store) EditBooks(ctx context.Context, bookIDs []int64, changes map[string]json.RawMessage, numberSeries bool) (int, error) {
	if len(bookIDs) > maxBulk {
		return 0, fmt.Errorf("%w: at most %d books at once", ErrInvalid, maxBulk)
	}
	if err := (&Override{}).Merge(changes); err != nil {
		return 0, err // validate once before touching anything
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n := 0
	for i, id := range bookIDs {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM book WHERE id = ?`, id).Scan(&exists); err != nil {
			return 0, err
		}
		if exists == 0 {
			continue
		}
		o, err := loadOverride(ctx, tx, id)
		if err != nil {
			return 0, err
		}
		if err := o.Merge(changes); err != nil {
			return 0, err
		}
		if numberSeries {
			f := float64(i + 1)
			o.SeriesIndex = &f
		}
		if err := saveOverride(ctx, tx, id, o); err != nil {
			return 0, err
		}
		if err := s.ApplyMeta(ctx, tx, id, nil, ""); err != nil {
			return 0, err
		}
		n++
	}
	return n, tx.Commit()
}

// missingClause maps a missing: filter value to SQL.
func missingClause(v string) (string, bool) {
	switch v {
	case "author", "authors":
		return "NOT EXISTS (SELECT 1 FROM book_author WHERE book_id = b.id)", true
	case "series":
		return "b.series_id IS NULL", true
	case "tags", "tag":
		return "NOT EXISTS (SELECT 1 FROM book_tag WHERE book_id = b.id)", true
	case "cover":
		return "b.cover_ref = ''", true
	case "description":
		return "b.description = ''", true
	case "language":
		return "b.language = ''", true
	case "title", "metadata", "meta":
		return "b.title_guessed = 1", true
	}
	return "", false
}

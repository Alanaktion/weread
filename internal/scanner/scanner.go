// Package scanner indexes library sources into the database.
package scanner

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Alanaktion/weread/internal/covers"
	"github.com/Alanaktion/weread/internal/meta"
	"github.com/Alanaktion/weread/internal/store"
)

// formatRank orders formats by how good a source of metadata they are; the
// best file of a group provides the book's metadata and cover.
var formatRank = map[string]int{"epub": 0, "azw3": 1, "mobi": 2, "fb2": 3, "txt": 9}

type Status struct {
	Running   bool      `json:"running"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
	Seen      int       `json:"seen"`
	Added     int       `json:"added"`
	Updated   int       `json:"updated"`
	Missing   int       `json:"missing"`
	Error     string    `json:"error,omitempty"`
}

type Scanner struct {
	Store  *store.Store
	Covers covers.Store
	Log    *slog.Logger

	mu     sync.Mutex // one scan at a time
	smu    sync.Mutex
	status Status
}

func (s *Scanner) Status() Status {
	s.smu.Lock()
	defer s.smu.Unlock()
	return s.status
}

func (s *Scanner) update(f func(*Status)) {
	s.smu.Lock()
	f(&s.status)
	s.smu.Unlock()
}

// ScanAll scans every enabled source. If a scan is already running it
// returns immediately with ErrRunning.
func (s *Scanner) ScanAll(ctx context.Context) error {
	if !s.mu.TryLock() {
		return ErrRunning
	}
	defer s.mu.Unlock()
	s.update(func(st *Status) { *st = Status{Running: true, StartedAt: time.Now()} })
	err := s.scanAll(ctx)
	s.update(func(st *Status) {
		st.Running = false
		st.EndedAt = time.Now()
		if err != nil {
			st.Error = err.Error()
		}
	})
	st := s.Status()
	s.Log.Info("scan finished", "seen", st.Seen, "added", st.Added, "updated", st.Updated,
		"missing", st.Missing, "took", st.EndedAt.Sub(st.StartedAt).Round(time.Millisecond), "err", err)
	return err
}

var ErrRunning = errors.New("scan already running")

func (s *Scanner) scanAll(ctx context.Context) error {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT id, kind, path FROM library_source WHERE enabled = 1`)
	if err != nil {
		return err
	}
	type src struct {
		id         int64
		kind, path string
	}
	var srcs []src
	for rows.Next() {
		var x src
		if err := rows.Scan(&x.id, &x.kind, &x.path); err != nil {
			rows.Close()
			return err
		}
		srcs = append(srcs, x)
	}
	rows.Close()
	var errs []error
	for _, x := range srcs {
		switch x.kind {
		case "directory":
			if err := s.scanDirectory(ctx, x.id, x.path); err != nil {
				errs = append(errs, err)
			}
		default:
			s.Log.Warn("source kind not supported yet", "kind", x.kind, "path", x.path)
		}
	}
	return errors.Join(errs...)
}

type diskFile struct {
	rel, format string
	size, mtime int64
}

type dbFile struct {
	id, bookID  int64
	size, mtime int64
	hash        string
}

// groupKey groups files that are renditions of the same book: same folder and
// same base name, different extension ("Dune.epub" + "Dune.azw3").
func groupKey(rel string) string {
	lower := strings.ToLower(rel)
	if strings.HasSuffix(lower, ".kepub.epub") {
		return rel[:len(rel)-len(".kepub.epub")]
	}
	return strings.TrimSuffix(rel, filepath.Ext(rel))
}

func (s *Scanner) scanDirectory(ctx context.Context, sourceID int64, root string) error {
	if fi, err := os.Stat(root); err != nil {
		return err
	} else if !fi.IsDir() {
		return errors.New(root + " is not a directory")
	}

	groups := map[string][]diskFile{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			s.Log.Warn("walk", "path", p, "err", err)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") && p != root {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		format := meta.FormatOf(name)
		if format == "" {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		k := groupKey(rel)
		groups[k] = append(groups[k], diskFile{rel: rel, format: format, size: fi.Size(), mtime: fi.ModTime().Unix()})
		return nil
	})
	if err != nil {
		return err
	}

	db := s.Store.DB
	books := map[string]int64{} // source_key -> book id
	rows, err := db.QueryContext(ctx, `SELECT id, source_key FROM book WHERE source_id = ?`, sourceID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var k string
		rows.Scan(&id, &k)
		books[k] = id
	}
	rows.Close()
	files := map[string]dbFile{} // path -> row
	rows, err = db.QueryContext(ctx, `SELECT f.id, f.book_id, f.path, f.size, f.mtime, f.hash
		FROM book_file f JOIN book b ON b.id = f.book_id WHERE b.source_id = ?`, sourceID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var f dbFile
		var p string
		rows.Scan(&f.id, &f.bookID, &p, &f.size, &f.mtime, &f.hash)
		files[p] = f
	}
	rows.Close()

	// Books whose key vanished from disk may have been moved or renamed.
	// Match new groups to them by file hash so progress, tags and lists follow
	// the file.
	vanishedByHash := map[string]string{} // hash -> old source key
	bookKey := map[int64]string{}
	for k, id := range books {
		bookKey[id] = k
	}
	for p, f := range files {
		if _, still := groups[groupKey(p)]; !still && f.hash != "" {
			vanishedByHash[f.hash] = bookKey[f.bookID]
		}
	}
	hashes := map[string]string{} // rel path -> sha256, computed lazily
	hashOf := func(rel string) string {
		if h, ok := hashes[rel]; ok {
			return h
		}
		h, err := hashFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			s.Log.Warn("hash", "path", rel, "err", err)
		}
		hashes[rel] = h
		return h
	}

	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	seen := map[int64]bool{}
	for _, k := range keys {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		g := groups[k]
		sort.Slice(g, func(i, j int) bool { return formatRank[g[i].format] < formatRank[g[j].format] })
		id, exists := books[k]
		if !exists && len(vanishedByHash) > 0 {
			for _, f := range g {
				if old, ok := vanishedByHash[hashOf(f.rel)]; ok && old != k {
					oldID := books[old]
					if _, err := db.ExecContext(ctx, `UPDATE book SET source_key = ? WHERE id = ?`, k, oldID); err == nil {
						s.Log.Info("relinked moved book", "from", old, "to", k)
						delete(books, old)
						books[k] = oldID
						id, exists = oldID, true
					}
					break
				}
			}
		}
		changed := !exists
		for _, f := range g {
			if r, ok := files[f.rel]; !ok || r.bookID != id || r.size != f.size || r.mtime != f.mtime {
				changed = true
			}
		}
		if !changed {
			seen[id] = true
			s.update(func(st *Status) { st.Seen++ })
			continue
		}
		newID, err := s.indexGroup(ctx, sourceID, root, k, id, g, hashOf)
		if err != nil {
			s.Log.Warn("index", "book", k, "err", err)
			continue
		}
		seen[newID] = true
		s.update(func(st *Status) {
			st.Seen++
			if exists {
				st.Updated++
			} else {
				st.Added++
			}
		})
	}

	// Drop file rows that no longer exist; soft-delete books with no files so
	// progress and lists survive a temporarily unmounted disk.
	for p, f := range files {
		if _, ok := groups[groupKey(p)]; ok {
			stillThere := false
			for _, df := range groups[groupKey(p)] {
				if df.rel == p {
					stillThere = true
				}
			}
			if stillThere {
				continue
			}
		}
		db.ExecContext(ctx, `DELETE FROM book_file WHERE id = ?`, f.id)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, id := range books {
		if seen[id] {
			db.ExecContext(ctx, `UPDATE book SET missing_at = NULL WHERE id = ? AND missing_at IS NOT NULL`, id)
		} else {
			res, _ := db.ExecContext(ctx, `UPDATE book SET missing_at = ? WHERE id = ? AND missing_at IS NULL`, now, id)
			if n, _ := res.RowsAffected(); n > 0 {
				s.update(func(st *Status) { st.Missing++ })
			}
		}
	}
	_, err = db.ExecContext(ctx, `UPDATE library_source SET last_scan_at = ? WHERE id = ?`, now, sourceID)
	return err
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (s *Scanner) indexGroup(ctx context.Context, sourceID int64, root, key string, bookID int64,
	g []diskFile, hashOf func(string) string) (int64, error) {
	best := g[0]
	m, err := meta.Read(filepath.Join(root, filepath.FromSlash(best.rel)), best.format)
	if err != nil {
		s.Log.Debug("metadata", "path", best.rel, "err", err)
	}

	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var seriesID sql.NullInt64
	if m.Series != "" {
		if err := tx.QueryRowContext(ctx, `INSERT INTO series (name, sort_name) VALUES (?, ?)
			ON CONFLICT(name) DO UPDATE SET name = name RETURNING id`, m.Series, meta.SortTitle(m.Series)).Scan(&seriesID); err != nil {
			return 0, err
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if bookID == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO book (source_id, source_key, title, sort_title, subtitle,
			description, language, publisher, published_at, isbn, series_id, series_index, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?) RETURNING id`,
			sourceID, key, m.Title, meta.SortTitle(m.Title), m.Subtitle, m.Description, m.Language,
			m.Publisher, m.Published, m.ISBN, seriesID, m.SeriesIndex, now).Scan(&bookID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE book SET title=?, sort_title=?, subtitle=?, description=?,
			language=?, publisher=?, published_at=?, isbn=?, series_id=?, series_index=?, updated_at=?,
			missing_at=NULL WHERE id=?`,
			m.Title, meta.SortTitle(m.Title), m.Subtitle, m.Description, m.Language, m.Publisher,
			m.Published, m.ISBN, seriesID, m.SeriesIndex, now, bookID)
	}
	if err != nil {
		return 0, err
	}

	// Files: upsert each, drop rows for files no longer in the group.
	keep := []any{bookID}
	ph := []string{}
	for _, f := range g {
		h := hashOf(f.rel)
		if _, err := tx.ExecContext(ctx, `INSERT INTO book_file (book_id, format, path, size, mtime, hash)
			VALUES (?,?,?,?,?,?) ON CONFLICT(book_id, path) DO UPDATE SET
			format=excluded.format, size=excluded.size, mtime=excluded.mtime, hash=excluded.hash`,
			bookID, f.format, f.rel, f.size, f.mtime, h); err != nil {
			return 0, err
		}
		keep = append(keep, f.rel)
		ph = append(ph, "?")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM book_file WHERE book_id = ? AND path NOT IN (`+strings.Join(ph, ",")+`)`, keep...); err != nil {
		return 0, err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM book_author WHERE book_id = ?`, bookID); err != nil {
		return 0, err
	}
	for i, a := range m.Authors {
		var aid int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO author (name, sort_name) VALUES (?, ?)
			ON CONFLICT(name) DO UPDATE SET name = name RETURNING id`, a, meta.SortName(a)).Scan(&aid); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO book_author (book_id, author_id, position) VALUES (?,?,?)`, bookID, aid, i); err != nil {
			return 0, err
		}
	}

	// Source tags (EPUB subjects etc.) are replaced on every index; user tags
	// are left alone.
	if _, err := tx.ExecContext(ctx, `DELETE FROM book_tag WHERE book_id = ? AND user_id IS NULL`, bookID); err != nil {
		return 0, err
	}
	for _, t := range m.Subjects {
		var tid int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO tag (name, origin) VALUES (?, 'source')
			ON CONFLICT(name, origin) DO UPDATE SET name = name RETURNING id`, t).Scan(&tid); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO book_tag (book_id, tag_id) VALUES (?, ?)`, bookID, tid); err != nil {
			return 0, err
		}
	}

	coverPath := ""
	if len(m.Cover) > 0 {
		if p, err := s.Covers.Save(bookID, m.Cover); err == nil {
			coverPath = p
		} else {
			s.Log.Debug("cover", "book", key, "err", err)
		}
	}
	if coverPath == "" {
		s.Covers.Remove(bookID)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE book SET cover_path = ? WHERE id = ?`, coverPath, bookID); err != nil {
		return 0, err
	}
	if err := store.ReindexFTS(ctx, tx, bookID); err != nil {
		return 0, err
	}
	return bookID, tx.Commit()
}

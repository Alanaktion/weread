package store

import (
	"context"
	"database/sql"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Library types. A library's type sets defaults: comics and manga
// libraries index folders of images as comics, and manga is read right to
// left. Any library can hold any format.
const (
	TypeBooks  = "books"
	TypeComics = "comics"
	TypeManga  = "manga"
)

var libraryTypes = map[string]bool{TypeBooks: true, TypeComics: true, TypeManga: true}

// SourceConfig is one configured library folder. An empty Type keeps the
// type set before (or guesses one from the folder name for a new library).
// An empty Name gives the library its default name, from its type.
type SourceConfig struct {
	Path string
	Type string
	Name string
}

// Where a library's name comes from (library_source.name_custom).
const (
	NameDefault = 0 // from the type: "Books", "Books 2"
	NameCustom  = 1 // renamed in the web app
	NameConfig  = 2 // given in the server configuration
)

var nameSources = map[int]string{NameDefault: "default", NameCustom: "custom", NameConfig: "config"}

// Library is one enabled library root.
type Library struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	NameSource string  `json:"nameSource"` // default, custom or config
	Path       string  `json:"path"`
	Type       string  `json:"type"`
	Books      int     `json:"books"`
	LastScanAt *string `json:"lastScanAt,omitempty"`
}

// GuessType picks a library type from its folder name: "/manga" is manga,
// "/comics" or "Comic Books" are comics, anything else is books.
func GuessType(dir string) string {
	base := strings.ToLower(filepath.Base(dir))
	switch {
	case strings.Contains(base, "manga"):
		return TypeManga
	case strings.Contains(base, "comic"):
		return TypeComics
	}
	return TypeBooks
}

// TypeLabel is a type's display name, which is also the default name of a
// library of that type.
func TypeLabel(t string) string {
	switch t {
	case TypeComics:
		return "Comics"
	case TypeManga:
		return "Manga"
	}
	return "Books"
}

// folderName is how libraries were named before names came from types;
// only used to tell renamed libraries from old defaults.
func folderName(dir string) string {
	base := filepath.Base(dir)
	if base == "" || base == "/" || base == "." {
		return dir
	}
	r, n := utf8.DecodeRuneInString(base)
	return string(unicode.ToUpper(r)) + base[n:]
}

// SyncSources makes the enabled directory sources match the configured
// folders. Types and names given in the configuration win; otherwise a
// library keeps the type and name it had (set in the web app), and a new
// one gets a guessed type and the default name for it.
func (s *Store) SyncSources(ctx context.Context, libs []SourceConfig) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Rows from before names came from types: a name other than the old
	// folder-based default was typed in by hand.
	if err := markLegacyNames(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE library_source SET enabled = 0 WHERE kind = 'directory'`); err != nil {
		return err
	}
	for _, l := range libs {
		t := l.Type
		if !libraryTypes[t] {
			t = ""
		}
		guess := t
		if guess == "" {
			guess = GuessType(l.Path)
		}
		name := strings.TrimSpace(l.Name)
		src := NameDefault
		if name != "" {
			src = NameConfig
		} else {
			name = TypeLabel(guess) // placeholder; numbered below
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO library_source (kind, path, name, type, name_custom) VALUES ('directory', ?1, ?2, ?3, ?4)
			ON CONFLICT(path) DO UPDATE SET enabled = 1,
				type = CASE WHEN ?5 != '' THEN ?5 ELSE type END,
				name = CASE WHEN ?4 = 2 THEN ?2 ELSE name END,
				name_custom = CASE WHEN ?4 = 2 THEN 2 WHEN name_custom = 2 THEN 0 ELSE name_custom END`,
			l.Path, name, guess, src, t); err != nil {
			return err
		}
	}
	if err := defaultNames(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func markLegacyNames(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, path, name FROM library_source WHERE name_custom IS NULL`)
	if err != nil {
		return err
	}
	type row struct {
		id     int64
		custom bool
	}
	var todo []row
	for rows.Next() {
		var id int64
		var p, n string
		if err := rows.Scan(&id, &p, &n); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, row{id, n != folderName(p)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range todo {
		src := NameDefault
		if r.custom {
			src = NameCustom
		}
		if _, err := tx.ExecContext(ctx, `UPDATE library_source SET name_custom = ? WHERE id = ?`, src, r.id); err != nil {
			return err
		}
	}
	return nil
}

// defaultNames names the enabled libraries that have no name of their own
// after their type, numbering repeats in library order: "Books", "Books 2",
// "Comics". Names taken by other libraries are skipped.
func defaultNames(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, type, name, COALESCE(name_custom, 0) FROM library_source WHERE enabled = 1 ORDER BY id`)
	if err != nil {
		return err
	}
	type lib struct {
		id         int64
		typ, name  string
		hasOwnName bool
	}
	var libs []lib
	taken := map[string]bool{}
	for rows.Next() {
		var l lib
		var src int
		if err := rows.Scan(&l.id, &l.typ, &l.name, &src); err != nil {
			rows.Close()
			return err
		}
		l.hasOwnName = src != NameDefault
		if l.hasOwnName {
			taken[strings.ToLower(l.name)] = true
		}
		libs = append(libs, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, l := range libs {
		if l.hasOwnName {
			continue
		}
		base := TypeLabel(l.typ)
		name := base
		for n := 2; taken[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s %d", base, n)
		}
		taken[strings.ToLower(name)] = true
		if name != l.name {
			if _, err := tx.ExecContext(ctx, `UPDATE library_source SET name = ? WHERE id = ?`, name, l.id); err != nil {
				return err
			}
		}
	}
	return nil
}

// Libraries lists the enabled libraries with their book counts.
func (s *Store) Libraries(ctx context.Context) ([]Library, error) {
	rows, err := s.R.QueryContext(ctx, `SELECT src.id, src.name, COALESCE(src.name_custom, 0), src.path, src.type, src.last_scan_at,
		(SELECT COUNT(*) FROM book b WHERE b.source_id = src.id AND b.missing_at IS NULL)
		FROM library_source src WHERE src.enabled = 1`+libFilter(ctx, "src.id")+` ORDER BY src.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Library{}
	for rows.Next() {
		var l Library
		var src int
		var last sql.NullString
		if err := rows.Scan(&l.ID, &l.Name, &src, &l.Path, &l.Type, &last, &l.Books); err != nil {
			return nil, err
		}
		l.NameSource = nameSources[src]
		if last.Valid {
			l.LastScanAt = &last.String
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// LibraryType returns a library's type ("" if there is no such library).
func (s *Store) LibraryType(ctx context.Context, q querier, id int64) string {
	var t string
	q.QueryRowContext(ctx, `SELECT type FROM library_source WHERE id = ?`, id).Scan(&t)
	return t
}

// UpdateLibrary changes a library's name or type. An empty name goes back
// to the default name for its type. It reports whether the type changed,
// which needs a rescan (image folders are indexed or not by type).
func (s *Store) UpdateLibrary(ctx context.Context, id int64, name, typ *string) (bool, error) {
	old := s.LibraryType(ctx, s.DB, id)
	if old == "" {
		return false, ErrNotFound
	}
	if typ != nil && *typ != old && !libraryTypes[*typ] {
		return false, invalid("type must be books, comics or manga")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if name != nil {
		n := strings.TrimSpace(*name)
		if len(n) > 100 {
			return false, invalid("a library name can be up to 100 characters")
		}
		if n == "" {
			_, err = tx.ExecContext(ctx, `UPDATE library_source SET name_custom = 0 WHERE id = ?`, id)
		} else {
			var dup int
			tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM library_source WHERE enabled = 1 AND id != ? AND name = ? COLLATE NOCASE`, id, n).Scan(&dup)
			if dup > 0 {
				return false, invalid("another library is already called " + n)
			}
			_, err = tx.ExecContext(ctx, `UPDATE library_source SET name = ?, name_custom = 1 WHERE id = ?`, n, id)
		}
		if err != nil {
			return false, err
		}
	}
	changed := typ != nil && *typ != old
	if changed {
		if _, err := tx.ExecContext(ctx, `UPDATE library_source SET type = ? WHERE id = ?`, *typ, id); err != nil {
			return false, err
		}
	}
	// A default name follows the type, and freed names are reused.
	if err := defaultNames(ctx, tx); err != nil {
		return false, err
	}
	return changed, tx.Commit()
}

// --- comic layout per folder ------------------------------------------------

// Layout modes say how comics in a folder are grouped into books:
//
//	auto      the library's default: in comics and manga libraries, folders
//	          of images are chapters of the folder holding them
//	          ({title}/{chapter}/{page}.jpg) and archives are books; in book
//	          libraries folders of images are skipped
//	chapters  image folders and CBZ/CBR files are chapters of the folder
//	          holding them
//	books     each image folder or archive is a book of its own
//	ignore    folders of images aren't indexed (archives still are)
var layoutModes = map[string]bool{"auto": true, "chapters": true, "books": true, "ignore": true}

// FolderLayouts returns a library's folder settings, folder -> mode.
func (s *Store) FolderLayouts(ctx context.Context, sourceID int64) (map[string]string, error) {
	rows, err := s.R.QueryContext(ctx, `SELECT folder, mode FROM folder_layout WHERE source_id = ?`, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var f, m string
		if err := rows.Scan(&f, &m); err != nil {
			return nil, err
		}
		out[f] = m
	}
	return out, rows.Err()
}

// FolderLayout describes the comic layout in effect for one folder.
type FolderLayout struct {
	Mode      string `json:"mode"`      // set on this folder ("" for none)
	Effective string `json:"effective"` // what applies here
	From      string `json:"from"`      // folder the effective mode comes from; "" with Default
	Default   bool   `json:"default"`   // no folder sets it: the library type decides
	Type      string `json:"type"`      // the library's type
}

// LayoutFor resolves the mode for folder from the settings: the nearest
// setting on the folder or above it.
func LayoutFor(layouts map[string]string, folder string) (mode, from string, ok bool) {
	for f := strings.Trim(folder, "/"); ; f = parentDir(f) {
		if m, ok := layouts[f]; ok && m != "auto" {
			return m, f, true
		} else if ok {
			return "auto", f, true
		}
		if f == "" {
			return "auto", "", false
		}
	}
}

func parentDir(f string) string {
	if d := path.Dir(f); d != "." {
		return d
	}
	return ""
}

// GetFolderLayout reports the layout for one folder of a library.
func (s *Store) GetFolderLayout(ctx context.Context, sourceID int64, folder string) (*FolderLayout, error) {
	typ := s.LibraryType(ctx, s.R, sourceID)
	if typ == "" {
		return nil, ErrNotFound
	}
	layouts, err := s.FolderLayouts(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	folder = strings.Trim(folder, "/")
	l := &FolderLayout{Mode: layouts[folder], Type: typ}
	m, from, ok := LayoutFor(layouts, folder)
	l.Effective, l.From, l.Default = m, from, !ok || m == "auto"
	return l, nil
}

// SetFolderLayout sets (or with mode "", clears) a folder's comic layout.
// The caller rescans the library so books are regrouped.
func (s *Store) SetFolderLayout(ctx context.Context, sourceID int64, folder, mode string) error {
	if s.LibraryType(ctx, s.DB, sourceID) == "" {
		return ErrNotFound
	}
	folder = strings.Trim(path.Clean("/"+strings.TrimSpace(folder)), "/")
	if mode == "" {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM folder_layout WHERE source_id = ? AND folder = ?`, sourceID, folder)
		return err
	}
	if !layoutModes[mode] {
		return invalid("mode must be auto, chapters, books or ignore")
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO folder_layout (source_id, folder, mode) VALUES (?, ?, ?)
		ON CONFLICT(source_id, folder) DO UPDATE SET mode = excluded.mode`, sourceID, folder, mode)
	return err
}

// Comic books made from a folder (chapters in subfolders, or a folder of
// images) are keyed by the folder's path with a trailing slash, which no
// file's key can have.

// IsFolderKey reports whether a source key is a folder's.
func IsFolderKey(k string) bool { return strings.HasSuffix(k, "/") && !IsBundleKey(k) }

// FolderKey is the source key of a book made from folder rel.
func FolderKey(rel string) string { return rel + "/" }

// FolderKeyRel is the folder path of a folder key.
func FolderKeyRel(k string) string { return strings.TrimSuffix(k, "/") }

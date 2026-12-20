package store

import (
	"sort"

	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/Alanaktion/weread/internal/natural"
	"strings"
	"time"
	"unicode"
)

type Ref struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type SeriesRef struct {
	ID    int64    `json:"id"`
	Name  string   `json:"name"`
	Index *float64 `json:"index,omitempty"`
}

type Progress struct {
	BookFileID *int64  `json:"fileId,omitempty"`
	Locator    string  `json:"locator"`
	Percent    float64 `json:"percent"`
	Status     string  `json:"status"`
	StartedAt  *string `json:"startedAt,omitempty"`
	FinishedAt *string `json:"finishedAt,omitempty"`
	UpdatedAt  string  `json:"updatedAt"`
	Device     string  `json:"device,omitempty"`
}

type BookFile struct {
	ID     int64  `json:"id"`
	Format string `json:"format"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Part   int    `json:"part,omitempty"`  // order within a combined book
	Pages  int    `json:"pages,omitempty"` // comics
}

type Book struct {
	ID          int64      `json:"id"`
	Title       string     `json:"title"`
	Subtitle    string     `json:"subtitle,omitempty"`
	Authors     []Ref      `json:"authors"`
	Series      *SeriesRef `json:"series,omitempty"`
	HasCover    bool       `json:"hasCover"`
	AddedAt     string     `json:"addedAt"`
	UpdatedAt   string     `json:"updatedAt"`
	Missing     bool       `json:"missing,omitempty"`
	Progress    *Progress  `json:"progress,omitempty"`
	Favorite    bool       `json:"favorite"`
	Words       int        `json:"words,omitempty"`    // estimated length in words
	FileSize    int64      `json:"fileSize,omitempty"` // largest file, in bytes
	Pages       int        `json:"pages,omitempty"`    // comics: number of pages
	LibraryID   int64      `json:"library"`
	Description string     `json:"description,omitempty"`
	Language    string     `json:"language,omitempty"`
	Publisher   string     `json:"publisher,omitempty"`
	PublishedAt string     `json:"publishedAt,omitempty"`
	ISBN        string     `json:"isbn,omitempty"`
	Tags        []Tag      `json:"tags,omitempty"`
	Files       []BookFile `json:"files,omitempty"`
	Lists       []Ref      `json:"lists,omitempty"`    // reading lists containing the book (detail only)
	Chapters    bool       `json:"chapters,omitempty"` // a comic whose files are chapters (detail only)
}

type Tag struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Origin string `json:"origin"`
}

type ListParams struct {
	Query     string
	AuthorID  int64
	SeriesID  int64
	TagIDs    []int64 // books with all of these tags
	ListID    int64   // books in a reading list, in list order by default
	Favorite  bool
	Status    string   // unread | reading | finished | abandoned
	Missing   []string // missing:author etc. (see missingClause)
	Folder    string   // books with a file under this folder
	Library   int64    // books in one library (source id)
	Words     string   // length range in words, e.g. "40k-100k" or ">200k"
	Size      string   // file size range, e.g. "1mb-5mb" or "<1mb"
	Format    string   // file format, e.g. epub
	Language  string   // language code prefix, e.g. en
	Sort      string   // title | added | author | recent | series | relevance | favorited | list | finished | longest | shortest | largest
	Limit     int
	Offset    int
	WithTotal bool
}

var ErrNotFound = errors.New("not found")

// ftsQuery turns free text into an FTS5 query: every word must match, and
// the last word may be a prefix (search-as-you-type).
func ftsQuery(q string) string {
	words := strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	for i, w := range words {
		words[i] = `"` + w + `"`
		if i == len(words)-1 {
			words[i] += "*"
		}
	}
	return strings.Join(words, " ")
}

const bookCols = `b.id, b.title, b.subtitle, b.cover_ref != '', b.added_at, b.updated_at, b.missing_at IS NOT NULL,
	s.id, s.name, b.series_index,
	p.book_file_id, p.locator, p.percent, p.status, p.started_at, p.finished_at, p.updated_at, p.device,
	fav.user_id IS NOT NULL, b.word_count, b.file_size, b.page_count, b.source_id`

// detailJoins must follow `FROM book b` wherever bookCols is selected.
const detailJoins = ` LEFT JOIN series s ON s.id = b.series_id
	LEFT JOIN progress p ON p.book_id = b.id AND p.user_id = ?1
	LEFT JOIN favorite fav ON fav.book_id = b.id AND fav.user_id = ?1`

func scanBook(sc interface{ Scan(...any) error }) (*Book, error) {
	var b Book
	var sid sql.NullInt64
	var sname sql.NullString
	var sidx sql.NullFloat64
	var pf sql.NullInt64
	var ploc, pstatus, pupd, pdev sql.NullString
	var ppct sql.NullFloat64
	var pstart, pfin sql.NullString
	if err := sc.Scan(&b.ID, &b.Title, &b.Subtitle, &b.HasCover, &b.AddedAt, &b.UpdatedAt, &b.Missing,
		&sid, &sname, &sidx, &pf, &ploc, &ppct, &pstatus, &pstart, &pfin, &pupd, &pdev, &b.Favorite, &b.Words, &b.FileSize, &b.Pages, &b.LibraryID); err != nil {
		return nil, err
	}
	if sid.Valid {
		b.Series = &SeriesRef{ID: sid.Int64, Name: sname.String}
		if sidx.Valid {
			b.Series.Index = &sidx.Float64
		}
	}
	if pupd.Valid {
		b.Progress = &Progress{Locator: ploc.String, Percent: ppct.Float64, Status: pstatus.String,
			UpdatedAt: pupd.String, Device: pdev.String}
		if pf.Valid {
			b.Progress.BookFileID = &pf.Int64
		}
		if pstart.Valid {
			b.Progress.StartedAt = &pstart.String
		}
		if pfin.Valid {
			b.Progress.FinishedAt = &pfin.String
		}
	}
	b.Authors = []Ref{}
	return &b, nil
}

// ListBooks returns a page of books and, if requested, the total count for
// the filter (-1 otherwise).
//
// It runs in two steps so deep pages stay fast on huge libraries: first the
// page of ids is found by walking a sort index on the book table alone
// (joining progress only when a filter or sort needs it), then details are
// loaded for just those ids.
func (s *Store) ListBooks(ctx context.Context, userID int64, p ListParams) ([]*Book, int, error) {
	if err := s.expandSmart(ctx, userID, &p); err != nil {
		return nil, 0, err
	}
	f := buildFilter(ctx, userID, &p)
	from, w, args, order := f.from, f.where, f.args, f.order
	total := -1 // only counted when asked: COUNT(*) is the slow part on huge libraries
	if p.WithTotal {
		if err := s.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+from+` WHERE `+w, args...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}
	if p.Limit <= 0 || p.Limit > 500 {
		p.Limit = 60
	}
	rows, err := s.R.QueryContext(ctx, fmt.Sprintf(`SELECT b.id FROM %s WHERE %s ORDER BY %s LIMIT %d OFFSET %d`,
		from, w, order, p.Limit, max(p.Offset, 0)), args...)
	if err != nil {
		return nil, 0, err
	}
	var ids []string
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, 0, err
		}
		ids = append(ids, fmt.Sprint(id))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	books, err := s.booksByID(ctx, userID, ids)
	return books, total, err
}

// filter is a ListParams turned into SQL pieces: FROM clause, WHERE clause
// with its arguments (FROM placeholders first) and ORDER BY.
type filter struct {
	from, where, order string
	args               []any
}

func buildFilter(ctx context.Context, userID int64, p *ListParams) filter {
	// Field filters typed into the search box (author:, is:unread, ...).
	qf := parseQuery(p.Query)
	if qf.status != "" && p.Status == "" {
		p.Status = qf.status
	}
	if qf.favorite {
		p.Favorite = true
	}
	where := []string{"b.missing_at IS NULL" + libFilter(ctx, "b.source_id")}
	// Placeholders in FROM come before those in WHERE, so collect separately.
	var fromArgs, args []any
	from := `book b`
	needProgress := p.Sort == "recent" || p.Sort == "finished" || p.Status != ""
	if needProgress {
		from += ` LEFT JOIN progress p ON p.book_id = b.id AND p.user_id = ?`
		fromArgs = append(fromArgs, userID)
	}
	fts := ftsQuery(qf.text)
	if fts != "" {
		from += ` JOIN book_fts ON book_fts.rowid = b.id`
		where = append(where, "book_fts MATCH ?")
		args = append(args, fts)
	}
	if p.Format != "" {
		qf.format = append(qf.format, strings.ToLower(p.Format))
	}
	if p.Language != "" {
		qf.lang = append(qf.lang, p.Language)
	}
	if p.Folder != "" || p.Library != 0 {
		c, a := folderClause(p.Library, p.Folder)
		where, args = append(where, c), append(args, a...)
	}
	for _, v := range p.Missing {
		if _, ok := missingClause(v); ok {
			qf.missing = append(qf.missing, v)
		}
	}
	if r, ok := parseRange(p.Words, false); ok {
		qf.words = append(qf.words, r)
	}
	if r, ok := parseRange(p.Size, true); ok {
		qf.size = append(qf.size, r)
	}
	fw, fa := qf.clauses(ctx)
	where, args = append(where, fw...), append(args, fa...)
	if p.ListID > 0 {
		from += ` JOIN reading_list_item li ON li.book_id = b.id
			JOIN reading_list rl ON rl.id = li.list_id AND rl.user_id = ? AND rl.id = ?`
		fromArgs = append(fromArgs, userID, p.ListID)
	}
	if p.Favorite {
		from += ` JOIN favorite fav ON fav.book_id = b.id AND fav.user_id = ?`
		fromArgs = append(fromArgs, userID)
	}
	if p.AuthorID > 0 {
		where = append(where, "b.id IN (SELECT book_id FROM book_author WHERE author_id = ?)")
		args = append(args, p.AuthorID)
	}
	if p.SeriesID > 0 {
		where = append(where, "b.series_id = ?")
		args = append(args, p.SeriesID)
	}
	for _, id := range p.TagIDs {
		where = append(where, "b.id IN (SELECT bt.book_id FROM book_tag bt WHERE bt.tag_id = ?"+tagFilter(ctx, "bt")+")")
		args = append(args, id)
	}
	if p.Sort == "recent" {
		where = append(where, "p.updated_at IS NOT NULL")
	}
	switch p.Status {
	case "unread":
		where = append(where, "(p.status IS NULL OR p.status = 'unread')")
	case "reading", "finished", "abandoned":
		where = append(where, "p.status = ?")
		args = append(args, p.Status)
	}
	// Each order matches an index in 002_scale.sql.
	order := "b.sort_title COLLATE NOCASE, b.id"
	switch p.Sort {
	case "added":
		order = "b.added_at DESC, b.id DESC"
	case "recent":
		// "Recently read" lists only books that have reading progress.
		order = "p.updated_at DESC, b.id"
	case "longest":
		order = "b.word_count DESC, b.id"
	case "shortest":
		// Unknown lengths (0) last.
		order = "b.word_count = 0, b.word_count, b.id"
	case "largest":
		order = "b.file_size DESC, b.id"
	case "finished":
		order = "p.finished_at IS NULL, p.finished_at DESC, b.id DESC"
	case "author":
		order = "b.author_sort = '', b.author_sort COLLATE NOCASE, b.sort_title COLLATE NOCASE, b.id"
	case "series":
		order = "b.series_sort = '', b.series_sort COLLATE NOCASE, b.series_index, b.sort_title COLLATE NOCASE, b.id"
	case "relevance":
		if fts != "" {
			order = "bm25(book_fts, 10.0, 5.0, 8.0, 6.0, 3.0, 1.0)"
		}
	case "favorited":
		if p.Favorite {
			order = "fav.created_at DESC, b.id"
		}
	}
	if p.ListID > 0 && (p.Sort == "" || p.Sort == "list") {
		order = "li.position, b.id"
	}
	return filter{from: from, where: strings.Join(where, " AND "), order: order, args: append(fromArgs, args...)}
}

// booksByID loads list details for the given ids, keeping their order.
// Unknown ids are dropped.
func (s *Store) booksByID(ctx context.Context, userID int64, ids []string) ([]*Book, error) {
	books := make([]*Book, 0, len(ids))
	if len(ids) == 0 {
		return books, nil
	}
	pos := map[int64]int{}
	for i, id := range ids {
		var n int64
		fmt.Sscan(id, &n)
		pos[n] = i
	}
	// The library filter here is a safety net: every list of books passes
	// through this, so nothing from a library the viewer can't see slips out.
	rows, err := s.R.QueryContext(ctx, `SELECT `+bookCols+` FROM book b`+detailJoins+`
		WHERE b.id IN (`+strings.Join(ids, ",")+`)`+libFilter(ctx, "b.source_id"), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	slots := make([]*Book, len(ids))
	byID := map[int64]*Book{}
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			return nil, err
		}
		slots[pos[b.ID]] = b
		byID[b.ID] = b
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.attachAuthors(ctx, byID); err != nil {
		return nil, err
	}
	for _, b := range slots {
		if b != nil {
			books = append(books, b)
		}
	}
	return books, nil
}

func (s *Store) attachAuthors(ctx context.Context, byID map[int64]*Book) error {
	if len(byID) == 0 {
		return nil
	}
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, fmt.Sprint(id))
	}
	rows, err := s.R.QueryContext(ctx, `SELECT ba.book_id, a.id, a.name FROM book_author ba
		JOIN author a ON a.id = ba.author_id WHERE ba.book_id IN (`+strings.Join(ids, ",")+`)
		ORDER BY ba.book_id, ba.position`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var bid int64
		var r Ref
		if err := rows.Scan(&bid, &r.ID, &r.Name); err != nil {
			return err
		}
		byID[bid].Authors = append(byID[bid].Authors, r)
	}
	return rows.Err()
}

// GetBook returns full details for one book, including missing ones.
func (s *Store) GetBook(ctx context.Context, userID, id int64) (*Book, error) {
	row := s.R.QueryRowContext(ctx, `SELECT `+bookCols+`, b.description, b.language, b.publisher, b.published_at, b.isbn
		FROM book b`+detailJoins+` WHERE b.id = ?2`+libFilter(ctx, "b.source_id"), userID, id)
	var extra [5]string
	b, err := scanBook(scanFunc(func(dest ...any) error {
		return row.Scan(append(dest, &extra[0], &extra[1], &extra[2], &extra[3], &extra[4])...)
	}))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	b.Description, b.Language, b.Publisher, b.PublishedAt, b.ISBN = extra[0], extra[1], extra[2], extra[3], extra[4]
	if err := s.attachAuthors(ctx, map[int64]*Book{b.ID: b}); err != nil {
		return nil, err
	}
	rows, err := s.R.QueryContext(ctx, `SELECT t.id, t.name, t.origin FROM book_tag bt JOIN tag t ON t.id = bt.tag_id
		WHERE bt.book_id = ? AND (bt.user_id IS NULL OR bt.user_id = ?) ORDER BY t.name COLLATE NOCASE`, id, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t Tag
		rows.Scan(&t.ID, &t.Name, &t.Origin)
		b.Tags = append(b.Tags, t)
	}
	rows.Close()
	if b.Files, err = s.BookFiles(ctx, id); err != nil {
		return nil, err
	}
	var key string
	s.R.QueryRowContext(ctx, `SELECT source_key FROM book WHERE id = ?`, id).Scan(&key)
	b.Chapters = IsFolderKey(key)
	rows, err = s.R.QueryContext(ctx, `SELECT l.id, l.name FROM reading_list_item li JOIN reading_list l ON l.id = li.list_id
		WHERE li.book_id = ? AND l.user_id = ? ORDER BY l.name COLLATE NOCASE`, id, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Ref
		if err := rows.Scan(&r.ID, &r.Name); err != nil {
			return nil, err
		}
		b.Lists = append(b.Lists, r)
	}
	return b, rows.Err()
}

type scanFunc func(dest ...any) error

func (f scanFunc) Scan(dest ...any) error { return f(dest...) }

func (s *Store) BookFiles(ctx context.Context, bookID int64) ([]BookFile, error) {
	var key string
	s.R.QueryRowContext(ctx, `SELECT source_key FROM book WHERE id = ?`, bookID).Scan(&key)
	rows, err := s.R.QueryContext(ctx, `SELECT id, format, path, size, part, pages FROM book_file WHERE book_id = ? ORDER BY part,
		CASE format WHEN 'epub' THEN 0 WHEN 'azw3' THEN 1 WHEN 'mobi' THEN 2 WHEN 'fb2' THEN 3 WHEN 'cbz' THEN 4 WHEN 'cbr' THEN 5 ELSE 9 END`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := []BookFile{}
	for rows.Next() {
		var f BookFile
		if err := rows.Scan(&f.ID, &f.Format, &f.Path, &f.Size, &f.Part, &f.Pages); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	if IsFolderKey(key) {
		// A comic made of a folder: its files are chapters, read in name order.
		sort.SliceStable(files, func(i, j int) bool { return natural.Less(files[i].Path, files[j].Path) })
	}
	return files, rows.Err()
}

// FileLocation resolves a book file to its source root and relative path.
type FileLocation struct {
	BookFile
	BookID     int64
	Root       string
	Mtime      int64
	BookTitle  string
	BookAuthor string
	Language   string
}

func (s *Store) GetFile(ctx context.Context, bookID, fileID int64) (*FileLocation, error) {
	var f FileLocation
	err := s.R.QueryRowContext(ctx, `SELECT f.id, f.format, f.path, f.size, f.part, f.mtime, b.id, src.path, b.title, b.language,
		IFNULL((SELECT a.name FROM book_author ba JOIN author a ON a.id = ba.author_id WHERE ba.book_id = b.id ORDER BY ba.position LIMIT 1), '')
		FROM book_file f JOIN book b ON b.id = f.book_id JOIN library_source src ON src.id = b.source_id
		WHERE f.id = ? AND f.book_id = ?`, fileID, bookID).Scan(&f.ID, &f.Format, &f.Path, &f.Size, &f.Part, &f.Mtime,
		&f.BookID, &f.Root, &f.BookTitle, &f.Language, &f.BookAuthor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &f, err
}

// CoverLocation says where a book's embedded cover lives.
type CoverLocation struct {
	Root, Path, Format, Ref string
	Size, Mtime             int64
}

func (s *Store) Cover(ctx context.Context, bookID int64) (*CoverLocation, error) {
	var c CoverLocation
	err := s.R.QueryRowContext(ctx, `SELECT src.path, f.path, f.format, b.cover_ref, f.size, f.mtime
		FROM book b JOIN book_file f ON f.id = b.cover_file_id JOIN library_source src ON src.id = b.source_id
		WHERE b.id = ? AND b.cover_ref != ''`, bookID).Scan(&c.Root, &c.Path, &c.Format, &c.Ref, &c.Size, &c.Mtime)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &c, err
}

type ProgressUpdate struct {
	BookFileID *int64   `json:"fileId"`
	Locator    *string  `json:"locator"`
	Percent    *float64 `json:"percent"`
	Status     *string  `json:"status"`
	Device     string   `json:"device"`
	// UpdatedAt lets a client that was offline submit an older position
	// without clobbering a newer one (last write wins by timestamp).
	UpdatedAt *time.Time `json:"updatedAt"`
}

var validStatus = map[string]bool{"unread": true, "reading": true, "finished": true, "abandoned": true}

// SaveProgress merges an update into the stored progress. Reading position
// updates move an unread book to "reading"; status can also be set directly.
func (s *Store) SaveProgress(ctx context.Context, userID, bookID int64, u ProgressUpdate) (*Progress, error) {
	if u.Status != nil && !validStatus[*u.Status] {
		return nil, fmt.Errorf("invalid status %q", *u.Status)
	}
	if u.Percent != nil && (*u.Percent < 0 || *u.Percent > 1) {
		return nil, fmt.Errorf("percent must be between 0 and 1")
	}
	now := time.Now().UTC()
	ts := now
	if u.UpdatedAt != nil && u.UpdatedAt.Before(now) {
		ts = u.UpdatedAt.UTC()
	}
	tss := ts.Format(time.RFC3339)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM book b WHERE b.id = ?`+libFilter(ctx, "b.source_id"), bookID).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, ErrNotFound
	}
	var cur Progress
	var curFile sql.NullInt64
	var start, fin sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT book_file_id, locator, percent, status, started_at, finished_at, updated_at, device
		FROM progress WHERE user_id = ? AND book_id = ?`, userID, bookID).Scan(&curFile, &cur.Locator, &cur.Percent,
		&cur.Status, &start, &fin, &cur.UpdatedAt, &cur.Device)
	isNew := errors.Is(err, sql.ErrNoRows)
	if err != nil && !isNew {
		return nil, err
	}
	if isNew {
		cur.Status = "unread"
	} else if cur.UpdatedAt > tss {
		// Stale update from an offline device: keep the newer position.
		return s.getProgress(ctx, tx, userID, bookID)
	}
	if curFile.Valid {
		cur.BookFileID = &curFile.Int64
	}
	if u.BookFileID != nil {
		cur.BookFileID = u.BookFileID
	}
	if u.Locator != nil {
		cur.Locator = *u.Locator
	}
	if u.Percent != nil {
		cur.Percent = *u.Percent
	}
	if u.Status != nil {
		cur.Status = *u.Status
	} else if (u.Locator != nil || u.Percent != nil) && cur.Status == "unread" {
		cur.Status = "reading"
	}
	if cur.Status != "unread" && !start.Valid {
		start = sql.NullString{String: tss, Valid: true}
	}
	if cur.Status == "finished" && !fin.Valid {
		fin = sql.NullString{String: tss, Valid: true}
	} else if cur.Status != "finished" {
		fin = sql.NullString{}
	}
	if u.Device != "" {
		cur.Device = u.Device
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO progress (user_id, book_id, book_file_id, locator, percent, status,
		started_at, finished_at, updated_at, device) VALUES (?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(user_id, book_id) DO UPDATE SET book_file_id=excluded.book_file_id, locator=excluded.locator,
		percent=excluded.percent, status=excluded.status, started_at=excluded.started_at,
		finished_at=excluded.finished_at, updated_at=excluded.updated_at, device=excluded.device`,
		userID, bookID, cur.BookFileID, cur.Locator, cur.Percent, cur.Status, start, fin, tss, cur.Device); err != nil {
		return nil, err
	}
	if cur.Status == "reading" || cur.Status == "finished" {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO reading_day (user_id, day) VALUES (?, ?)`,
			userID, ts.Local().Format("2006-01-02")); err != nil {
			return nil, err
		}
	}
	p, err := s.getProgress(ctx, tx, userID, bookID)
	if err != nil {
		return nil, err
	}
	return p, tx.Commit()
}

func (s *Store) getProgress(ctx context.Context, tx *sql.Tx, userID, bookID int64) (*Progress, error) {
	var p Progress
	var f sql.NullInt64
	var start, fin sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT book_file_id, locator, percent, status, started_at, finished_at, updated_at, device
		FROM progress WHERE user_id = ? AND book_id = ?`, userID, bookID).Scan(&f, &p.Locator, &p.Percent, &p.Status,
		&start, &fin, &p.UpdatedAt, &p.Device)
	if err != nil {
		return nil, err
	}
	if f.Valid {
		p.BookFileID = &f.Int64
	}
	if start.Valid {
		p.StartedAt = &start.String
	}
	if fin.Valid {
		p.FinishedAt = &fin.String
	}
	return &p, nil
}

// LibraryStats summarizes the library for the UI header and empty states.
type LibraryStats struct {
	Books     int `json:"books"`
	Authors   int `json:"authors"`
	Series    int `json:"series"`
	Sources   int `json:"sources"`
	Favorites int `json:"favorites"`
	Lists     int `json:"lists"`
}

func (s *Store) Stats(ctx context.Context, userID int64) (LibraryStats, error) {
	var st LibraryStats
	lf := libFilter(ctx, "b.source_id")
	err := s.R.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM book b WHERE b.missing_at IS NULL`+lf+`),
		(SELECT COUNT(DISTINCT ba.author_id) FROM book_author ba JOIN book b ON b.id = ba.book_id WHERE b.missing_at IS NULL`+lf+`),
		(SELECT COUNT(DISTINCT b.series_id) FROM book b WHERE b.series_id IS NOT NULL AND b.missing_at IS NULL`+lf+`),
		(SELECT COUNT(*) FROM library_source src WHERE src.enabled = 1`+libFilter(ctx, "src.id")+`),
		(SELECT COUNT(*) FROM favorite f JOIN book b ON b.id = f.book_id WHERE f.user_id = ?1 AND b.missing_at IS NULL`+lf+`),
		(SELECT COUNT(*) FROM reading_list WHERE user_id = ?1)`, userID).Scan(&st.Books, &st.Authors, &st.Series, &st.Sources, &st.Favorites, &st.Lists)
	return st, err
}

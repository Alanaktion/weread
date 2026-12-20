// Package scanner indexes library sources into the database.
//
// A scan is a streaming pipeline built for very large libraries:
//
//	walker ──groups──▶ N workers ──results──▶ one writer
//
// The walker reads one folder at a time and emits its books right away.
// Workers skip unchanged books using a snapshot of what is already indexed,
// and read metadata for new or changed ones in parallel. The writer commits
// in small batches (every few hundred books or half a second), so new titles
// show up in the library while the scan is still running.
package scanner

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Alanaktion/weread/internal/comic"
	"github.com/Alanaktion/weread/internal/meta"
	"github.com/Alanaktion/weread/internal/natural"
	"github.com/Alanaktion/weread/internal/store"
)

// formatRank orders formats by how good a source of metadata they are; the
// best file of a group provides the book's metadata and cover.
var formatRank = map[string]int{"epub": 0, "azw3": 1, "mobi": 2, "fb2": 3, "cbz": 5, "cbr": 6, "txt": 9}

const (
	batchSize     = 250
	batchInterval = 500 * time.Millisecond
)

type Status struct {
	Running   bool      `json:"running"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
	Seen      int       `json:"seen"`
	Added     int       `json:"added"`
	Updated   int       `json:"updated"`
	Missing   int       `json:"missing"`
	Errors    int       `json:"errors"`
	Error     string    `json:"error,omitempty"`
}

type Scanner struct {
	Store   *store.Store
	Log     *slog.Logger
	Workers int // metadata readers; defaults to the number of CPUs
	// AfterScan, if set, runs after each scan (in the background, never
	// two at once), for follow-up work like KOReader digests.
	AfterScan func(context.Context)
	afterBusy atomic.Bool

	mu     sync.Mutex // one scan at a time
	smu    sync.Mutex
	status Status
	again  atomic.Bool // another scan was asked for while one ran
}

// Request asks for a scan soon: now, or right after the running one (whose
// walk may already be past the change that prompted this).
func (s *Scanner) Request() {
	s.again.Store(true)
	go func() {
		for range 600 {
			if !s.again.Load() {
				return // the running scan picked it up
			}
			if err := s.ScanAll(context.Background()); !errors.Is(err, ErrRunning) {
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
	}()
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

var ErrRunning = errors.New("scan already running")

// ScanAll scans every enabled source. If a scan is already running it
// returns ErrRunning immediately.
func (s *Scanner) ScanAll(ctx context.Context) error {
	if !s.mu.TryLock() {
		return ErrRunning
	}
	defer s.mu.Unlock()
	s.again.Store(false)
	s.update(func(st *Status) { *st = Status{Running: true, StartedAt: time.Now()} })
	err := s.scanAll(ctx)
	for err == nil && s.again.Swap(false) {
		err = s.scanAll(ctx)
	}
	s.update(func(st *Status) {
		st.Running = false
		st.EndedAt = time.Now()
		if err != nil {
			st.Error = err.Error()
		}
	})
	st := s.Status()
	s.Log.Info("scan finished", "seen", st.Seen, "added", st.Added, "updated", st.Updated,
		"missing", st.Missing, "errors", st.Errors, "took", st.EndedAt.Sub(st.StartedAt).Round(time.Millisecond), "err", err)
	if s.AfterScan != nil && s.afterBusy.CompareAndSwap(false, true) {
		go func() {
			defer s.afterBusy.Store(false)
			s.AfterScan(context.WithoutCancel(ctx))
		}()
	}
	return err
}

func (s *Scanner) scanAll(ctx context.Context) error {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT id, kind, path, type FROM library_source WHERE enabled = 1`)
	if err != nil {
		return err
	}
	type src struct {
		id              int64
		kind, path, typ string
	}
	var srcs []src
	for rows.Next() {
		var x src
		if err := rows.Scan(&x.id, &x.kind, &x.path, &x.typ); err != nil {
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
			if err := s.scanDirectory(ctx, x.id, x.path, x.typ); err != nil {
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
	size, mtime int64  // for a folder of images: size is filled by workers, mtime is the folder's
	pages       int    // comics; counted by the walker for folders of images
	hash        string // filled by workers for new/changed files
}

// group is the set of files that make up one book: same folder, same base
// name, different extensions ("Dune.epub" + "Dune.azw3"). A comic made of
// a folder is a group of chapters instead (folders of images or archives,
// in name order), keyed by the folder (see store.FolderKey).
type group struct {
	key      string
	files    []diskFile
	chapters bool
}

type known struct {
	bookID      int64
	size, mtime int64
	pages       int
}

// snapshot is what the database knew at the start of the scan. It is read
// concurrently by workers and never modified.
type snapshot struct {
	books     map[string]int64 // source_key -> book id
	files     map[string]known // rel path -> file row
	fileCount map[int64]int    // book id -> number of files
	parts     map[string]int64 // rel path -> combined book it is a part of
}

type result struct {
	g       group
	bookID  int64     // existing book, 0 if new
	skip    bool      // unchanged
	part    *diskFile // set when the group is a part of a combined book (bookID)
	meta    *meta.Metadata
	metaErr error
}

func groupKey(rel string) string {
	lower := strings.ToLower(rel)
	if strings.HasSuffix(lower, ".kepub.epub") {
		return rel[:len(rel)-len(".kepub.epub")]
	}
	return strings.TrimSuffix(rel, path.Ext(rel))
}

func (s *Scanner) loadSnapshot(ctx context.Context, sourceID int64) (*snapshot, error) {
	snap := &snapshot{books: map[string]int64{}, files: map[string]known{}, fileCount: map[int64]int{}, parts: map[string]int64{}}
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT id, source_key FROM book WHERE source_id = ?`, sourceID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var k string
		if err := rows.Scan(&id, &k); err != nil {
			rows.Close()
			return nil, err
		}
		snap.books[k] = id
	}
	rows.Close()
	rows, err = s.Store.DB.QueryContext(ctx, `SELECT f.book_id, f.path, f.size, f.mtime, f.part, f.pages
		FROM book_file f JOIN book b ON b.id = f.book_id WHERE b.source_id = ?`, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k known
		var p string
		var part int
		if err := rows.Scan(&k.bookID, &p, &k.size, &k.mtime, &part, &k.pages); err != nil {
			return nil, err
		}
		snap.files[p] = k
		snap.fileCount[k.bookID]++
		if part > 0 {
			snap.parts[p] = k.bookID
		}
	}
	return snap, rows.Err()
}

// partOf finds the file of g that belongs to a combined book. Other files
// with the same name (say a .epub next to a combined .txt) are left alone.
func (snap *snapshot) partOf(g group) (*diskFile, int64, bool) {
	for i, f := range g.files {
		if id, ok := snap.parts[f.rel]; ok {
			k := snap.files[f.rel]
			return &g.files[i], id, k.size == f.size && k.mtime == f.mtime
		}
	}
	return nil, 0, false
}

func (snap *snapshot) unchanged(g group) (int64, bool) {
	id, ok := snap.books[g.key]
	if !ok || snap.fileCount[id] != len(g.files) {
		return id, false
	}
	for _, f := range g.files {
		k, ok := snap.files[f.rel]
		if !ok || k.bookID != id || k.mtime != f.mtime {
			return id, false
		}
		// A folder of images is compared by its mtime (which changes when
		// pages are added, removed or renamed) and page count, so pages
		// needn't be looked at one by one.
		if f.format == comic.Dir && k.pages != f.pages || f.format != comic.Dir && k.size != f.size {
			return id, false
		}
	}
	return id, true
}

func (s *Scanner) scanDirectory(ctx context.Context, sourceID int64, root, typ string) error {
	if fi, err := os.Stat(root); err != nil {
		return err
	} else if !fi.IsDir() {
		return errors.New(root + " is not a directory")
	}
	snap, err := s.loadSnapshot(ctx, sourceID)
	if err != nil {
		return err
	}
	layouts, err := s.Store.FolderLayouts(ctx, sourceID)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	groups := make(chan group, 256)
	results := make(chan result, 256)

	// Walker.
	walkErr := make(chan error, 1)
	go func() {
		defer close(groups)
		wk := &walker{s: s, ctx: ctx, root: root, typ: typ, layouts: layouts, out: groups}
		_, err := wk.walk("")
		walkErr <- err
	}()

	// Workers.
	n := s.Workers
	if n <= 0 {
		n = min(runtime.NumCPU(), 8)
	}
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for g := range groups {
				r := result{g: g}
				if p, id, same := snap.partOf(g); p != nil {
					r.part, r.bookID, r.skip = p, id, same
					if !same {
						full := filepath.Join(root, filepath.FromSlash(p.rel))
						p.hash = fingerprint(full, p.size)
						r.meta, r.metaErr = meta.Read(full, p.format)
					}
				} else if r.bookID, r.skip = snap.unchanged(g); !r.skip {
					if !g.chapters {
						sort.Slice(g.files, func(i, j int) bool { return formatRank[g.files[i].format] < formatRank[g.files[j].format] })
					}
					for i := range g.files {
						f := &g.files[i]
						full := filepath.Join(root, filepath.FromSlash(f.rel))
						if f.format == comic.Dir {
							f.size, f.hash = dirFingerprint(full)
						} else {
							f.hash = fingerprint(full, f.size)
						}
						if g.chapters && i > 0 && f.format != comic.Dir {
							if pages, err := comic.Pages(full, f.format); err == nil {
								f.pages = len(pages)
							}
						}
					}
					r.g = g
					best := &g.files[0]
					r.meta, r.metaErr = meta.Read(filepath.Join(root, filepath.FromSlash(best.rel)), best.format)
					if r.meta != nil && comic.IsComic(best.format) {
						best.pages = r.meta.Pages
						if g.chapters && len(g.files) > 1 {
							// The first chapter's details describe the chapter, not the
							// whole book; keep the ones that fit both.
							r.meta.Title, r.meta.SeriesIndex = "", nil
						}
						r.meta.Pages = 0
						for _, f := range g.files {
							r.meta.Pages += f.pages
						}
					}
				}
				select {
				case results <- r:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(results)
	}()

	// Writer (this goroutine).
	w := &writer{s: s, ctx: ctx, sourceID: sourceID, root: root, snap: snap,
		seenBooks: map[int64]bool{}, seenFiles: map[string]bool{}}
	if err := w.run(results); err != nil {
		cancel()
		return err
	}
	if err := <-walkErr; err != nil {
		return err
	}
	return w.finish()
}

// walker reads one folder at a time, emits its books, then recurses into
// subfolders, so books are discovered in a steady stream rather than after
// a full listing.
//
// Comics made of folders are worked out bottom-up: a folder of images is
// offered to the folder holding it, which (depending on the comic layout in
// effect, see store.FolderLayout) makes it and its siblings the chapters of
// one book ({title}/{chapter}/{page}.jpg), or makes each a book of its own.
type walker struct {
	s       *Scanner
	ctx     context.Context
	root    string
	typ     string            // library type
	layouts map[string]string // folder -> comic layout mode
	out     chan<- group
}

// mode is the comic layout in effect for folder rel.
func (w *walker) mode(rel string) string {
	m, _, _ := store.LayoutFor(w.layouts, rel)
	if m == "auto" && w.typ == store.TypeBooks {
		return "ignore" // book libraries skip folders of images unless told otherwise
	}
	return m
}

func (w *walker) emit(g group) error {
	select {
	case w.out <- g:
		return nil
	case <-w.ctx.Done():
		return w.ctx.Err()
	}
}

// single emits one comic file or folder as a book of its own.
func (w *walker) single(f diskFile) error {
	if f.format == comic.Dir {
		return w.emit(group{key: store.FolderKey(f.rel), files: []diskFile{f}, chapters: true})
	}
	return w.emit(group{key: groupKey(f.rel), files: []diskFile{f}})
}

// walk indexes folder rel and returns it when it is a folder of images
// whose parent decides what it becomes.
func (w *walker) walk(rel string) (*diskFile, error) {
	if w.ctx.Err() != nil {
		return nil, w.ctx.Err()
	}
	full := filepath.Join(w.root, filepath.FromSlash(rel))
	entries, err := os.ReadDir(full)
	if err != nil {
		w.s.Log.Warn("read dir", "path", rel, "err", err)
		w.s.update(func(st *Status) { st.Errors++ })
		return nil, nil // keep scanning the rest
	}
	mode := w.mode(rel)
	byKey := map[string]*group{}
	var order []string
	var dirs []string
	var archives []diskFile // comic archives that are chapters of this folder
	images := 0
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		childRel := name
		if rel != "" {
			childRel = rel + "/" + name
		}
		if e.IsDir() {
			dirs = append(dirs, childRel)
			continue
		}
		if comic.IsImage(name) {
			images++ // pages are counted, not stat'ed
			continue
		}
		format := meta.FormatOf(name)
		if format == "" {
			continue
		}
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		f := diskFile{rel: childRel, format: format, size: fi.Size(), mtime: fi.ModTime().Unix()}
		if mode == "chapters" && (format == comic.CBZ || format == comic.CBR) && rel != "" {
			archives = append(archives, f)
			continue
		}
		k := groupKey(childRel)
		g := byKey[k]
		if g == nil {
			g = &group{key: k}
			byKey[k] = g
			order = append(order, k)
		}
		g.files = append(g.files, f)
	}
	for _, k := range order {
		if err := w.emit(*byKey[k]); err != nil {
			return nil, err
		}
	}
	var cands []diskFile // chapter candidates: folders of images below, archives here
	for _, d := range dirs {
		c, err := w.walk(d)
		if err != nil {
			return nil, err
		}
		if c != nil {
			cands = append(cands, *c)
		}
	}
	cands = append(cands, archives...)
	var own *diskFile // this folder's own pages
	if images > 0 && rel != "" && mode != "ignore" {
		if fi, err := os.Stat(full); err == nil {
			own = &diskFile{rel: rel, format: comic.Dir, mtime: fi.ModTime().Unix(), pages: images}
		}
	}
	if len(cands) > 0 {
		if rel == "" || mode == "books" || mode == "ignore" {
			for _, c := range cands {
				if err := w.single(c); err != nil {
					return nil, err
				}
			}
		} else {
			// This folder is a book; its own pages (a cover, say) come first.
			sort.SliceStable(cands, func(i, j int) bool { return natural.Less(cands[i].rel, cands[j].rel) })
			files := cands
			if own != nil {
				files = append([]diskFile{*own}, cands...)
			}
			return nil, w.emit(group{key: store.FolderKey(rel), files: files, chapters: true})
		}
	}
	if own != nil {
		// Set on this folder itself: "books" or "chapters" both make it a
		// book, whatever its parent says.
		if m := w.layouts[rel]; m == "books" || m == "chapters" {
			return nil, w.single(*own)
		}
		return own, nil
	}
	return nil, nil
}

// dirFingerprint identifies a folder of images by its page names, so a
// moved or renamed folder is followed like a moved file. It also returns
// the pages' total size.
func dirFingerprint(full string) (int64, string) {
	entries, err := os.ReadDir(full)
	if err != nil {
		return 0, ""
	}
	h := sha256.New()
	var size int64
	for _, e := range entries {
		if e.IsDir() || !comic.IsImage(e.Name()) {
			continue
		}
		io.WriteString(h, e.Name())
		h.Write([]byte{0})
		if fi, err := e.Info(); err == nil {
			size += fi.Size()
		}
	}
	return size, "d1:" + hex.EncodeToString(h.Sum(nil)[:16])
}

// fingerprint is a cheap content identity used to follow moved or renamed
// files: size plus SHA-256 of the first and last 64 KiB. It costs at most
// 128 KiB of reads per file no matter how big the file is.
func fingerprint(p string, size int64) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	const chunk = 64 << 10
	h := sha256.New()
	var sz [8]byte
	binary.BigEndian.PutUint64(sz[:], uint64(size))
	h.Write(sz[:])
	if _, err := io.CopyN(h, f, chunk); err != nil && err != io.EOF {
		return ""
	}
	if size > 2*chunk {
		if _, err := f.Seek(-chunk, io.SeekEnd); err != nil {
			return ""
		}
		if _, err := io.Copy(h, f); err != nil {
			return ""
		}
	}
	return "q1:" + hex.EncodeToString(h.Sum(nil)[:16])
}

type writer struct {
	s         *Scanner
	ctx       context.Context
	sourceID  int64
	root      string
	snap      *snapshot
	seenBooks map[int64]bool
	seenFiles map[string]bool
	relinked  map[string]bool // old source keys taken over by moved books

	tx      *sql.Tx
	pending int
	opened  time.Time
}

func (w *writer) begin() error {
	if w.tx != nil {
		return nil
	}
	tx, err := w.s.Store.DB.BeginTx(w.ctx, nil)
	if err != nil {
		return err
	}
	w.tx, w.opened, w.pending = tx, time.Now(), 0
	return nil
}

func (w *writer) commit() error {
	if w.tx == nil {
		return nil
	}
	err := w.tx.Commit()
	w.tx = nil
	return err
}

func (w *writer) run(results <-chan result) error {
	defer func() {
		if w.tx != nil {
			w.tx.Rollback()
		}
	}()
	tick := time.NewTicker(batchInterval)
	defer tick.Stop()
	for {
		select {
		case r, ok := <-results:
			if !ok {
				return w.commit()
			}
			if err := w.handle(r); err != nil {
				return err
			}
			if w.pending >= batchSize {
				if err := w.commit(); err != nil {
					return err
				}
			}
		case <-tick.C:
			// Commit whatever is pending so the UI sees new books promptly.
			if w.tx != nil && time.Since(w.opened) >= batchInterval {
				if err := w.commit(); err != nil {
					return err
				}
			}
		case <-w.ctx.Done():
			return w.ctx.Err()
		}
	}
}

func (w *writer) handle(r result) error {
	for _, f := range r.g.files {
		w.seenFiles[f.rel] = true
	}
	if r.skip {
		w.seenBooks[r.bookID] = true
		w.s.update(func(st *Status) { st.Seen++ })
		return nil
	}
	if err := w.begin(); err != nil {
		return err
	}
	w.pending++
	if r.part != nil {
		w.seenBooks[r.bookID] = true
		w.s.update(func(st *Status) { st.Seen++; st.Updated++ })
		return w.updatePart(r.bookID, r.part, r.meta)
	}
	if r.metaErr != nil {
		w.s.Log.Debug("metadata", "path", r.g.files[0].rel, "err", r.metaErr)
	}
	bookID := r.bookID
	isNew := bookID == 0
	if isNew {
		if id := w.relinkPart(r.g); id != 0 {
			w.seenBooks[id] = true
			w.s.update(func(st *Status) { st.Seen++; st.Updated++ })
			return nil
		}
		bookID = w.relink(r.g)
	}
	// Savepoint so one bad book doesn't abort the whole batch.
	if _, err := w.tx.ExecContext(w.ctx, `SAVEPOINT book`); err != nil {
		return err
	}
	id, err := indexBook(w.ctx, w.s.Store, w.tx, w.sourceID, r.g, bookID, r.meta)
	if err != nil {
		w.tx.ExecContext(w.ctx, `ROLLBACK TO book`)
		w.tx.ExecContext(w.ctx, `RELEASE book`)
		w.s.Log.Warn("index", "book", r.g.key, "err", err)
		w.s.update(func(st *Status) { st.Seen++; st.Errors++ })
		return nil
	}
	if _, err := w.tx.ExecContext(w.ctx, `RELEASE book`); err != nil {
		return err
	}
	w.seenBooks[id] = true
	w.s.update(func(st *Status) {
		st.Seen++
		if isNew && bookID == 0 {
			st.Added++
		} else {
			st.Updated++
		}
	})
	return nil
}

// relink finds an existing book whose file was moved or renamed to this new
// location (same fingerprint, old path gone), so progress, tags and lists
// follow the file. Returns 0 if there is none.
func (w *writer) relink(g group) int64 {
	for _, f := range g.files {
		if f.hash == "" {
			continue
		}
		rows, err := w.tx.QueryContext(w.ctx, `SELECT f.book_id, f.path, b.source_key FROM book_file f
			JOIN book b ON b.id = f.book_id WHERE f.hash = ? AND b.source_id = ? AND f.part = 0`, f.hash, w.sourceID)
		if err != nil {
			return 0
		}
		type cand struct {
			id        int64
			path, key string
		}
		var cands []cand
		for rows.Next() {
			var c cand
			rows.Scan(&c.id, &c.path, &c.key)
			cands = append(cands, c)
		}
		rows.Close()
		for _, c := range cands {
			if w.seenBooks[c.id] || c.key == g.key {
				continue
			}
			if _, err := os.Stat(filepath.Join(w.root, filepath.FromSlash(c.path))); err == nil {
				continue // the original is still there: this is a copy, not a move
			}
			if _, err := w.tx.ExecContext(w.ctx, `UPDATE book SET source_key = ? WHERE id = ?`, g.key, c.id); err != nil {
				return 0
			}
			w.s.Log.Info("relinked moved book", "from", c.key, "to", g.key)
			return c.id
		}
	}
	return 0
}

// updatePart records a changed part file of a combined book and refreshes
// the book's totals.
func (w *writer) updatePart(bookID int64, f *diskFile, m *meta.Metadata) error {
	words := 0
	if m != nil {
		words = m.Words
	}
	if _, err := w.tx.ExecContext(w.ctx, `UPDATE book_file SET size = ?, mtime = ?, hash = ?, words = ? WHERE book_id = ? AND path = ?`,
		f.size, f.mtime, f.hash, words, bookID, f.rel); err != nil {
		return err
	}
	_, err := w.tx.ExecContext(w.ctx, `UPDATE book SET word_count = (SELECT SUM(words) FROM book_file WHERE book_id = ?1),
		file_size = (SELECT SUM(size) FROM book_file WHERE book_id = ?1), missing_at = NULL WHERE id = ?1`, bookID)
	return err
}

// relinkPart follows a combined book's part that was moved or renamed (same
// fingerprint, old path gone): the part keeps its place in the book.
func (w *writer) relinkPart(g group) int64 {
	if len(g.files) != 1 || g.files[0].hash == "" {
		return 0
	}
	f := g.files[0]
	rows, err := w.tx.QueryContext(w.ctx, `SELECT f.id, f.book_id, f.path FROM book_file f JOIN book b ON b.id = f.book_id
		WHERE f.hash = ? AND b.source_id = ? AND f.part > 0`, f.hash, w.sourceID)
	if err != nil {
		return 0
	}
	type cand struct {
		id, book int64
		path     string
	}
	var cands []cand
	for rows.Next() {
		var c cand
		rows.Scan(&c.id, &c.book, &c.path)
		cands = append(cands, c)
	}
	rows.Close()
	for _, c := range cands {
		if _, err := os.Stat(filepath.Join(w.root, filepath.FromSlash(c.path))); err == nil {
			continue // still there: this is a copy
		}
		if _, err := w.tx.ExecContext(w.ctx, `UPDATE book_file SET path = ?, size = ?, mtime = ? WHERE id = ?`,
			f.rel, f.size, f.mtime, c.id); err != nil {
			return 0
		}
		w.s.Log.Info("relinked moved part", "from", c.path, "to", f.rel)
		return c.book
	}
	return 0
}

// finish removes rows for files that disappeared and soft-deletes books with
// nothing left on disk, in batches.
func (w *writer) finish() error {
	ctx := w.ctx
	var goneFiles []string
	for p := range w.snap.files {
		if !w.seenFiles[p] {
			goneFiles = append(goneFiles, p)
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for start := 0; start < len(goneFiles); start += batchSize {
		end := min(start+batchSize, len(goneFiles))
		if err := w.begin(); err != nil {
			return err
		}
		for _, p := range goneFiles[start:end] {
			w.tx.ExecContext(ctx, `DELETE FROM book_file WHERE path = ? AND book_id IN (SELECT id FROM book WHERE source_id = ?)`, p, w.sourceID)
		}
		if err := w.commit(); err != nil {
			return err
		}
	}

	// Books not seen this scan are missing. Books seen again are restored.
	ids := make([]int64, 0, len(w.snap.books))
	for _, id := range w.snap.books {
		ids = append(ids, id)
	}
	for start := 0; start < len(ids); start += batchSize {
		end := min(start+batchSize, len(ids))
		if err := w.begin(); err != nil {
			return err
		}
		for _, id := range ids[start:end] {
			if w.seenBooks[id] {
				w.tx.ExecContext(ctx, `UPDATE book SET missing_at = NULL WHERE id = ? AND missing_at IS NOT NULL`, id)
				continue
			}
			// Files still on disk that another book now holds (comics regrouped
			// as chapters or books, say) are let go, so each file has one book.
			if paths, err := w.bookPaths(id); err == nil {
				for _, p := range paths {
					if w.seenFiles[p] {
						w.tx.ExecContext(ctx, `DELETE FROM book_file WHERE book_id = ? AND path = ?`, id, p)
					}
				}
			}
			res, err := w.tx.ExecContext(ctx, `UPDATE book SET missing_at = ? WHERE id = ? AND missing_at IS NULL`, now, id)
			if err == nil {
				if n, _ := res.RowsAffected(); n > 0 {
					w.s.update(func(st *Status) { st.Missing++ })
				}
			}
		}
		if err := w.commit(); err != nil {
			return err
		}
	}
	_, err := w.s.Store.DB.ExecContext(ctx, `UPDATE library_source SET last_scan_at = ? WHERE id = ?`, now, w.sourceID)
	return err
}

func (w *writer) bookPaths(id int64) ([]string, error) {
	rows, err := w.tx.QueryContext(w.ctx, `SELECT path FROM book_file WHERE book_id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func indexBook(ctx context.Context, st *store.Store, tx *sql.Tx, sourceID int64, g group, bookID int64, m *meta.Metadata) (int64, error) {
	if m == nil {
		m = &meta.Metadata{}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	// Formats of one book: the largest file. Chapters: all of them.
	var fileSize int64
	for _, f := range g.files {
		if g.chapters {
			fileSize += f.size
		} else {
			fileSize = max(fileSize, f.size)
		}
	}
	pages := m.Pages
	var err error
	if bookID == 0 {
		// Title and the rest are filled in by ApplyMeta below.
		err = tx.QueryRowContext(ctx, `INSERT INTO book (source_id, source_key, title, sort_title, updated_at, word_count, file_size, page_count)
			VALUES (?,?,'','',?,?,?,?) RETURNING id`, sourceID, g.key, now, m.Words, fileSize, pages).Scan(&bookID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE book SET word_count=?, file_size=?, page_count=?, missing_at=NULL WHERE id=?`, m.Words, fileSize, pages, bookID)
	}
	if err != nil {
		return 0, err
	}

	// Files: upsert each, drop rows for files no longer in the group.
	keep := []any{bookID}
	ph := make([]string, 0, len(g.files))
	var coverFileID sql.NullInt64
	for i, f := range g.files {
		var fid int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO book_file (book_id, format, path, size, mtime, hash, pages)
			VALUES (?,?,?,?,?,?,?) ON CONFLICT(book_id, path) DO UPDATE SET
			format=excluded.format, size=excluded.size, mtime=excluded.mtime, hash=excluded.hash, pages=excluded.pages RETURNING id`,
			bookID, f.format, f.rel, f.size, f.mtime, f.hash, f.pages).Scan(&fid); err != nil {
			return 0, err
		}
		if i == 0 && m.CoverRef != "" {
			coverFileID = sql.NullInt64{Int64: fid, Valid: true}
		}
		keep = append(keep, f.rel)
		ph = append(ph, "?")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM book_file WHERE book_id = ? AND path NOT IN (`+strings.Join(ph, ",")+`)`, keep...); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE book SET cover_file_id = ?, cover_ref = ? WHERE id = ?`,
		coverFileID, m.CoverRef, bookID); err != nil {
		return 0, err
	}

	if err := store.SaveRawMeta(ctx, tx, bookID, m); err != nil {
		return 0, err
	}
	rel := g.files[0].rel
	if store.IsFolderKey(g.key) {
		rel = store.FolderKeyRel(g.key)
	}
	return bookID, st.ApplyMeta(ctx, tx, bookID, m, rel)
}

package store

import (
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// KOReader names a document by one of two digests:
//   - "binary" (the default): MD5 over 1 KiB samples taken at offsets 0,
//     1 KiB, 4 KiB, 16 KiB ... 1 GiB, stopping at the end of the file
//     (util.partialMD5; LuaJIT's lshift(1024, -2) wraps to 0, so the
//     first sample is at the start of the file).
//   - "filename": MD5 of the file's name.

// PartialMD5 computes KOReader's binary document digest.
func PartialMD5(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := md5.New()
	buf := make([]byte, 1024)
	for i := -1; i <= 10; i++ {
		off := int64(0)
		if i >= 0 {
			off = 1024 << (2 * i)
		}
		n, err := f.ReadAt(buf, off)
		if n == 0 {
			if err != nil && !errors.Is(err, io.EOF) {
				return "", err
			}
			break
		}
		h.Write(buf[:n])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func nameMD5(rel string) string {
	sum := md5.Sum([]byte(path.Base(rel)))
	return hex.EncodeToString(sum[:])
}

// FillKoDigests computes KOReader digests for files that don't have one
// for their current size and mtime. It reads ~12 KiB per file, so it runs
// in the background after scans. It returns how many files it did.
func (s *Store) FillKoDigests(ctx context.Context) (int, error) {
	done := 0
	for {
		rows, err := s.R.QueryContext(ctx, `SELECT f.id, f.path, f.size, f.mtime, src.path FROM book_file f
			JOIN book b ON b.id = f.book_id JOIN library_source src ON src.id = b.source_id
			LEFT JOIN kosync_digest d ON d.book_file_id = f.id
			WHERE f.format != 'imgdir' AND b.missing_at IS NULL AND src.enabled = 1
			AND (d.book_file_id IS NULL OR d.size != f.size OR d.mtime != f.mtime)
			LIMIT 200`)
		if err != nil {
			return done, err
		}
		type job struct {
			id, size, mtime int64
			rel, root       string
		}
		var jobs []job
		for rows.Next() {
			var j job
			if err := rows.Scan(&j.id, &j.rel, &j.size, &j.mtime, &j.root); err != nil {
				rows.Close()
				return done, err
			}
			jobs = append(jobs, j)
		}
		rows.Close()
		if len(jobs) == 0 {
			return done, rows.Err()
		}
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return done, err
		}
		for _, j := range jobs {
			sum, err := PartialMD5(filepath.Join(j.root, filepath.FromSlash(j.rel)))
			if err != nil {
				sum = "" // unreadable now; keep the name digest, retry when the file changes
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO kosync_digest (book_file_id, size, mtime, md5, name_md5)
				VALUES (?, ?, ?, ?, ?) ON CONFLICT(book_file_id) DO UPDATE SET size = excluded.size,
				mtime = excluded.mtime, md5 = excluded.md5, name_md5 = excluded.name_md5`,
				j.id, j.size, j.mtime, sum, nameMD5(j.rel)); err != nil {
				tx.Rollback()
				return done, err
			}
		}
		if err := tx.Commit(); err != nil {
			return done, err
		}
		done += len(jobs)
		if ctx.Err() != nil {
			return done, ctx.Err()
		}
	}
}

// KoDocument is the book file a KOReader digest stands for.
type KoDocument struct {
	BookID int64
	FileID int64
	Format string
	Part   int
}

// KoDocument finds the file for a KOReader digest among the books the
// viewer can see, preferring the binary digest over the file name.
func (s *Store) KoDocument(ctx context.Context, digest string) (*KoDocument, error) {
	digest = strings.ToLower(strings.TrimSpace(digest))
	if digest == "" {
		return nil, ErrNotFound
	}
	var d KoDocument
	err := s.R.QueryRowContext(ctx, `SELECT b.id, f.id, f.format, f.part FROM kosync_digest d
		JOIN book_file f ON f.id = d.book_file_id AND f.size = d.size AND f.mtime = d.mtime
		JOIN book b ON b.id = f.book_id
		WHERE (d.md5 = ?1 OR d.name_md5 = ?1) AND b.missing_at IS NULL`+libFilter(ctx, "b.source_id")+`
		ORDER BY d.md5 = ?1 DESC, f.id LIMIT 1`, digest).Scan(&d.BookID, &d.FileID, &d.Format, &d.Part)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &d, err
}

// KoProgress is a position as KOReader sends it.
type KoProgress struct {
	Document   string  `json:"document"`
	Progress   string  `json:"progress"`
	Percentage float64 `json:"percentage"`
	Device     string  `json:"device"`
	DeviceID   string  `json:"device_id"`
	Timestamp  int64   `json:"timestamp"`
}

func (s *Store) SaveKoProgress(ctx context.Context, userID int64, p KoProgress) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kosync_progress (user_id, document, progress, percentage, device, device_id, timestamp)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(user_id, document) DO UPDATE SET progress = excluded.progress,
		percentage = excluded.percentage, device = excluded.device, device_id = excluded.device_id, timestamp = excluded.timestamp`,
		userID, p.Document, p.Progress, p.Percentage, p.Device, p.DeviceID, p.Timestamp)
	return err
}

func (s *Store) GetKoProgress(ctx context.Context, userID int64, document string) (*KoProgress, error) {
	p := KoProgress{Document: document}
	err := s.R.QueryRowContext(ctx, `SELECT progress, percentage, device, device_id, timestamp FROM kosync_progress
		WHERE user_id = ? AND document = ?`, userID, document).Scan(&p.Progress, &p.Percentage, &p.Device, &p.DeviceID, &p.Timestamp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &p, err
}

// BookProgress returns the user's WeRead progress on a book, if any.
func (s *Store) BookProgress(ctx context.Context, userID, bookID int64) (*Progress, error) {
	tx, err := s.R.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	p, err := s.getProgress(ctx, tx, userID, bookID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

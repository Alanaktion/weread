package store

import (
	"context"
	"database/sql"
)

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// ReindexFTS rebuilds the full-text row for one book.
func ReindexFTS(ctx context.Context, db execer, bookID int64) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM book_fts WHERE rowid = ?`, bookID); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT INTO book_fts (rowid, title, subtitle, authors, series, tags, description)
		SELECT b.id, b.title, b.subtitle,
			IFNULL((SELECT group_concat(a.name, ' ') FROM book_author ba JOIN author a ON a.id = ba.author_id WHERE ba.book_id = b.id), ''),
			IFNULL((SELECT name FROM series WHERE id = b.series_id), ''),
			IFNULL((SELECT group_concat(t.name, ' ') FROM book_tag bt JOIN tag t ON t.id = bt.tag_id WHERE bt.book_id = b.id), ''),
			b.description
		FROM book b WHERE b.id = ?`, bookID)
	return err
}

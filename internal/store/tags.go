package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

func cleanTag(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || len(name) > 100 {
		return "", fmt.Errorf("%w: tag must be 1-100 characters", ErrInvalid)
	}
	return name, nil
}

func addUserTag(ctx context.Context, tx *sql.Tx, userID, bookID int64, name string) (Tag, error) {
	t := Tag{Name: name, Origin: "user"}
	if err := tx.QueryRowContext(ctx, `INSERT INTO tag (name, origin) VALUES (?, 'user')
		ON CONFLICT(name, origin) DO UPDATE SET name = name RETURNING id, name`, name).Scan(&t.ID, &t.Name); err != nil {
		return t, err
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO book_tag (book_id, tag_id, user_id) VALUES (?, ?, ?)`, bookID, t.ID, userID)
	return t, err
}

// AddTag gives a book one of the user's own tags (created if new).
func (s *Store) AddTag(ctx context.Context, userID, bookID int64, name string) (*Tag, error) {
	name, err := cleanTag(name)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM book b WHERE b.id = ?`+libFilter(ctx, "b.source_id"), bookID).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	t, err := addUserTag(ctx, tx, userID, bookID, name)
	if err != nil {
		return nil, err
	}
	if err := ReindexFTS(ctx, tx, bookID); err != nil {
		return nil, err
	}
	return &t, tx.Commit()
}

// RemoveTag removes one of the user's tags from a book. Tags that came from
// the book file can't be removed (they'd come back on the next scan).
func (s *Store) RemoveTag(ctx context.Context, userID, bookID, tagID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM book_tag WHERE book_id = ? AND tag_id = ? AND user_id = ?`, bookID, tagID, userID); err != nil {
		return err
	}
	if err := cleanupTags(ctx, tx); err != nil {
		return err
	}
	if err := ReindexFTS(ctx, tx, bookID); err != nil {
		return err
	}
	return tx.Commit()
}

func cleanupTags(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM tag WHERE origin = 'user' AND NOT EXISTS (SELECT 1 FROM book_tag WHERE tag_id = tag.id)`)
	return err
}

// BulkAction applies one change to many books at once.
type BulkAction struct {
	BookIDs []int64 `json:"bookIds"`
	Action  string  `json:"action"` // favorite | unfavorite | addToList | tag | untag | status
	ListID  int64   `json:"listId"`
	Tag     string  `json:"tag"`
	Status  string  `json:"status"`
}

const maxBulk = 5000

func (s *Store) Bulk(ctx context.Context, userID int64, a BulkAction) (int, error) {
	if len(a.BookIDs) == 0 {
		return 0, nil
	}
	if len(a.BookIDs) > maxBulk {
		return 0, fmt.Errorf("%w: at most %d books at once", ErrInvalid, maxBulk)
	}
	switch a.Action {
	case "status":
		if !validStatus[a.Status] {
			return 0, fmt.Errorf("%w: bad status", ErrInvalid)
		}
		n := 0
		for _, id := range a.BookIDs {
			u := ProgressUpdate{Status: &a.Status}
			if a.Status == "unread" {
				zero, empty := 0.0, ""
				u.Percent, u.Locator = &zero, &empty
			}
			if _, err := s.SaveProgress(ctx, userID, id, u); err == nil {
				n++
			}
		}
		return n, nil
	case "addToList":
		n := 0
		for _, id := range a.BookIDs {
			err := s.AddToList(ctx, userID, a.ListID, id)
			if errors.Is(err, errSmart) {
				return 0, err
			}
			if err == ErrNotFound && n == 0 {
				if _, lerr := s.GetList(ctx, userID, a.ListID); lerr != nil {
					return 0, lerr
				}
			} else if err == nil {
				n++
			}
		}
		return n, nil
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n := 0
	var tagName string
	var tagID int64
	switch a.Action {
	case "tag":
		if tagName, err = cleanTag(a.Tag); err != nil {
			return 0, err
		}
	case "untag":
		if err := tx.QueryRowContext(ctx, `SELECT id FROM tag WHERE name = ? AND origin = 'user'`, strings.TrimSpace(a.Tag)).Scan(&tagID); err != nil {
			return 0, nil // nobody has that tag
		}
	case "favorite", "unfavorite":
	default:
		return 0, fmt.Errorf("%w: unknown action %q", ErrInvalid, a.Action)
	}
	for _, id := range a.BookIDs {
		var res sql.Result
		switch a.Action {
		case "favorite":
			res, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO favorite (user_id, book_id, created_at)
				SELECT ?, b.id, ? FROM book b WHERE b.id = ?`+libFilter(ctx, "b.source_id"), userID, now(), id)
		case "unfavorite":
			res, err = tx.ExecContext(ctx, `DELETE FROM favorite WHERE user_id = ? AND book_id = ?`, userID, id)
		case "tag":
			var exists int
			tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM book b WHERE b.id = ?`+libFilter(ctx, "b.source_id"), id).Scan(&exists)
			if exists == 0 {
				continue
			}
			if _, err = addUserTag(ctx, tx, userID, id, tagName); err == nil {
				err = ReindexFTS(ctx, tx, id)
				n++
			}
		case "untag":
			res, err = tx.ExecContext(ctx, `DELETE FROM book_tag WHERE book_id = ? AND tag_id = ? AND user_id = ?`, id, tagID, userID)
			if err == nil {
				err = ReindexFTS(ctx, tx, id)
			}
		}
		if err != nil {
			return 0, err
		}
		if res != nil {
			if k, _ := res.RowsAffected(); k > 0 {
				n++
			}
		}
	}
	if a.Action == "untag" {
		if err := cleanupTags(ctx, tx); err != nil {
			return 0, err
		}
	}
	return n, tx.Commit()
}

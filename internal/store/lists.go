package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type ReadingList struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Count       int     `json:"count"`
	Unread      int     `json:"unread"`          // books in the list not yet finished
	Preview     []int64 `json:"preview"`         // up to 4 books with covers, for mosaics
	Query       string  `json:"query,omitempty"` // smart lists: saved library filters as a URL query string
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   string  `json:"updatedAt"`
}

var ErrInvalid = errors.New("invalid input")

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return "", fmt.Errorf("%w: list name must be 1-200 characters", ErrInvalid)
	}
	return name, nil
}

const listCols = `l.id, l.name, l.description, l.created_at, l.updated_at, l.query,
	(SELECT COUNT(*) FROM reading_list_item li JOIN book b ON b.id = li.book_id
		WHERE li.list_id = l.id AND b.missing_at IS NULL),
	(SELECT COUNT(*) FROM reading_list_item li JOIN book b ON b.id = li.book_id
		LEFT JOIN progress p ON p.book_id = li.book_id AND p.user_id = l.user_id
		WHERE li.list_id = l.id AND b.missing_at IS NULL AND IFNULL(p.status, 'unread') != 'finished'),
	IFNULL((SELECT group_concat(id) FROM (SELECT li.book_id AS id FROM reading_list_item li JOIN book b ON b.id = li.book_id
		WHERE li.list_id = l.id AND b.missing_at IS NULL AND b.cover_ref != '' ORDER BY li.position LIMIT 4)), '')`

// listColsFor counts only books the viewer can see.
func listColsFor(ctx context.Context) string {
	return strings.ReplaceAll(listCols, "b.missing_at IS NULL", "b.missing_at IS NULL"+libFilter(ctx, "b.source_id"))
}

func scanList(sc interface{ Scan(...any) error }) (*ReadingList, error) {
	var l ReadingList
	var preview string
	if err := sc.Scan(&l.ID, &l.Name, &l.Description, &l.CreatedAt, &l.UpdatedAt, &l.Query, &l.Count, &l.Unread, &preview); err != nil {
		return nil, err
	}
	l.Preview = []int64{}
	for _, p := range strings.Split(preview, ",") {
		var id int64
		if _, err := fmt.Sscan(p, &id); err == nil {
			l.Preview = append(l.Preview, id)
		}
	}
	return &l, nil
}

func (s *Store) Lists(ctx context.Context, userID int64) ([]*ReadingList, error) {
	rows, err := s.R.QueryContext(ctx, `SELECT `+listColsFor(ctx)+` FROM reading_list l WHERE l.user_id = ?
		ORDER BY l.updated_at DESC, l.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lists := []*ReadingList{}
	for rows.Next() {
		l, err := scanList(rows)
		if err != nil {
			return nil, err
		}
		lists = append(lists, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for _, l := range lists {
		if l.Query != "" {
			if err := s.fillSmart(ctx, userID, l); err != nil {
				return nil, err
			}
		}
	}
	return lists, nil
}

func (s *Store) GetList(ctx context.Context, userID, id int64) (*ReadingList, error) {
	l, err := scanList(s.R.QueryRowContext(ctx, `SELECT `+listColsFor(ctx)+` FROM reading_list l WHERE l.user_id = ? AND l.id = ?`, userID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err == nil && l.Query != "" {
		err = s.fillSmart(ctx, userID, l)
	}
	return l, err
}

// CreateList makes a reading list, or a smart list when query (saved
// library filters) is not empty.
func (s *Store) CreateList(ctx context.Context, userID int64, name, description, query string) (*ReadingList, error) {
	name, err := cleanName(name)
	if err != nil {
		return nil, err
	}
	if query != "" {
		if query, err = cleanSmartQuery(query); err != nil {
			return nil, err
		}
	}
	t := now()
	var id int64
	if err := s.DB.QueryRowContext(ctx, `INSERT INTO reading_list (user_id, name, description, query, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?) RETURNING id`, userID, name, strings.TrimSpace(description), query, t, t).Scan(&id); err != nil {
		return nil, err
	}
	return s.GetList(ctx, userID, id)
}

func (s *Store) UpdateList(ctx context.Context, userID, id int64, name, description, query *string) (*ReadingList, error) {
	sets, args := []string{"updated_at = ?"}, []any{now()}
	if query != nil {
		// Only smart lists take a query; a plain list stays plain.
		q, err := cleanSmartQuery(*query)
		if err != nil {
			return nil, err
		}
		sets, args = append(sets, "query = CASE WHEN query != '' THEN ? ELSE query END"), append(args, q)
	}
	if name != nil {
		n, err := cleanName(*name)
		if err != nil {
			return nil, err
		}
		sets, args = append(sets, "name = ?"), append(args, n)
	}
	if description != nil {
		sets, args = append(sets, "description = ?"), append(args, strings.TrimSpace(*description))
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE reading_list SET `+strings.Join(sets, ", ")+` WHERE id = ? AND user_id = ?`,
		append(args, id, userID)...)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return s.GetList(ctx, userID, id)
}

func (s *Store) DeleteList(ctx context.Context, userID, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM reading_list WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

var errSmart = fmt.Errorf("%w: smart lists fill themselves from their filters", ErrInvalid)

// ownsList checks the list exists for the user and holds books by hand
// (smart lists can't be added to or reordered).
func ownsList(ctx context.Context, tx *sql.Tx, userID, listID int64) error {
	var query string
	err := tx.QueryRowContext(ctx, `SELECT query FROM reading_list WHERE id = ? AND user_id = ?`, listID, userID).Scan(&query)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if query != "" {
		return errSmart
	}
	return nil
}

// AddToList appends a book to the end of a list (no-op if already there).
func (s *Store) AddToList(ctx context.Context, userID, listID, bookID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := ownsList(ctx, tx, userID, listID); err != nil {
		return err
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM book b WHERE b.id = ?`+libFilter(ctx, "b.source_id"), bookID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO reading_list_item (list_id, book_id, position)
		VALUES (?, ?, IFNULL((SELECT MAX(position) + 1 FROM reading_list_item WHERE list_id = ?), 0))`,
		listID, bookID, listID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE reading_list SET updated_at = ? WHERE id = ?`, now(), listID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RemoveFromList(ctx context.Context, userID, listID, bookID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := ownsList(ctx, tx, userID, listID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM reading_list_item WHERE list_id = ? AND book_id = ?`, listID, bookID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE reading_list SET updated_at = ? WHERE id = ?`, now(), listID); err != nil {
		return err
	}
	return tx.Commit()
}

// MoveInList moves a book to a 0-based position, shifting the others.
func (s *Store) MoveInList(ctx context.Context, userID, listID, bookID int64, to int) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := ownsList(ctx, tx, userID, listID); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT book_id FROM reading_list_item WHERE list_id = ? ORDER BY position, book_id`, listID)
	if err != nil {
		return err
	}
	var ids []int64
	from := -1
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		if id == bookID {
			from = len(ids)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if from < 0 {
		return ErrNotFound
	}
	to = max(0, min(to, len(ids)-1))
	ids = append(ids[:from], ids[from+1:]...)
	ids = append(ids[:to], append([]int64{bookID}, ids[to:]...)...)
	// Renumber densely. Lists are hand-curated, so this stays small.
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE reading_list_item SET position = ? WHERE list_id = ? AND book_id = ?`, i, listID, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE reading_list SET updated_at = ? WHERE id = ?`, now(), listID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SetFavorite(ctx context.Context, userID, bookID int64, on bool) error {
	if !on {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM favorite WHERE user_id = ? AND book_id = ?`, userID, bookID)
		return err
	}
	res, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO favorite (user_id, book_id, created_at)
		SELECT ?, b.id, ? FROM book b WHERE b.id = ?`+libFilter(ctx, "b.source_id"), userID, now(), bookID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM book b WHERE b.id = ?`+libFilter(ctx, "b.source_id"), bookID).Scan(&exists)
		if exists == 0 {
			return ErrNotFound
		}
	}
	return nil
}

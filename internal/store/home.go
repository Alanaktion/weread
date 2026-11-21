package store

import (
	"context"
	"fmt"
)

// UpNext is a suggested next read and why it was suggested.
type UpNext struct {
	Book   *Book  `json:"book"`
	Reason string `json:"reason"`
	Href   string `json:"href,omitempty"` // where the reason links to
}

// Home holds the shelves for the home page. Each shelf is a small, indexed
// query, so the page is cheap regardless of library size.
type Home struct {
	Continue   []*Book  `json:"continue"`
	UpNext     []UpNext `json:"upNext"`
	Recent     []*Book  `json:"recent"`
	Favorites  []*Book  `json:"favorites"`  // favorites not yet finished
	Rediscover []*Book  `json:"rediscover"` // random unread books, reshuffled daily
}

func (s *Store) queryIDs(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := s.R.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, fmt.Sprint(id))
	}
	return ids, rows.Err()
}

func (s *Store) Home(ctx context.Context, userID int64) (*Home, error) {
	h := &Home{}
	var err error
	if h.Continue, _, err = s.ListBooks(ctx, userID, ListParams{Status: "reading", Sort: "recent", Limit: 12}); err != nil {
		return nil, err
	}
	if h.Recent, _, err = s.ListBooks(ctx, userID, ListParams{Sort: "added", Limit: 18}); err != nil {
		return nil, err
	}
	favIDs, err := s.queryIDs(ctx, `SELECT b.id FROM favorite f JOIN book b ON b.id = f.book_id
		LEFT JOIN progress p ON p.book_id = b.id AND p.user_id = f.user_id
		WHERE f.user_id = ? AND b.missing_at IS NULL AND IFNULL(p.status, 'unread') NOT IN ('finished', 'abandoned')
		ORDER BY f.created_at DESC LIMIT 18`, userID)
	if err != nil {
		return nil, err
	}
	if h.Favorites, err = s.booksByID(ctx, userID, favIDs); err != nil {
		return nil, err
	}
	if h.UpNext, err = s.upNext(ctx, userID, h.Continue); err != nil {
		return nil, err
	}
	shown := map[int64]bool{}
	for _, b := range h.Recent {
		shown[b.ID] = true
	}
	for _, b := range h.Favorites {
		shown[b.ID] = true
	}
	for _, u := range h.UpNext {
		shown[u.Book.ID] = true
	}
	if h.Rediscover, err = s.rediscover(ctx, userID, shown, 12); err != nil {
		return nil, err
	}
	return h, nil
}

// upNext suggests the next unread book in series you've been reading and
// the next unread book in your recently used reading lists.
func (s *Store) upNext(ctx context.Context, userID int64, exclude []*Book) ([]UpNext, error) {
	type cand struct {
		id           int64
		reason, href string
	}
	var cands []cand

	// Series: after the highest-numbered book you've finished or started.
	rows, err := s.R.QueryContext(ctx, `WITH touched AS (
			SELECT b.series_id AS sid, MAX(IFNULL(b.series_index, 0)) AS maxidx, MAX(p.updated_at) AS t
			FROM progress p JOIN book b ON b.id = p.book_id
			WHERE p.user_id = ?1 AND p.status IN ('finished', 'reading') AND b.series_id IS NOT NULL
			GROUP BY b.series_id ORDER BY t DESC LIMIT 12)
		SELECT (SELECT b2.id FROM book b2 LEFT JOIN progress p2 ON p2.book_id = b2.id AND p2.user_id = ?1
				WHERE b2.series_id = touched.sid AND b2.missing_at IS NULL
				AND IFNULL(b2.series_index, 0) > touched.maxidx AND IFNULL(p2.status, 'unread') = 'unread'
				ORDER BY b2.series_index, b2.sort_title LIMIT 1),
			s.id, s.name, touched.t
		FROM touched JOIN series s ON s.id = touched.sid ORDER BY touched.t DESC`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id *int64
		var sid int64
		var name, t string
		if err := rows.Scan(&id, &sid, &name, &t); err != nil {
			rows.Close()
			return nil, err
		}
		if id != nil {
			cands = append(cands, cand{*id, "Next in " + name, fmt.Sprintf("/series/%d", sid)})
		}
	}
	rows.Close()

	// Lists: the first unread book of each recently changed list.
	rows, err = s.R.QueryContext(ctx, `SELECT
			(SELECT li.book_id FROM reading_list_item li JOIN book b ON b.id = li.book_id
				LEFT JOIN progress p ON p.book_id = li.book_id AND p.user_id = ?1
				WHERE li.list_id = l.id AND b.missing_at IS NULL AND IFNULL(p.status, 'unread') = 'unread'
				ORDER BY li.position LIMIT 1),
			l.id, l.name
		FROM reading_list l WHERE l.user_id = ?1 ORDER BY l.updated_at DESC LIMIT 8`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id *int64
		var lid int64
		var name string
		if err := rows.Scan(&id, &lid, &name); err != nil {
			rows.Close()
			return nil, err
		}
		if id != nil {
			cands = append(cands, cand{*id, "Next in " + name, fmt.Sprintf("/lists/%d", lid)})
		}
	}
	rows.Close()

	seen := map[int64]bool{}
	for _, b := range exclude {
		seen[b.ID] = true
	}
	var ids []string
	byID := map[int64]cand{}
	for _, c := range cands {
		if seen[c.id] {
			continue
		}
		seen[c.id] = true
		byID[c.id] = c
		ids = append(ids, fmt.Sprint(c.id))
	}
	books, err := s.booksByID(ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	out := []UpNext{}
	for _, b := range books {
		c := byID[b.ID]
		out = append(out, UpNext{Book: b, Reason: c.reason, Href: c.href})
	}
	return out, nil
}

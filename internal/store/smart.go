package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ParseListParams reads library filters from URL query values, the same
// format the web app keeps in its address bar and smart lists store.
func ParseListParams(q url.Values) ListParams {
	num := func(k string) int64 {
		n, _ := strconv.ParseInt(q.Get(k), 10, 64)
		return n
	}
	return ListParams{
		Query:    q.Get("q"),
		AuthorID: num("author"),
		SeriesID: num("series"),
		TagIDs:   ids(q.Get("tag")),
		Words:    q.Get("words"),
		Missing:  splitList(q.Get("missing")),
		Folder:   q.Get("folder"),
		Library:  num("library"),
		Size:     q.Get("size"),
		ListID:   num("list"),
		Favorite: q.Get("favorite") == "1",
		Status:   q.Get("status"),
		Format:   q.Get("format"),
		Language: q.Get("lang"),
		Sort:     q.Get("sort"),
		Limit:    int(num("limit")),
		Offset:   int(num("offset")),
		// Counting is skipped on later pages; clients ask for it with total=1.
		WithTotal: q.Get("total") == "1",
	}
}

// ids parses a comma-separated list of ids, e.g. "3,17".
func ids(s string) []int64 {
	var out []int64
	for _, part := range strings.Split(s, ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	return out
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// smartKeys are the filters a smart list may save.
var smartKeys = []string{"q", "author", "series", "tag", "favorite", "status", "format", "lang", "words", "size", "missing", "folder", "sort", "label"}

// cleanSmartQuery keeps only the saved-filter keys of a query string and
// rejects one that filters nothing.
func cleanSmartQuery(raw string) (string, error) {
	v, err := url.ParseQuery(raw)
	if err != nil {
		return "", fmt.Errorf("%w: bad smart list query", ErrInvalid)
	}
	out := url.Values{}
	for _, k := range smartKeys {
		if x := v.Get(k); x != "" {
			out.Set(k, x)
		}
	}
	only := url.Values{}
	for k, x := range out {
		if k != "sort" && k != "label" {
			only[k] = x
		}
	}
	if len(only) == 0 {
		return "", fmt.Errorf("%w: a smart list needs at least one filter", ErrInvalid)
	}
	return out.Encode(), nil
}

// expandSmart replaces a smart-list filter (ListID of a list with a saved
// query) with that query. The caller's sort wins over the saved one unless
// it is the default "list" order. Plain lists are left alone.
func (s *Store) expandSmart(ctx context.Context, userID int64, p *ListParams) error {
	if p.ListID <= 0 {
		return nil
	}
	var raw string
	err := s.R.QueryRowContext(ctx, `SELECT query FROM reading_list WHERE id = ? AND user_id = ?`, p.ListID, userID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // no rows match, as for any unknown list
	}
	if err != nil || raw == "" {
		return err
	}
	v, _ := url.ParseQuery(raw)
	saved := ParseListParams(v)
	if p.Sort != "" && p.Sort != "list" {
		saved.Sort = p.Sort
	}
	if p.Status != "" {
		saved.Status = p.Status
	}
	if p.Query != "" {
		saved.Query = saved.Query + " " + p.Query
	}
	// Filters picked on top of the saved ones narrow the list further.
	saved.TagIDs = append(saved.TagIDs, p.TagIDs...)
	saved.Missing = append(saved.Missing, p.Missing...)
	if p.Folder != "" {
		saved.Folder = p.Folder
	}
	if p.Library != 0 {
		saved.Library = p.Library
	}
	for _, f := range []struct{ from, to *string }{{&p.Words, &saved.Words}, {&p.Size, &saved.Size},
		{&p.Format, &saved.Format}, {&p.Language, &saved.Language}} {
		if *f.from != "" {
			*f.to = *f.from
		}
	}
	saved.Limit, saved.Offset, saved.WithTotal = p.Limit, p.Offset, p.WithTotal
	*p = saved
	return nil
}

// fillSmart computes a smart list's count, finished count and cover
// preview from its query.
func (s *Store) fillSmart(ctx context.Context, userID int64, l *ReadingList) error {
	v, _ := url.ParseQuery(l.Query)
	p := ParseListParams(v)
	p.Limit, p.WithTotal = 24, true
	books, total, err := s.ListBooks(ctx, userID, p)
	if err != nil {
		return err
	}
	l.Count = total
	l.Preview = []int64{}
	for _, b := range books {
		if b.HasCover && len(l.Preview) < 4 {
			l.Preview = append(l.Preview, b.ID)
		}
	}
	finished := 0
	switch p.Status {
	case "finished":
		finished = total
	case "":
		p.Status, p.Limit = "finished", 1
		if _, finished, err = s.ListBooks(ctx, userID, p); err != nil {
			return err
		}
	}
	l.Unread = total - finished
	return nil
}

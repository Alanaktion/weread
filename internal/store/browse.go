package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Facet is one entry in a browse index (an author, a series, a tag...).
type Facet struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	SortName    string `json:"sortName,omitempty"`
	Count       int    `json:"count"`
	CoverBookID *int64 `json:"coverBookId,omitempty"` // a book with a cover, for thumbnails
	Detail      string `json:"detail,omitempty"`      // e.g. a series' author
}

type FacetParams struct {
	Query  string
	Letter string // "A".."Z", or "#" for anything else
	Sort   string // name (default) | count
	Limit  int
	Offset int
}

type facetKind struct {
	table     string // author | series | tag
	sortCol   string // defaults to x.sort_name
	bookMatch string // SQL matching books of entity x.id, aliased b
	detail    string // optional extra column
}

var (
	authorFacet = facetKind{
		table:     "author",
		bookMatch: "b.id IN (SELECT book_id FROM book_author WHERE author_id = x.id)",
	}
	tagFacet = facetKind{
		table:     "tag",
		sortCol:   "x.name",
		bookMatch: "b.id IN (SELECT bt.book_id FROM book_tag bt WHERE bt.tag_id = x.id%s)",
		detail:    "CASE x.origin WHEN 'user' THEN 'Your tag' ELSE '' END",
	}
	seriesFacet = facetKind{
		table:     "series",
		bookMatch: "b.series_id = x.id",
		detail: `IFNULL((SELECT a.name FROM book b2 JOIN book_author ba ON ba.book_id = b2.id JOIN author a ON a.id = ba.author_id
			WHERE b2.series_id = x.id AND b2.missing_at IS NULL ORDER BY b2.series_index, ba.position LIMIT 1), '')`,
	}
)

// visible matches the entity's books that the viewer can see: present,
// in their libraries, and for tags only their own tags or the books'.
func (k facetKind) visible(ctx context.Context) string {
	m := k.bookMatch
	if strings.Contains(m, "%s") {
		m = fmt.Sprintf(m, tagFilter(ctx, "bt"))
	}
	return m + " AND b.missing_at IS NULL" + libFilter(ctx, "b.source_id")
}

// listFacets walks the entity's sort index and counts books per entry with
// a correlated subquery, so a page costs O(page size) even on huge libraries.
// Sorting by count needs every entry counted, which is slower but still a
// single indexed pass.
func (s *Store) listFacets(ctx context.Context, k facetKind, p FacetParams) ([]Facet, int, error) {
	vis := k.visible(ctx)
	count := `(SELECT COUNT(*) FROM book b WHERE ` + vis + `)`
	cover := `(SELECT b.id FROM book b WHERE ` + vis + ` AND b.cover_ref != '' LIMIT 1)`
	detail := "''"
	if k.detail != "" {
		detail = k.detail
	}
	sc := "x.sort_name"
	if k.sortCol != "" {
		sc = k.sortCol
	}
	where := []string{`EXISTS (SELECT 1 FROM book b WHERE ` + vis + `)`}
	var args []any
	if q := strings.TrimSpace(p.Query); q != "" {
		where = append(where, "x.name LIKE ? ESCAPE '\\'")
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)+"%")
	}
	if l := strings.ToUpper(p.Letter); len(l) == 1 && l >= "A" && l <= "Z" {
		where = append(where, sc+" >= ? COLLATE NOCASE AND "+sc+" < ? COLLATE NOCASE")
		args = append(args, l, string(rune(l[0]+1)))
	} else if l == "#" {
		where = append(where, "NOT (upper(substr("+sc+", 1, 1)) BETWEEN 'A' AND 'Z')")
	}
	w := strings.Join(where, " AND ")
	var total int
	if err := s.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+k.table+` x WHERE `+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := sc + " COLLATE NOCASE, x.id"
	if p.Sort == "count" {
		order = "c DESC, " + sc + " COLLATE NOCASE"
	}
	if p.Limit <= 0 || p.Limit > 500 {
		p.Limit = 200
	}
	rows, err := s.R.QueryContext(ctx, fmt.Sprintf(`SELECT x.id, x.name, %s, %s AS c, %s, %s FROM %s x
		WHERE %s ORDER BY %s LIMIT %d OFFSET %d`, sc, count, cover, detail, k.table, w, order, p.Limit, max(p.Offset, 0)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Facet{}
	for rows.Next() {
		var f Facet
		var cov sql.NullInt64
		if err := rows.Scan(&f.ID, &f.Name, &f.SortName, &f.Count, &cov, &f.Detail); err != nil {
			return nil, 0, err
		}
		if cov.Valid {
			f.CoverBookID = &cov.Int64
		}
		out = append(out, f)
	}
	return out, total, rows.Err()
}

func (s *Store) Authors(ctx context.Context, p FacetParams) ([]Facet, int, error) {
	return s.listFacets(ctx, authorFacet, p)
}

func (s *Store) SeriesList(ctx context.Context, p FacetParams) ([]Facet, int, error) {
	return s.listFacets(ctx, seriesFacet, p)
}

func (s *Store) getFacet(ctx context.Context, k facetKind, id int64) (*Facet, error) {
	var f Facet
	var cov sql.NullInt64
	detail := "''"
	if k.detail != "" {
		detail = k.detail
	}
	sc := "x.sort_name"
	if k.sortCol != "" {
		sc = k.sortCol
	}
	vis := k.visible(ctx)
	err := s.R.QueryRowContext(ctx, `SELECT x.id, x.name, `+sc+`,
		(SELECT COUNT(*) FROM book b WHERE `+vis+`),
		(SELECT b.id FROM book b WHERE `+vis+` AND b.cover_ref != '' LIMIT 1), `+detail+`
		FROM `+k.table+` x WHERE x.id = ?`, id).Scan(&f.ID, &f.Name, &f.SortName, &f.Count, &cov, &f.Detail)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err == nil && f.Count == 0 && ViewerFrom(ctx) != nil {
		// Nothing of it in the viewer's libraries (or someone else's tag).
		return nil, ErrNotFound
	}
	if cov.Valid {
		f.CoverBookID = &cov.Int64
	}
	return &f, err
}

func (s *Store) Author(ctx context.Context, id int64) (*Facet, error) {
	return s.getFacet(ctx, authorFacet, id)
}

func (s *Store) Series(ctx context.Context, id int64) (*Facet, error) {
	return s.getFacet(ctx, seriesFacet, id)
}

func (s *Store) Tags(ctx context.Context, p FacetParams) ([]Facet, int, error) {
	return s.listFacets(ctx, tagFacet, p)
}

func (s *Store) Tag(ctx context.Context, id int64) (*Facet, error) {
	return s.getFacet(ctx, tagFacet, id)
}

// Suggestions power the search box dropdown.
type Suggestions struct {
	Books   []*Book `json:"books"`
	Authors []Facet `json:"authors"`
	Series  []Facet `json:"series"`
	Tags    []Facet `json:"tags"`
}

func (s *Store) Suggest(ctx context.Context, userID int64, q string) (*Suggestions, error) {
	out := &Suggestions{Books: []*Book{}, Authors: []Facet{}, Series: []Facet{}, Tags: []Facet{}}
	text := parseQuery(q).text
	if strings.TrimSpace(text) == "" {
		return out, nil
	}
	var err error
	if out.Books, _, err = s.ListBooks(ctx, userID, ListParams{Query: q, Sort: "relevance", Limit: 6}); err != nil {
		return nil, err
	}
	if out.Authors, _, err = s.listFacets(ctx, authorFacet, FacetParams{Query: text, Sort: "count", Limit: 4}); err != nil {
		return nil, err
	}
	if out.Series, _, err = s.listFacets(ctx, seriesFacet, FacetParams{Query: text, Sort: "count", Limit: 4}); err != nil {
		return nil, err
	}
	if out.Tags, _, err = s.listFacets(ctx, tagFacet, FacetParams{Query: text, Sort: "count", Limit: 4}); err != nil {
		return nil, err
	}
	return out, nil
}

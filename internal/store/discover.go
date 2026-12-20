package store

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Jump is one entry of the library's A-Z jump bar: how many books in the
// current view sort before Letter, and how many start with it.
type Jump struct {
	Letter string `json:"letter"`
	Offset int    `json:"offset"`
	Count  int    `json:"count"`
}

// JumpLetters returns offsets for "#" and A-Z in the given view, for the
// title and author sorts. Counts use the same collation as the sort, so the
// offsets line up exactly with ListBooks' paging.
func (s *Store) JumpLetters(ctx context.Context, userID int64, p ListParams) ([]Jump, error) {
	if err := s.expandSmart(ctx, userID, &p); err != nil {
		return nil, err
	}
	var key, nonEmpty string
	switch p.Sort {
	case "", "title":
		key, nonEmpty = "b.sort_title", ""
	case "author":
		// Books without an author sort after everyone else, so they never
		// count toward a letter. The term matches book_by_author's first column.
		key, nonEmpty = "b.author_sort", " AND (b.author_sort = '') = 0"
	default:
		return nil, fmt.Errorf("%w: jump bar needs the title or author sort", ErrInvalid)
	}
	f := buildFilter(ctx, userID, &p)
	// NOCASE folds ASCII to lower case, so the bounds are lower-case;
	// '{' follows 'z'.
	bounds := []string{"", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m",
		"n", "o", "p", "q", "r", "s", "t", "u", "v", "w", "x", "y", "z", "{"}
	counts := make([]int, 27)
	cond := func(i int) string {
		c := fmt.Sprintf("%s COLLATE NOCASE < '%s'", key, bounds[i+1])
		if i > 0 {
			c += fmt.Sprintf(" AND %s COLLATE NOCASE >= '%s'", key, bounds[i])
		}
		return c
	}
	if p.Query == "" && len(p.TagIDs) == 0 && p.Words == "" && p.Size == "" && len(p.Missing) == 0 && p.Folder == "" && p.Library == 0 && p.AuthorID == 0 && p.SeriesID == 0 && p.ListID == 0 && !p.Favorite {
		// Broad view: one range count per letter. Each is a range scan of
		// the sort index, so together they read the view once.
		parts := make([]string, 0, 27)
		var args []any
		for i := 0; i < 27; i++ {
			parts = append(parts, fmt.Sprintf("SELECT %d, COUNT(*) FROM %s WHERE %s%s AND %s", i, f.from, f.where, nonEmpty, cond(i)))
			args = append(args, f.args...)
		}
		rows, err := s.R.QueryContext(ctx, strings.Join(parts, " UNION ALL "), args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var i, n int
			if err := rows.Scan(&i, &n); err != nil {
				return nil, err
			}
			counts[i] = n
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		// Filtered view (search, tags, length...): one pass over the
		// matching rows, bucketed by first letter. lower() and NOCASE both
		// fold ASCII only, so buckets match the sort's letter ranges.
		first := "lower(substr(" + key + ", 1, 1))"
		q := fmt.Sprintf(`SELECT CASE WHEN %[1]s < 'a' THEN 0 ELSE unicode(%[1]s) - 96 END AS l, COUNT(*)
			FROM %[2]s WHERE %[3]s%[4]s AND (%[1]s < 'a' OR %[1]s <= 'z') GROUP BY l`, first, f.from, f.where, nonEmpty)
		rows, err := s.R.QueryContext(ctx, q, f.args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var i, n int
			if err := rows.Scan(&i, &n); err != nil {
				return nil, err
			}
			if i >= 0 && i < 27 {
				counts[i] = n
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	before := make([]int, 28)
	for i, n := range counts {
		before[i+1] = before[i] + n
	}
	out := []Jump{{Letter: "#", Offset: 0, Count: counts[0]}}
	for i := 1; i < 27; i++ {
		out = append(out, Jump{Letter: string(rune('A' + i - 1)), Offset: before[i], Count: counts[i]})
	}
	return out, nil
}

// Similar ranks other books by how much they have in common with one book:
// shared tags (rarer tags count more) and overlapping description keywords.
// Books by the same authors or in the same series are left out, since the
// book page already shows those. Computed on demand from indexes.
func (s *Store) Similar(ctx context.Context, userID, bookID int64, limit int) ([]*Book, error) {
	var desc string
	var seriesID *int64
	err := s.R.QueryRowContext(ctx, `SELECT description, series_id FROM book WHERE id = ?`, bookID).Scan(&desc, &seriesID)
	if err != nil {
		return nil, ErrNotFound
	}
	var n float64
	if err := s.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM book WHERE missing_at IS NULL`).Scan(&n); err != nil {
		return nil, err
	}
	scores := map[int64]float64{}

	// Shared tags, weighted by inverse frequency. Tags on a large share of
	// the library ("Fiction") say little and are skipped as candidates.
	rows, err := s.R.QueryContext(ctx, `SELECT t.tag_id, (SELECT COUNT(*) FROM book_tag x WHERE x.tag_id = t.tag_id)
		FROM (SELECT DISTINCT bt.tag_id FROM book_tag bt WHERE bt.book_id = ?`+tagFilter(ctx, "bt")+`) t`, bookID)
	if err != nil {
		return nil, err
	}
	weights := map[int64]float64{}
	for rows.Next() {
		var tid int64
		var df float64
		if err := rows.Scan(&tid, &df); err != nil {
			rows.Close()
			return nil, err
		}
		if df > 1 && df <= max(5000, n/5) {
			weights[tid] = math.Log(1 + n/df)
		}
	}
	rows.Close()
	for tid, w := range weights {
		ids, err := s.queryInt64s(ctx, `SELECT DISTINCT bt.book_id FROM book_tag bt WHERE bt.tag_id = ? AND bt.book_id <> ?`+tagFilter(ctx, "bt"), tid, bookID)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			scores[id] += w
		}
	}

	// Description keywords: the description's rarest words (by how many
	// descriptions contain them), as an OR query, best matches first.
	// Common words are skipped, which also keeps the match set small.
	if words, err := s.rareWords(ctx, desc, n); err != nil {
		return nil, err
	} else if len(words) > 0 {
		q := "description : (" + strings.Join(words, " OR ") + ")"
		ids, err := s.queryInt64s(ctx, `SELECT rowid FROM book_fts WHERE book_fts MATCH ? AND rowid <> ?
			ORDER BY bm25(book_fts) LIMIT 40`, q, bookID)
		if err != nil {
			return nil, err
		}
		for i, id := range ids {
			scores[id] += 2.5 * (1 - float64(i)/40)
		}
	}
	if len(scores) == 0 {
		return []*Book{}, nil
	}

	// Drop same author/series and missing books; favor unread ones.
	exclude, err := s.queryInt64s(ctx, `SELECT book_id FROM book_author WHERE author_id IN
		(SELECT author_id FROM book_author WHERE book_id = ?1)
		UNION SELECT id FROM book WHERE series_id = ?2`, bookID, seriesID)
	if err != nil {
		return nil, err
	}
	for _, id := range exclude {
		delete(scores, id)
	}
	type scored struct {
		id    int64
		score float64
	}
	ranked := make([]scored, 0, len(scores))
	for id, sc := range scores {
		ranked = append(ranked, scored{id, sc})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		// Ties are common (one shared tag); break them in a stable order
		// that differs per book, rather than always favoring the oldest ids.
		return mix(ranked[i].id, bookID) < mix(ranked[j].id, bookID)
	})
	// Take a few extra so missing or finished books can be filtered out.
	ids := make([]string, 0, limit*2)
	for _, r := range ranked {
		if len(ids) == limit*2 {
			break
		}
		ids = append(ids, fmt.Sprint(r.id))
	}
	books, err := s.booksByID(ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*Book, 0, limit)
	var finished []*Book
	for _, b := range books {
		switch {
		case b.Missing:
		case b.Progress != nil && b.Progress.Status == "finished":
			finished = append(finished, b)
		default:
			out = append(out, b)
		}
	}
	out = append(out, finished...)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func mix(id, seed int64) uint64 {
	x := uint64(id)*0x9E3779B97F4A7C15 ^ uint64(seed)
	x ^= x >> 31
	return x * 0xBF58476D1CE4E5B9
}

func (s *Store) queryInt64s(ctx context.Context, q string, args ...any) ([]int64, error) {
	rows, err := s.R.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`about above after again against among another around because before being
		below between both could during each every first from further having himself herself itself there these
		their theirs them themselves they this those through under until very what when where which while whom
		whose would should other others shall since still story stories such than that then thing things
		within without world years novel book books author edition volume chapter chapters great little
		where every never always become becomes began begins found finds makes made into upon only also
		just like more most much many must over some your yours ours were will with have here been`) {
		stopwords[w] = true
	}
}

// candidateWords returns distinct, longer, non-stopword words from text.
func candidateWords(text string) []string {
	seen := map[string]bool{}
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(w)) < 5 || stopwords[w] || seen[w] {
			continue
		}
		seen[w] = true
		words = append(words, w)
		if len(words) == 200 {
			break
		}
	}
	return words
}

// rareWords picks up to 10 of a description's words that appear in at
// least one other description but in no more than 2% of the library,
// rarest first, quoted for an FTS query.
func (s *Store) rareWords(ctx context.Context, desc string, libSize float64) ([]string, error) {
	words := candidateWords(desc)
	if len(words) == 0 {
		return nil, nil
	}
	args := make([]any, len(words))
	for i, w := range words {
		args[i] = w
	}
	rows, err := s.R.QueryContext(ctx, `SELECT term, doc FROM book_fts_vocab
		WHERE col = 'description' AND term IN (?`+strings.Repeat(",?", len(words)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type wf struct {
		w  string
		df int
	}
	var found []wf
	limit := int(max(20, libSize*0.02))
	for rows.Next() {
		var x wf
		if err := rows.Scan(&x.w, &x.df); err != nil {
			return nil, err
		}
		if x.df > 1 && x.df <= limit {
			found = append(found, x)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(found, func(i, j int) bool {
		return found[i].df < found[j].df || found[i].df == found[j].df && found[i].w < found[j].w
	})
	out := make([]string, 0, 10)
	for _, x := range found {
		if len(out) == 10 {
			break
		}
		out = append(out, `"`+x.w+`"`)
	}
	return out, nil
}

// rediscover picks a few random unread books, the same set all day. Random
// rowids are probed into the primary key, so this stays cheap at any size.
func (s *Store) rediscover(ctx context.Context, userID int64, exclude map[int64]bool, n int) ([]*Book, error) {
	var lo, hi int64
	var total int
	if err := s.R.QueryRowContext(ctx, `SELECT IFNULL(MIN(b.id), 0), IFNULL(MAX(b.id), 0), COUNT(*) FROM book b WHERE b.missing_at IS NULL`+libFilter(ctx, "b.source_id")).Scan(&lo, &hi, &total); err != nil {
		return nil, err
	}
	// Small libraries already show most books on the other shelves.
	if total < 40 {
		return []*Book{}, nil
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%d:%s", userID, time.Now().Format("2006-01-02"))
	rng := rand.New(rand.NewPCG(h.Sum64(), 0x5eed))
	seen := map[int64]bool{}
	var ids []string
	for tries := 0; tries < n*6 && len(ids) < n; tries++ {
		probe := lo + rng.Int64N(hi-lo+1)
		var id int64
		err := s.R.QueryRowContext(ctx, `SELECT b.id FROM book b
			LEFT JOIN progress p ON p.book_id = b.id AND p.user_id = ?
			WHERE b.id >= ? AND b.missing_at IS NULL AND IFNULL(p.status, 'unread') = 'unread'`+libFilter(ctx, "b.source_id")+`
			ORDER BY b.id LIMIT 1`, userID, probe).Scan(&id)
		if err != nil || seen[id] || exclude[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, fmt.Sprint(id))
	}
	return s.booksByID(ctx, userID, ids)
}

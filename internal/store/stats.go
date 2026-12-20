package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// FacetCount is one filter chip: a value in the current view and how many
// of the view's books have it.
type FacetCount struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
	Count int    `json:"count"`
}

// ViewFacets holds the filter chips for a library view.
type ViewFacets struct {
	Formats   []FacetCount `json:"formats"`
	Languages []FacetCount `json:"languages"`
	Tags      []FacetCount `json:"tags"` // Value is the tag id
	// SelectedTags names the tags the view is filtered by.
	SelectedTags []FacetCount `json:"selectedTags"`
	// Length and Size count books per preset range; Value is the range as
	// the words= / size= filters take it.
	Length []FacetCount `json:"length"`
	// Missing counts books lacking each kind of metadata (missing= filter).
	Missing []FacetCount `json:"missing"`
	Size    []FacetCount `json:"size"`
	// Capped is set when the view is larger than facetCap; counts then
	// cover only the first facetCap books in title order.
	Capped bool `json:"capped"`
}

const facetCap = 10000

// Facets counts formats, languages and top tags among the books in a view.
// Counting stops at facetCap books so huge unfiltered views stay quick.
func (s *Store) Facets(ctx context.Context, userID int64, p ListParams) (*ViewFacets, error) {
	if err := s.expandSmart(ctx, userID, &p); err != nil {
		return nil, err
	}
	f := buildFilter(ctx, userID, &p)
	ids := fmt.Sprintf(`WITH ids AS (SELECT b.id FROM %s WHERE %s LIMIT %d) `, f.from, f.where, facetCap+1)
	out := &ViewFacets{Formats: []FacetCount{}, Languages: []FacetCount{}, Tags: []FacetCount{}, SelectedTags: []FacetCount{}}
	var n int
	if err := s.R.QueryRowContext(ctx, ids+`SELECT COUNT(*) FROM ids`, f.args...).Scan(&n); err != nil {
		return nil, err
	}
	out.Capped = n > facetCap
	queries := []struct {
		dest *[]FacetCount
		q    string
	}{
		{&out.Formats, `SELECT format, '', COUNT(DISTINCT book_id) FROM book_file
			WHERE book_id IN (SELECT id FROM ids) GROUP BY format ORDER BY 3 DESC, 1 LIMIT 8`},
		{&out.Languages, `SELECT lower(substr(language, 1, 2)), '', COUNT(*) FROM book
			WHERE id IN (SELECT id FROM ids) AND language != '' GROUP BY 1 ORDER BY 3 DESC, 1 LIMIT 8`},
		{&out.Tags, `SELECT t.id, t.name, COUNT(DISTINCT bt.book_id) FROM book_tag bt JOIN tag t ON t.id = bt.tag_id
			WHERE bt.book_id IN (SELECT id FROM ids)` + tagFilter(ctx, "bt") + ` GROUP BY t.id ORDER BY 3 DESC, t.name LIMIT 10`},
	}
	for _, q := range queries {
		rows, err := s.R.QueryContext(ctx, ids+q.q, f.args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var c FacetCount
			if err := rows.Scan(&c.Value, &c.Label, &c.Count); err != nil {
				rows.Close()
				return nil, err
			}
			*q.dest = append(*q.dest, c)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	var err error
	if out.Length, out.Size, err = s.rangeFacets(ctx, ids, f.args); err != nil {
		return nil, err
	}
	cols := make([]string, len(missingFacets))
	counts := make([]int, len(missingFacets))
	dest := make([]any, len(missingFacets))
	for i, m := range missingFacets {
		c, _ := missingClause(m.Value)
		cols[i] = "IFNULL(SUM(" + c + "), 0)"
		dest[i] = &counts[i]
	}
	if err := s.R.QueryRowContext(ctx, ids+`SELECT `+strings.Join(cols, ", ")+` FROM book b WHERE b.id IN (SELECT id FROM ids)`, f.args...).Scan(dest...); err != nil {
		return nil, err
	}
	for i, m := range missingFacets {
		out.Missing = append(out.Missing, FacetCount{m.Value, m.Label, counts[i]})
	}
	for _, id := range p.TagIDs {
		var name string
		if err := s.R.QueryRowContext(ctx, `SELECT name FROM tag WHERE id = ?`, id).Scan(&name); err == nil {
			out.SelectedTags = append(out.SelectedTags, FacetCount{Value: fmt.Sprint(id), Label: name})
		}
	}
	return out, nil
}

var missingFacets = []FacetCount{{Value: "metadata", Label: "Title from file name"}, {Value: "author", Label: "No author"},
	{Value: "series", Label: "No series"}, {Value: "tags", Label: "No tags"}, {Value: "cover", Label: "No cover"},
	{Value: "language", Label: "No language"}}

var (
	lengthBuckets = []FacetCount{{Value: "<40k", Label: "Short"}, {Value: "40k-100k", Label: "Medium"},
		{Value: "100k-200k", Label: "Long"}, {Value: ">200k", Label: "Very long"}}
	sizeBuckets = []FacetCount{{Value: "<1mb", Label: "Under 1 MB"}, {Value: "1mb-5mb", Label: "1–5 MB"},
		{Value: "5mb-20mb", Label: "5–20 MB"}, {Value: ">20mb", Label: "Over 20 MB"}}
)

// rangeFacets counts the view's books in each length and size bucket in
// one pass, using the same bounds the filters apply.
func (s *Store) rangeFacets(ctx context.Context, ids string, args []any) (length, size []FacetCount, err error) {
	var cols []string
	add := func(b []FacetCount, col string, bytes bool) {
		for _, x := range b {
			r, _ := parseRange(x.Value, bytes)
			w, a := r.clauses(nil, nil, col)
			cond := strings.Join(w, " AND ")
			for _, v := range a {
				cond = strings.Replace(cond, "?", fmt.Sprint(v), 1)
			}
			cols = append(cols, "IFNULL(SUM("+cond+"), 0)")
		}
	}
	add(lengthBuckets, "b.word_count", false)
	add(sizeBuckets, "b.file_size", true)
	counts := make([]int, len(cols))
	dest := make([]any, len(cols))
	for i := range counts {
		dest[i] = &counts[i]
	}
	q := ids + `SELECT ` + strings.Join(cols, ", ") + ` FROM book b WHERE b.id IN (SELECT id FROM ids)`
	if err := s.R.QueryRowContext(ctx, q, args...).Scan(dest...); err != nil {
		return nil, nil, err
	}
	for i, b := range lengthBuckets {
		length = append(length, FacetCount{b.Value, b.Label, counts[i]})
	}
	for i, b := range sizeBuckets {
		size = append(size, FacetCount{b.Value, b.Label, counts[len(lengthBuckets)+i]})
	}
	return length, size, nil
}

type PeriodCount struct {
	Period string `json:"period"` // "2026" or "2026-11"
	Count  int    `json:"count"`
}

// ReadingStats summarizes reading history for the stats page.
type ReadingStats struct {
	FinishedThisYear  int           `json:"finishedThisYear"`
	FinishedThisMonth int           `json:"finishedThisMonth"`
	FinishedTotal     int           `json:"finishedTotal"`
	Reading           int           `json:"reading"`
	DaysRead          int           `json:"daysRead"`
	CurrentStreak     int           `json:"currentStreak"`
	LongestStreak     int           `json:"longestStreak"`
	PerYear           []PeriodCount `json:"perYear"`
	PerMonth          []PeriodCount `json:"perMonth"` // the last 12 months, oldest first
	Days              []string      `json:"days"`     // days with reading in the last 53 weeks
}

func (s *Store) ReadingStats(ctx context.Context, userID int64) (*ReadingStats, error) {
	st := &ReadingStats{PerYear: []PeriodCount{}, PerMonth: []PeriodCount{}, Days: []string{}}
	now := time.Now()
	year, month := now.Format("2006"), now.Format("2006-01")
	err := s.R.QueryRowContext(ctx, `SELECT
			COUNT(*) FILTER (WHERE status = 'finished'),
			COUNT(*) FILTER (WHERE status = 'finished' AND substr(finished_at, 1, 4) = ?2),
			COUNT(*) FILTER (WHERE status = 'finished' AND substr(finished_at, 1, 7) = ?3),
			COUNT(*) FILTER (WHERE status = 'reading')
		FROM progress p JOIN book b ON b.id = p.book_id
		WHERE p.user_id = ?1 AND b.missing_at IS NULL`, userID, year, month).
		Scan(&st.FinishedTotal, &st.FinishedThisYear, &st.FinishedThisMonth, &st.Reading)
	if err != nil {
		return nil, err
	}

	rows, err := s.R.QueryContext(ctx, `SELECT substr(finished_at, 1, 4), COUNT(*) FROM progress
		WHERE user_id = ? AND status = 'finished' AND finished_at IS NOT NULL GROUP BY 1 ORDER BY 1 DESC`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c PeriodCount
		if err := rows.Scan(&c.Period, &c.Count); err != nil {
			rows.Close()
			return nil, err
		}
		st.PerYear = append(st.PerYear, c)
	}
	rows.Close()

	first := time.Date(now.Year(), now.Month()-11, 1, 0, 0, 0, 0, time.Local)
	byMonth := map[string]int{}
	rows, err = s.R.QueryContext(ctx, `SELECT substr(finished_at, 1, 7), COUNT(*) FROM progress
		WHERE user_id = ? AND status = 'finished' AND finished_at >= ? GROUP BY 1`, userID, first.Format("2006-01"))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m string
		var n int
		if err := rows.Scan(&m, &n); err != nil {
			rows.Close()
			return nil, err
		}
		byMonth[m] = n
	}
	rows.Close()
	for i := 0; i < 12; i++ {
		m := first.AddDate(0, i, 0).Format("2006-01")
		st.PerMonth = append(st.PerMonth, PeriodCount{m, byMonth[m]})
	}

	// Streaks from the reading_day log (all days, oldest first).
	rows, err = s.R.QueryContext(ctx, `SELECT day FROM reading_day WHERE user_id = ? ORDER BY day`, userID)
	if err != nil {
		return nil, err
	}
	var days []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			rows.Close()
			return nil, err
		}
		days = append(days, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	st.DaysRead = len(days)
	st.CurrentStreak, st.LongestStreak = streaks(days, now)
	since := now.AddDate(0, 0, -7*53).Format("2006-01-02")
	for _, d := range days {
		if d >= since {
			st.Days = append(st.Days, d)
		}
	}
	return st, nil
}

// streaks returns the current run of consecutive reading days (which may
// end yesterday, so it isn't broken before you read today) and the longest.
func streaks(days []string, now time.Time) (current, longest int) {
	run := 0
	var prev time.Time
	for _, d := range days {
		t, err := time.ParseInLocation("2006-01-02", d, time.Local)
		if err != nil {
			continue
		}
		if !prev.IsZero() && t.Sub(prev) <= 25*time.Hour {
			run++
		} else {
			run = 1
		}
		prev = t
		longest = max(longest, run)
	}
	today := now.Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	if n := len(days); n > 0 && (days[n-1] == today || days[n-1] == yesterday) {
		current = run
	}
	return current, longest
}

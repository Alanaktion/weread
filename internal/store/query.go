package store

import (
	"context"
	"strconv"
	"strings"
	"unicode"
)

// queryFilters are the field filters a user can type into the search box,
// e.g. `author:"le guin" is:unread dragons`.
type queryFilters struct {
	text     string // remaining free text, for full-text search
	author   []string
	series   []string
	tag      []string
	title    []string
	lang     []string
	format   []string
	status   string // unread | reading | finished | abandoned
	favorite bool
	missing  []string   // missing:author|series|tags|cover|description|language|metadata
	words    []numRange // book length in words
	size     []numRange // largest file size in bytes
}

// numRange is an inclusive range; 0 means no bound on that side.
type numRange struct{ lo, hi int64 }

// parseRange reads ">50k", "<5mb", ">=100000", "40k-100k" or "1mb-5mb".
// For sizes a bare number means megabytes; for words it means words.
func parseRange(v string, bytes bool) (numRange, bool) {
	v = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(v), " ", ""))
	var r numRange
	var ok1, ok2 bool
	switch {
	case strings.HasPrefix(v, ">="):
		r.lo, ok1 = parseAmount(v[2:], bytes)
		return r, ok1
	case strings.HasPrefix(v, ">"):
		r.lo, ok1 = parseAmount(v[1:], bytes)
		r.lo++
		return r, ok1
	case strings.HasPrefix(v, "<="):
		r.hi, ok1 = parseAmount(v[2:], bytes)
		return r, ok1
	case strings.HasPrefix(v, "<"):
		r.hi, ok1 = parseAmount(v[1:], bytes)
		r.hi--
		return r, ok1 && r.hi > 0
	}
	lo, hi, found := strings.Cut(v, "-")
	if !found {
		return r, false
	}
	ok1, ok2 = lo == "", hi == ""
	if lo != "" {
		r.lo, ok1 = parseAmount(lo, bytes)
	}
	if hi != "" {
		r.hi, ok2 = parseAmount(hi, bytes)
	}
	return r, ok1 && ok2 && (r.lo > 0 || r.hi > 0)
}

func parseAmount(v string, bytes bool) (int64, bool) {
	mult := 1.0
	units := []struct {
		suffix string
		mult   float64
	}{{"k", 1e3}, {"m", 1e6}}
	if bytes {
		units = []struct {
			suffix string
			mult   float64
		}{{"gb", 1 << 30}, {"mb", 1 << 20}, {"kb", 1 << 10}, {"g", 1 << 30}, {"m", 1 << 20}, {"k", 1 << 10}, {"b", 1}}
		mult = 1 << 20
	}
	for _, u := range units {
		if strings.HasSuffix(v, u.suffix) {
			v, mult = strings.TrimSuffix(v, u.suffix), u.mult
			break
		}
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return int64(n * mult), true
}

// splitQuery tokenizes on spaces, keeping "quoted phrases" (also after a
// field prefix: author:"ursula le guin") together.
func splitQuery(q string) []string {
	var toks []string
	var cur strings.Builder
	inQuote := false
	for _, r := range q {
		switch {
		case r == '"':
			inQuote = !inQuote
		case unicode.IsSpace(r) && !inQuote:
			if cur.Len() > 0 {
				toks = append(toks, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		toks = append(toks, cur.String())
	}
	return toks
}

func parseQuery(q string) queryFilters {
	var f queryFilters
	var free []string
	for _, tok := range splitQuery(q) {
		key, val, ok := strings.Cut(tok, ":")
		val = strings.TrimSpace(val)
		if !ok || val == "" {
			free = append(free, tok)
			continue
		}
		switch strings.ToLower(key) {
		case "author", "by":
			f.author = append(f.author, val)
		case "series":
			f.series = append(f.series, val)
		case "tag", "genre", "subject":
			f.tag = append(f.tag, val)
		case "title":
			f.title = append(f.title, val)
		case "lang", "language":
			f.lang = append(f.lang, val)
		case "format", "ext":
			f.format = append(f.format, strings.ToLower(strings.TrimPrefix(val, ".")))
		case "missing", "no":
			if _, ok := missingClause(strings.ToLower(val)); ok {
				f.missing = append(f.missing, strings.ToLower(val))
			} else {
				free = append(free, tok)
			}
		case "words", "length":
			if r, ok := parseRange(val, false); ok {
				f.words = append(f.words, r)
			} else {
				free = append(free, tok)
			}
		case "size":
			if r, ok := parseRange(val, true); ok {
				f.size = append(f.size, r)
			} else {
				free = append(free, tok)
			}
		case "is":
			switch v := strings.ToLower(val); v {
			case "unread", "reading", "finished", "abandoned":
				f.status = v
			case "read":
				f.status = "finished"
			case "fav", "favorite", "favourite":
				f.favorite = true
			default:
				free = append(free, tok)
			}
		default:
			free = append(free, tok)
		}
	}
	f.text = strings.Join(free, " ")
	return f
}

func likeContains(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s) + "%"
}

// clauses turns field filters into WHERE conditions (all ANDed).
func (f queryFilters) clauses(ctx context.Context) ([]string, []any) {
	var where []string
	var args []any
	for _, v := range f.author {
		where = append(where, `b.id IN (SELECT ba.book_id FROM book_author ba JOIN author a ON a.id = ba.author_id
			WHERE a.name LIKE ? ESCAPE '\')`)
		args = append(args, likeContains(v))
	}
	for _, v := range f.series {
		where = append(where, `b.series_id IN (SELECT id FROM series WHERE name LIKE ? ESCAPE '\')`)
		args = append(args, likeContains(v))
	}
	for _, v := range f.tag {
		where = append(where, `b.id IN (SELECT bt.book_id FROM book_tag bt JOIN tag t ON t.id = bt.tag_id
			WHERE t.name LIKE ? ESCAPE '\'`+tagFilter(ctx, "bt")+`)`)
		args = append(args, likeContains(v))
	}
	for _, v := range f.title {
		where = append(where, `b.title LIKE ? ESCAPE '\'`)
		args = append(args, likeContains(v))
	}
	for _, v := range f.lang {
		where = append(where, `b.language LIKE ? ESCAPE '\'`)
		args = append(args, strings.TrimSuffix(likeContains(v), "%")[1:]+"%")
	}
	for _, v := range f.format {
		where = append(where, `b.id IN (SELECT book_id FROM book_file WHERE format = ?)`)
		args = append(args, v)
	}
	for _, v := range f.missing {
		c, _ := missingClause(v)
		where = append(where, c)
	}
	for _, r := range f.words {
		where, args = r.clauses(where, args, "b.word_count")
	}
	for _, r := range f.size {
		where, args = r.clauses(where, args, "b.file_size")
	}
	return where, args
}

// clauses adds the range's bounds on col. Unknown values (0) never match
// an upper bound.
func (r numRange) clauses(where []string, args []any, col string) ([]string, []any) {
	if r.lo > 0 {
		where, args = append(where, col+" >= ?"), append(args, r.lo)
	}
	if r.hi > 0 {
		where, args = append(where, col+" > 0 AND "+col+" <= ?"), append(args, r.hi)
	}
	return where, args
}

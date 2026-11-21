package store

import (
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
func (f queryFilters) clauses() ([]string, []any) {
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
			WHERE t.name LIKE ? ESCAPE '\')`)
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
	return where, args
}

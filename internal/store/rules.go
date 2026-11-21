package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"

	"strconv"
	"strings"

	"github.com/Alanaktion/weread/internal/meta"
)

// A Rule fills in or replaces book details from where files sit, for
// libraries organized by folder rather than by metadata. Rules live in
// WeRead's database; files are never touched.
//
// Pattern is matched against a file's path below Folder, without its
// extension, one segment per folder level:
//
//	{author}/**                    first folder below is the author
//	{author}/{series}/{index} - {title}
//	**/{author} - {title}          file names like "Jane Doe - Title"
//
// Placeholders: {author} (several split on "&", ";" or " and "), {title},
// {series}, {index} (a number), {year}, {language}, {tag}, and {*} for
// text to skip. A "**" segment matches any number of folders; at the end
// of a pattern it also covers the file name.
type Rule struct {
	ID int64 `json:"id"`
	// SourceID limits the rule to one library (0 = every library).
	SourceID int64  `json:"library,omitempty"`
	Folder   string `json:"folder"` // relative to the library root; "" for everything
	Pattern  string `json:"pattern"`
	// Mode "fill" only sets details the file doesn't have; "replace" wins
	// over the file (your own edits still win over rules).
	Mode string `json:"mode"`
	// Set gives fixed values for every matching book, e.g. an author for a
	// whole folder: keys author, series, language, publisher.
	Set     map[string]string `json:"set,omitempty"`
	Tags    []string          `json:"tags,omitempty"` // added to every matching book
	Enabled bool              `json:"enabled"`
	// Position orders rules; later rules see earlier rules' results.
	Position int `json:"position"`

	re   []*regexp.Regexp // per pattern segment; nil entry = "**"
	keys [][]string       // placeholder names per segment
}

var placeholderRe = regexp.MustCompile(`\{(author|authors|title|series|index|year|language|tag|\*)\}`)

var braceRe = regexp.MustCompile(`\{[^{}]*\}`)

var setKeys = map[string]bool{"author": true, "series": true, "language": true, "publisher": true}

// compile validates the rule and prepares its matchers.
func (r *Rule) compile() error {
	r.Folder = strings.Trim(path.Clean("/"+strings.TrimSpace(r.Folder)), "/")
	r.Pattern = strings.Trim(strings.TrimSpace(r.Pattern), "/")
	if r.Mode != "replace" {
		r.Mode = "fill"
	}
	for k, v := range r.Set {
		if !setKeys[k] {
			return fmt.Errorf("%w: unknown field %q", ErrInvalid, k)
		}
		if strings.TrimSpace(v) == "" {
			delete(r.Set, k)
		}
	}
	clean := []string{}
	for _, t := range r.Tags {
		if t, err := cleanTag(t); err == nil {
			clean = append(clean, t)
		}
	}
	r.Tags = clean
	if r.Pattern == "" && len(r.Set) == 0 && len(r.Tags) == 0 {
		return fmt.Errorf("%w: a rule needs a pattern, a value to set or a tag", ErrInvalid)
	}
	r.re, r.keys = nil, nil
	if r.Pattern == "" {
		return nil
	}
	for _, m := range braceRe.FindAllString(r.Pattern, -1) {
		if !placeholderRe.MatchString(m) {
			return fmt.Errorf("%w: unknown placeholder %s (use {author}, {title}, {series}, {index}, {year}, {language}, {tag} or {*})", ErrInvalid, m)
		}
	}
	for _, seg := range strings.Split(r.Pattern, "/") {
		if seg == "**" {
			r.re, r.keys = append(r.re, nil), append(r.keys, nil)
			continue
		}
		var b strings.Builder
		var keys []string
		b.WriteString("(?i)^")
		last := 0
		for _, m := range placeholderRe.FindAllStringSubmatchIndex(seg, -1) {
			b.WriteString(regexp.QuoteMeta(seg[last:m[0]]))
			name := seg[m[2]:m[3]]
			switch name {
			case "*":
				b.WriteString(".*?")
			case "index":
				b.WriteString(`(\d+(?:\.\d+)?)`)
				keys = append(keys, name)
			case "year":
				b.WriteString(`(\d{4})`)
				keys = append(keys, name)
			default:
				b.WriteString(`(.+?)`)
				keys = append(keys, name)
			}
			last = m[1]
		}
		b.WriteString(regexp.QuoteMeta(seg[last:]))
		b.WriteString("$")
		re, err := regexp.Compile(b.String())
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		r.re, r.keys = append(r.re, re), append(r.keys, keys)
	}
	return nil
}

// relTo returns rel below the rule's folder, or false if it isn't in it.
func (r *Rule) relTo(rel string) (string, bool) {
	if r.Folder == "" {
		return rel, true
	}
	if strings.HasPrefix(rel, r.Folder+"/") {
		return rel[len(r.Folder)+1:], true
	}
	return "", false
}

// match returns the placeholder values for rel, or false if the pattern
// doesn't fit. A rule without a pattern matches everything in its folder.
func (r *Rule) match(rel string) (map[string]string, bool) {
	sub, ok := r.relTo(rel)
	if !ok {
		return nil, false
	}
	vals := map[string]string{}
	if len(r.re) == 0 {
		return vals, true
	}
	segs := strings.Split(stripExt(sub), "/")
	return vals, r.matchSegs(segs, 0, vals)
}

func (r *Rule) matchSegs(segs []string, i int, vals map[string]string) bool {
	if i == len(r.re) {
		return len(segs) == 0
	}
	if r.re[i] == nil { // "**": try every split, fewest folders first
		first := 0
		if i == len(r.re)-1 {
			first = 1 // a trailing "**" stands for at least the file itself
		}
		for n := first; n <= len(segs); n++ {
			try := map[string]string{}
			if r.matchSegs(segs[n:], i+1, try) {
				for k, v := range try {
					vals[k] = v
				}
				return true
			}
		}
		return false
	}
	if len(segs) == 0 {
		return false
	}
	m := r.re[i].FindStringSubmatch(segs[0])
	if m == nil {
		return false
	}
	try := map[string]string{}
	for j, k := range r.keys[i] {
		try[k] = m[j+1]
	}
	if !r.matchSegs(segs[1:], i+1, try) {
		return false
	}
	for k, v := range try {
		vals[k] = v
	}
	return true
}

// stripExt removes book extensions (".kepub.epub" too) from a path.
func stripExt(p string) string {
	for ext := path.Ext(p); ext != "" && meta.FormatOf("x"+ext) != ""; ext = path.Ext(p) {
		p = strings.TrimSuffix(p, ext)
	}
	return p
}

func tidy(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "_", " ")), " ")
}

var authorSplit = regexp.MustCompile(`\s*(?:&|;|\band\b)\s*`)

// apply lays the rule over m for the file at rel in library sourceID.
func (r *Rule) apply(m *meta.Metadata, sourceID int64, rel string) {
	if r.SourceID != 0 && r.SourceID != sourceID {
		return
	}
	vals, ok := r.match(rel)
	if !ok {
		return
	}
	for k, v := range r.Set {
		if k == "author" {
			k = "authors"
		}
		if _, captured := vals[k]; !captured {
			vals[k] = v
		}
	}
	fill := r.Mode == "fill"
	setStr := func(dst *string, v string) {
		if v = tidy(v); v != "" && (!fill || strings.TrimSpace(*dst) == "") {
			*dst = v
		}
	}
	for k, v := range vals {
		switch k {
		case "author", "authors":
			if fill && len(m.Authors) > 0 {
				continue
			}
			var as []string
			for _, a := range authorSplit.Split(v, -1) {
				if a = tidy(a); a != "" {
					as = append(as, a)
				}
			}
			if len(as) > 0 {
				m.Authors = as
			}
		case "title":
			setStr(&m.Title, v)
		case "series":
			if !fill || m.Series == "" {
				if t := tidy(v); t != "" {
					m.Series = t
					if fill {
						m.SeriesIndex = nil
					}
				}
			}
		case "index":
			if f, err := strconv.ParseFloat(v, 64); err == nil && (!fill || m.SeriesIndex == nil) {
				m.SeriesIndex = &f
			}
		case "year":
			setStr(&m.Published, v)
		case "language":
			setStr(&m.Language, v)
		case "publisher":
			setStr(&m.Publisher, v)
		case "tag":
			if t, err := cleanTag(v); err == nil {
				m.Subjects = append(m.Subjects, t)
			}
		}
	}
	m.Subjects = append(m.Subjects, r.Tags...)
}

// --- storage ------------------------------------------------------------

func scanRule(sc interface{ Scan(...any) error }) (*Rule, error) {
	var r Rule
	var set, tags string
	if err := sc.Scan(&r.ID, &r.SourceID, &r.Folder, &r.Pattern, &r.Mode, &set, &tags, &r.Enabled, &r.Position); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(set), &r.Set)
	json.Unmarshal([]byte(tags), &r.Tags)
	if err := r.compile(); err != nil {
		return nil, err
	}
	return &r, nil
}

const ruleCols = `id, IFNULL(source_id, 0), folder, pattern, mode, set_values, tags, enabled, position`

func (s *Store) loadRules(ctx context.Context, q querier) ([]*Rule, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+ruleCols+` FROM path_rule ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rules := []*Rule{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			continue // a rule that no longer compiles is skipped, not fatal
		}
		rules = append(rules, r)
	}
	return rules, rows.Err()
}

// rulesFor returns the enabled rules in order. They're cached; any change
// to the rules table clears the cache.
func (s *Store) rulesFor(ctx context.Context, q querier, _ int64) ([]*Rule, error) {
	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()
	if s.rules != nil {
		return s.rules, nil
	}
	all, err := s.loadRules(ctx, q)
	if err != nil {
		return nil, err
	}
	enabled := []*Rule{}
	for _, r := range all {
		if r.Enabled {
			enabled = append(enabled, r)
		}
	}
	s.rules = enabled
	return enabled, nil
}

func (s *Store) dropRuleCache() {
	s.rulesMu.Lock()
	s.rules = nil
	s.rulesMu.Unlock()
}

func (s *Store) Rules(ctx context.Context) ([]*Rule, error) { return s.loadRules(ctx, s.R) }

func (s *Store) getRule(ctx context.Context, id int64) (*Rule, error) {
	r, err := scanRule(s.R.QueryRowContext(ctx, `SELECT `+ruleCols+` FROM path_rule WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// SaveRule creates (ID 0) or updates a rule, then rebuilds the books its
// old and new folders cover. It returns the rule and how many books were
// rebuilt.
func (s *Store) SaveRule(ctx context.Context, r *Rule) (*Rule, int, error) {
	if err := r.compile(); err != nil {
		return nil, 0, err
	}
	folders := []scope{{r.SourceID, r.Folder}}
	set, _ := json.Marshal(r.Set)
	tags, _ := json.Marshal(r.Tags)
	src := sql.NullInt64{Int64: r.SourceID, Valid: r.SourceID != 0}
	if r.ID == 0 {
		err := s.DB.QueryRowContext(ctx, `INSERT INTO path_rule (source_id, folder, pattern, mode, set_values, tags, enabled, position, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, IFNULL((SELECT MAX(position) + 1 FROM path_rule), 0), ?) RETURNING id`,
			src, r.Folder, r.Pattern, r.Mode, string(set), string(tags), r.Enabled, now()).Scan(&r.ID)
		if err != nil {
			return nil, 0, err
		}
	} else {
		old, err := s.getRule(ctx, r.ID)
		if err != nil {
			return nil, 0, err
		}
		folders = append(folders, scope{old.SourceID, old.Folder})
		res, err := s.DB.ExecContext(ctx, `UPDATE path_rule SET source_id=?, folder=?, pattern=?, mode=?, set_values=?, tags=?, enabled=? WHERE id=?`,
			src, r.Folder, r.Pattern, r.Mode, string(set), string(tags), r.Enabled, r.ID)
		if err != nil {
			return nil, 0, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, 0, ErrNotFound
		}
	}
	s.dropRuleCache()
	n, err := s.rebuildFolders(ctx, folders...)
	if err != nil {
		return nil, 0, err
	}
	saved, err := s.getRule(ctx, r.ID)
	return saved, n, err
}

func (s *Store) DeleteRule(ctx context.Context, id int64) (int, error) {
	old, err := s.getRule(ctx, id)
	if err != nil {
		return 0, err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM path_rule WHERE id = ?`, id); err != nil {
		return 0, err
	}
	s.dropRuleCache()
	return s.rebuildFolders(ctx, scope{old.SourceID, old.Folder})
}

// MoveRule moves a rule to a 0-based position among all rules.
func (s *Store) MoveRule(ctx context.Context, id int64, to int) (int, error) {
	rules, err := s.loadRules(ctx, s.R)
	if err != nil {
		return 0, err
	}
	from := -1
	for i, r := range rules {
		if r.ID == id {
			from = i
		}
	}
	if from < 0 {
		return 0, ErrNotFound
	}
	moved := rules[from]
	rules = append(rules[:from], rules[from+1:]...)
	to = max(0, min(to, len(rules)))
	rules = append(rules[:to], append([]*Rule{moved}, rules[to:]...)...)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for i, r := range rules {
		if _, err := tx.ExecContext(ctx, `UPDATE path_rule SET position = ? WHERE id = ?`, i, r.ID); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.dropRuleCache()
	return s.rebuildFolders(ctx, scope{moved.SourceID, moved.Folder})
}

// folderClause matches books with a file under folder ("" = all books) in
// library sourceID (0 = any library).
func folderClause(sourceID int64, folder string) (string, []any) {
	folder = strings.Trim(folder, "/")
	where, args := []string{}, []any{}
	if sourceID != 0 {
		where, args = append(where, "b.source_id = ?"), append(args, sourceID)
	}
	if folder != "" {
		lo, hi := prefixRange(folder)
		where, args = append(where, `b.id IN (SELECT book_id FROM book_file WHERE path >= ? AND path < ?)`), append(args, lo, hi)
	}
	if len(where) == 0 {
		return "1", nil
	}
	return strings.Join(where, " AND "), args
}

// scope is a folder in one library (or in every library, with source 0).
type scope struct {
	source int64
	folder string
}

// prefixRange gives bounds for paths under folder, as a range the path
// index can serve ('0' is the byte after '/'). Case-sensitive, like the
// file system.
func prefixRange(folder string) (string, string) {
	return folder + "/", folder + "0"
}

// rebuildFolders queues every book under the folders to have its
// metadata layers re-applied, and returns how many were queued. The work
// runs in the background (a whole 100K-book library takes about a minute),
// committing in batches so reading and progress saves aren't held up.
func (s *Store) rebuildFolders(ctx context.Context, folders ...scope) (int, error) {
	seen := map[int64]bool{}
	var ids []int64
	for _, f := range folders {
		c, args := folderClause(f.source, f.folder)
		got, err := s.queryInt64s(ctx, `SELECT b.id FROM book b WHERE `+c, args...)
		if err != nil {
			return 0, err
		}
		for _, id := range got {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	s.queueRebuild(ids)
	return len(ids), nil
}

// RebuildStatus reports background re-application of rules.
type RebuildStatus struct {
	Running bool   `json:"running"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Error   string `json:"error,omitempty"`
}

func (s *Store) queueRebuild(ids []int64) {
	if len(ids) == 0 {
		return
	}
	s.rebuildMu.Lock()
	defer s.rebuildMu.Unlock()
	if s.rebuildQueue == nil {
		s.rebuildQueue = map[int64]bool{}
	}
	for _, id := range ids {
		if !s.rebuildQueue[id] {
			s.rebuildQueue[id] = true
			s.rebuildStatus.Total++
		}
	}
	if !s.rebuildStatus.Running {
		s.rebuildStatus.Running = true
		s.rebuildStatus.Error = ""
		s.rebuildWG.Add(1)
		go s.runRebuild()
	}
}

func (s *Store) runRebuild() {
	defer s.rebuildWG.Done()
	ctx := context.Background()
	for {
		s.rebuildMu.Lock()
		batch := make([]int64, 0, 500)
		for id := range s.rebuildQueue {
			batch = append(batch, id)
			delete(s.rebuildQueue, id)
			if len(batch) == 500 {
				break
			}
		}
		if len(batch) == 0 {
			s.rebuildStatus = RebuildStatus{Error: s.rebuildStatus.Error}
			s.rebuildMu.Unlock()
			return
		}
		s.rebuildMu.Unlock()
		err := s.rebuildBatch(ctx, batch)
		s.rebuildMu.Lock()
		s.rebuildStatus.Done += len(batch)
		if err != nil {
			s.rebuildStatus.Error = err.Error()
		}
		s.rebuildMu.Unlock()
	}
}

func (s *Store) rebuildBatch(ctx context.Context, ids []int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if err := s.ApplyMeta(ctx, tx, id, nil, ""); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Rebuilding() RebuildStatus {
	s.rebuildMu.Lock()
	defer s.rebuildMu.Unlock()
	return s.rebuildStatus
}

// WaitRebuild blocks until queued rebuilds are done (for tests and
// shutdown).
func (s *Store) WaitRebuild() { s.rebuildWG.Wait() }

// RulePreview shows what a rule would do before it's saved.
type RulePreview struct {
	InFolder int             `json:"inFolder"` // books under the rule's folder
	Matched  int             `json:"matched"`  // of those, how many the pattern fits
	Samples  []PreviewSample `json:"samples"`
	Missed   []string        `json:"missed"` // a few paths the pattern didn't fit
}

type PreviewSample struct {
	Path   string        `json:"path"`
	Before meta.Metadata `json:"before"`
	After  meta.Metadata `json:"after"`
}

// PreviewRule applies r (unsaved) on top of the current rules to books in
// its folder, returning counts and up to limit before/after samples.
func (s *Store) PreviewRule(ctx context.Context, r *Rule, limit int) (*RulePreview, error) {
	if err := r.compile(); err != nil {
		return nil, err
	}
	c, args := folderClause(r.SourceID, r.Folder)
	rows, err := s.R.QueryContext(ctx, `SELECT b.id, f.path, f.part, b.title, b.source_key FROM book b
		JOIN book_file f ON f.id = (SELECT id FROM book_file WHERE book_id = b.id ORDER BY part, id LIMIT 1)
		WHERE b.missing_at IS NULL AND `+c+` ORDER BY b.id`, args...)
	if err != nil {
		return nil, err
	}
	type bp struct {
		id  int64
		rel string
	}
	var books []bp
	for rows.Next() {
		var x bp
		var part int
		var title, key string
		if err := rows.Scan(&x.id, &x.rel, &part, &title, &key); err != nil {
			rows.Close()
			return nil, err
		}
		if part > 0 {
			x.rel = bundleRel(x.rel, title)
		} else if IsFolderKey(key) {
			x.rel = FolderKeyRel(key)
		}
		books = append(books, x)
	}
	rows.Close()
	sort.Slice(books, func(i, j int) bool { return books[i].rel < books[j].rel })
	p := &RulePreview{InFolder: len(books), Samples: []PreviewSample{}, Missed: []string{}}
	for _, b := range books {
		if _, ok := r.match(b.rel); !ok {
			if len(p.Missed) < 5 {
				p.Missed = append(p.Missed, b.rel)
			}
			continue
		}
		p.Matched++
		if len(p.Samples) >= limit {
			continue
		}
		before, err := s.Details(ctx, b.id)
		if err != nil {
			return nil, err
		}
		// After: the same layers with this rule added (or swapped in, when
		// editing a saved rule).
		raw, rel, src, err := loadRaw(ctx, s.R, b.id)
		if err != nil {
			return nil, err
		}
		after := *raw
		after.Authors = append([]string(nil), raw.Authors...)
		after.Subjects = append([]string(nil), raw.Subjects...)
		rules, err := s.rulesFor(ctx, s.R, b.id)
		if err != nil {
			return nil, err
		}
		used := false
		for _, x := range rules {
			if x.ID == r.ID && r.ID != 0 {
				r.apply(&after, src, rel)
				used = true
				continue
			}
			x.apply(&after, src, rel)
		}
		if !used {
			r.apply(&after, src, rel)
		}
		meta.FillFromFilename(&after, rel)
		o, err := loadOverride(ctx, s.R, b.id)
		if err != nil {
			return nil, err
		}
		o.apply(&after)
		p.Samples = append(p.Samples, PreviewSample{Path: b.rel, Before: before.Effective, After: after})
	}
	return p, nil
}

// --- folders ----------------------------------------------------------------

// Folder is one entry of the library's folder tree.
type Folder struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Books int    `json:"books"` // books anywhere below
	Loose int    `json:"loose"` // books directly in this folder
}

// Folders lists the subfolders of parent ("" = library root) with book
// counts, plus how many books sit directly in parent.
func (s *Store) Folders(ctx context.Context, sourceID int64, parent string) ([]Folder, int, error) {
	parent = strings.Trim(parent, "/")
	c, args := "1", []any(nil)
	if parent != "" {
		lo, hi := prefixRange(parent)
		c, args = `f.path >= ? AND f.path < ?`, []any{lo, hi}
	}
	if sourceID != 0 {
		c, args = c+` AND b.source_id = ?`, append(args, sourceID)
	}
	rows, err := s.R.QueryContext(ctx, `SELECT b.id, f.path FROM book b JOIN book_file f ON f.book_id = b.id
		WHERE b.missing_at IS NULL AND `+c, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	type acc struct {
		books map[int64]bool
		loose map[int64]bool
	}
	subs := map[string]*acc{}
	here := map[int64]bool{}
	for rows.Next() {
		var id int64
		var p string
		if err := rows.Scan(&id, &p); err != nil {
			return nil, 0, err
		}
		rest := p
		if parent != "" {
			rest = strings.TrimPrefix(p, parent+"/")
		}
		name, below, nested := strings.Cut(rest, "/")
		if !nested {
			here[id] = true
			continue
		}
		a := subs[name]
		if a == nil {
			a = &acc{books: map[int64]bool{}, loose: map[int64]bool{}}
			subs[name] = a
		}
		a.books[id] = true
		if !strings.Contains(below, "/") {
			a.loose[id] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	out := make([]Folder, 0, len(subs))
	for name, a := range subs {
		p := name
		if parent != "" {
			p = parent + "/" + name
		}
		out = append(out, Folder{Path: p, Name: name, Books: len(a.books), Loose: len(a.loose)})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, len(here), nil
}

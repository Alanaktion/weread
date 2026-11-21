// Package meta extracts bibliographic metadata and covers from ebook files.
package meta

import (
	"html"
	"path/filepath"
	"regexp"
	"strings"
)

// Metadata is what the scanner learns about a book from one file.
type Metadata struct {
	Title       string   `json:"title,omitempty"`
	Subtitle    string   `json:"subtitle,omitempty"`
	Authors     []string `json:"authors,omitempty"`
	Description string   `json:"description,omitempty"`
	Language    string   `json:"language,omitempty"`
	Publisher   string   `json:"publisher,omitempty"`
	Published   string   `json:"published,omitempty"`
	ISBN        string   `json:"isbn,omitempty"`
	Series      string   `json:"series,omitempty"`
	SeriesIndex *float64 `json:"seriesIndex,omitempty"`
	Subjects    []string `json:"subjects,omitempty"`
	// CoverRef locates an embedded cover inside the book file (a zip entry
	// for EPUB, a binary id for FB2, a record number for MOBI). Covers are
	// never copied or resized at scan time; ReadCover extracts them on demand.
	CoverRef  string `json:"coverRef,omitempty"`
	CoverType string `json:"coverType,omitempty"` // MIME type, when known
	// Words is the book's length in words: exact for small files, else an
	// estimate scaled from a sample (0 when unknown).
	Words int `json:"words,omitempty"`
	// Comics: number of pages, and "rtl" for books read right to left
	// (manga).
	Pages     int    `json:"pages,omitempty"`
	Direction string `json:"direction,omitempty"`
}

// Formats maps a lower-case file extension to a format id. Folders of
// images are comics too (format "imgdir"), found by the scanner rather than
// by extension. PDF is added in a later milestone.
var Formats = map[string]string{
	".cbz":   "cbz",
	".cbr":   "cbr",
	".epub":  "epub",
	".kepub": "epub",
	".txt":   "txt",
	".fb2":   "fb2",
	".mobi":  "mobi",
	".azw":   "mobi",
	".azw3":  "azw3",
}

// FormatOf returns the format id for a path, or "" when unsupported.
func FormatOf(path string) string {
	name := strings.ToLower(path)
	if strings.HasSuffix(name, ".kepub.epub") {
		return "epub"
	}
	return Formats[filepath.Ext(name)]
}

// Read extracts metadata from a file of the given format. Errors are
// non-fatal for scanning: callers fall back to filename metadata.
func Read(path, format string) (*Metadata, error) {
	var (
		m   *Metadata
		err error
	)
	switch format {
	case "epub":
		m, err = ReadEPUB(path)
	case "fb2":
		m, err = ReadFB2(path)
		if m != nil {
			m.Words = countFB2Words(path)
		}
	case "mobi", "azw3":
		m, err = ReadMOBI(path)
	case "txt":
		m, err = ReadTXT(path)
	case "cbz", "cbr", "imgdir":
		m, err = ReadComic(path, format)
	default:
		m = &Metadata{}
	}
	if m == nil {
		m = &Metadata{}
	}
	// No file-name fallback here: the caller applies folder rules and
	// overrides first, then FillFromFilename for whatever is still empty.
	m.Description = CleanDescription(m.Description)
	return m, err
}

var (
	filenameRe = regexp.MustCompile(`^(.+?)\s+-\s+(.+)$`)
	numberRe   = regexp.MustCompile(`^[\d.]+$`)
)

// FillFromFilename fills a missing title (and authors) from names like
// "Author Name - Book Title.epub".
func FillFromFilename(m *Metadata, path string) {
	if strings.TrimSpace(m.Title) != "" {
		return
	}
	base := filepath.Base(path)
	for ext := filepath.Ext(base); ext != ""; ext = filepath.Ext(base) {
		if FormatOf("x"+ext) == "" && ext != ".kepub" {
			break
		}
		base = strings.TrimSuffix(base, ext)
	}
	base = strings.TrimSpace(strings.ReplaceAll(base, "_", " "))
	// "01 - Start" is a number, not an author.
	if mm := filenameRe.FindStringSubmatch(base); mm != nil && len(m.Authors) == 0 && !numberRe.MatchString(mm[1]) {
		m.Authors = []string{strings.TrimSpace(mm[1])}
		m.Title = strings.TrimSpace(mm[2])
		return
	}
	m.Title = base
}

var (
	blockTagRe = regexp.MustCompile(`(?i)<\s*(br|/p|/div|/li|/h[1-6])\b[^>]*>`)
	tagRe      = regexp.MustCompile(`<[^>]*>`)
	blankRe    = regexp.MustCompile(`\n\s*\n+`)
	spaceRe    = regexp.MustCompile(`[ \t\r\f]+`)
)

// CleanDescription turns an HTML-ish description into plain text paragraphs.
func CleanDescription(s string) string {
	if s == "" {
		return ""
	}
	s = blockTagRe.ReplaceAllString(s, "\n\n")
	s = tagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = spaceRe.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	s = strings.Join(lines, "\n")
	s = blankRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// SortName turns "Ursula K. Le Guin" into "Le Guin, Ursula K." (rough, like
// Calibre's default author sort; particles are not special-cased).
func SortName(name string) string {
	name = strings.TrimSpace(name)
	if strings.Contains(name, ",") {
		return name
	}
	parts := strings.Fields(name)
	if len(parts) < 2 {
		return name
	}
	return parts[len(parts)-1] + ", " + strings.Join(parts[:len(parts)-1], " ")
}

var articleRe = regexp.MustCompile(`(?i)^(the|a|an)\s+(.+)$`)

// SortTitle moves a leading English article to the end: "Hobbit, The".
func SortTitle(title string) string {
	title = strings.TrimSpace(title)
	if m := articleRe.FindStringSubmatch(title); m != nil {
		return m[2] + ", " + m[1]
	}
	return title
}

func normalizeISBN(s string) string {
	s = strings.ToUpper(s)
	s = strings.TrimPrefix(s, "URN:ISBN:")
	s = strings.TrimPrefix(s, "ISBN:")
	var b strings.Builder
	for _, r := range s {
		if (r >= '0' && r <= '9') || r == 'X' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) == 10 || len(out) == 13 {
		return out
	}
	return ""
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		k := strings.ToLower(s)
		if s == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, s)
	}
	return out
}

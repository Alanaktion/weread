// Package txtepub converts plain-text books into minimal EPUB 3 files so the
// browser reader can treat them like any other reflowable book (same
// pagination, CFI locators and progress tracking).
package txtepub

import (
	"archive/zip"
	"bytes"
	"fmt"
	"html"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

type chapter struct {
	Title string
	Paras []string
}

// Decode returns text as UTF-8, guessing Windows-1252 for non-UTF-8 input.
func Decode(b []byte) string {
	b = bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF"))
	if utf8.Valid(b) {
		return string(b)
	}
	out, err := charmap.Windows1252.NewDecoder().Bytes(b)
	if err != nil {
		return strings.ToValidUTF8(string(b), "�")
	}
	return string(out)
}

var headingRe = regexp.MustCompile(`(?i)^(chapter|part|book|prologue|epilogue|interlude|section)\b.{0,80}$|^[IVXLC]{1,7}\.?$|^\d{1,3}\.?$`)

const chunkSize = 40 << 10

// splitRaw finds paragraphs and chapters; chapters without a heading have
// an empty title.
func splitRaw(text string) []chapter {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")

	blank := 0
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			blank++
		}
	}
	// Files with blank-line separated paragraphs (hard-wrapped or not) versus
	// files with one paragraph per line.
	blankSeparated := blank*10 >= len(lines)

	var paras []string
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			paras = append(paras, strings.Join(cur, " "))
			cur = nil
		}
	}
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			flush()
			continue
		}
		if !blankSeparated {
			flush()
		}
		cur = append(cur, t)
	}
	flush()

	var chapters []chapter
	c := chapter{}
	size := 0
	headings := 0
	for _, p := range paras {
		if headingRe.MatchString(p) {
			headings++
		}
	}
	useHeadings := headings >= 2
	for _, p := range paras {
		isHeading := useHeadings && headingRe.MatchString(p)
		tooBig := !useHeadings && size > chunkSize
		if (isHeading || tooBig) && len(c.Paras) > 0 {
			chapters = append(chapters, c)
			c, size = chapter{}, 0
		}
		if isHeading {
			c.Title = p
			continue
		}
		c.Paras = append(c.Paras, p)
		size += len(p)
	}
	if len(c.Paras) > 0 || c.Title != "" {
		chapters = append(chapters, c)
	}
	return chapters
}

func split(text string) []chapter {
	chapters := splitRaw(text)
	if len(chapters) == 0 {
		chapters = []chapter{{}}
	}
	for i := range chapters {
		if chapters[i].Title == "" {
			if len(chapters) == 1 {
				chapters[i].Title = "Text"
			} else {
				chapters[i].Title = fmt.Sprintf("Part %d", i+1)
			}
		}
	}
	return chapters
}

// Convert writes an EPUB built from text to w.
func Convert(w io.Writer, text, title, author, lang string) error {
	return write(w, split(text), len(text), title, author, lang)
}

// Part is one file of a book made from several text files.
type Part struct {
	Title string // used for the part's chapter unless the text has its own headings
	Text  string
}

// ConvertParts writes one EPUB from several texts, in order. Each part
// starts a new chapter.
func ConvertParts(w io.Writer, parts []Part, title, author, lang string) error {
	var chapters []chapter
	n := 0
	for _, p := range parts {
		n += len(p.Text)
		chs := splitRaw(p.Text)
		if len(chs) == 0 {
			chs = []chapter{{}}
		}
		for i := range chs {
			if chs[i].Title != "" {
				continue
			}
			switch {
			case i == 0:
				chs[i].Title = p.Title
			default:
				chs[i].Title = fmt.Sprintf("%s (%d)", p.Title, i+1)
			}
		}
		chapters = append(chapters, chs...)
	}
	if len(chapters) == 0 {
		chapters = []chapter{{Title: "Text"}}
	}
	return write(w, chapters, n, title, author, lang)
}

func write(w io.Writer, chapters []chapter, size int, title, author, lang string) error {
	if lang == "" {
		lang = "en"
	}
	esc := html.EscapeString
	zw := zip.NewWriter(w)
	// mimetype must be first and stored uncompressed.
	mt, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		return err
	}
	io.WriteString(mt, "application/epub+zip")

	add := func(name, body string) error {
		f, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(f, body)
		return err
	}
	if err := add("META-INF/container.xml", `<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`); err != nil {
		return err
	}

	var manifest, spine, nav strings.Builder
	for i, c := range chapters {
		id := fmt.Sprintf("c%04d", i+1)
		var body strings.Builder
		fmt.Fprintf(&body, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xml:lang="%s" lang="%s"><head><title>%s</title>
<style>p{margin:0;text-indent:1.5em}h2{text-align:center;margin:1em 0 1.5em}</style></head><body>
<section><h2>%s</h2>
`, esc(lang), esc(lang), esc(c.Title), esc(c.Title))
		for _, p := range c.Paras {
			fmt.Fprintf(&body, "<p>%s</p>\n", esc(p))
		}
		body.WriteString("</section></body></html>")
		if err := add("OEBPS/"+id+".xhtml", body.String()); err != nil {
			return err
		}
		fmt.Fprintf(&manifest, `<item id="%s" href="%s.xhtml" media-type="application/xhtml+xml"/>`+"\n", id, id)
		fmt.Fprintf(&spine, `<itemref idref="%s"/>`+"\n", id)
		fmt.Fprintf(&nav, `<li><a href="%s.xhtml">%s</a></li>`+"\n", id, esc(c.Title))
	}
	if err := add("OEBPS/nav.xhtml", fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>%s</title></head><body>
<nav epub:type="toc"><ol>
%s</ol></nav></body></html>`, esc(title), nav.String())); err != nil {
		return err
	}
	creator := ""
	if author != "" {
		creator = "<dc:creator>" + esc(author) + "</dc:creator>"
	}
	opf := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="uid">weread-txt-%x</dc:identifier>
<dc:title>%s</dc:title>%s
<dc:language>%s</dc:language>
<meta property="dcterms:modified">%s</meta>
</metadata>
<manifest>
<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
%s</manifest>
<spine>
%s</spine>
</package>`, size, esc(title), creator, esc(lang), time.Now().UTC().Format("2006-01-02T15:04:05Z"), manifest.String(), spine.String())
	if err := add("OEBPS/content.opf", opf); err != nil {
		return err
	}
	return zw.Close()
}

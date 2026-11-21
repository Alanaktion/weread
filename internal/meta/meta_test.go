package meta

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadEPUB3(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	writeZip(t, p, map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/pkg.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"OPS/pkg.opf": `<package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
			<dc:title id="t1">The Left Hand of Darkness</dc:title>
			<dc:title id="t2">A Novel</dc:title><meta refines="#t2" property="title-type">subtitle</meta>
			<dc:creator id="c1">Ursula K. Le Guin</dc:creator><meta refines="#c1" property="role">aut</meta>
			<dc:creator id="c2">Some Editor</dc:creator><meta refines="#c2" property="role">edt</meta>
			<dc:identifier>urn:isbn:978-0-441-47812-5</dc:identifier>
			<dc:subject>Science Fiction</dc:subject>
			<dc:description>&lt;p&gt;Winter &amp;amp; ice.&lt;/p&gt;</dc:description>
			<meta property="belongs-to-collection" id="s">Hainish Cycle</meta>
			<meta refines="#s" property="collection-type">series</meta>
			<meta refines="#s" property="group-position">4</meta>
		</metadata><manifest><item id="img" href="images/c%20over.png" media-type="image/png" properties="cover-image"/></manifest></package>`,
		"OPS/images/c over.png": "PNGDATA",
	})
	m, err := Read(p, "epub")
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "The Left Hand of Darkness" || m.Subtitle != "A Novel" {
		t.Errorf("title = %q / %q", m.Title, m.Subtitle)
	}
	if len(m.Authors) != 1 || m.Authors[0] != "Ursula K. Le Guin" {
		t.Errorf("authors = %v", m.Authors)
	}
	if m.ISBN != "9780441478125" {
		t.Errorf("isbn = %q", m.ISBN)
	}
	if m.Series != "Hainish Cycle" || m.SeriesIndex == nil || *m.SeriesIndex != 4 {
		t.Errorf("series = %q %v", m.Series, m.SeriesIndex)
	}
	if m.Description != "Winter & ice." {
		t.Errorf("description = %q", m.Description)
	}
	if m.CoverRef != "OPS/images/c over.png" {
		t.Errorf("cover ref = %q", m.CoverRef)
	}
	// Not a real PNG, so ReadCover must refuse to serve it as an image.
	if _, _, err := ReadCover(p, "epub", m.CoverRef); err == nil {
		t.Error("non-image cover should be rejected")
	}
}

func TestReadEPUB2Calibre(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	writeZip(t, p, map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="content.opf"/></rootfiles></container>`,
		"content.opf": `<package version="2.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
			<dc:title>Dune</dc:title><dc:creator opf:role="aut">Frank Herbert</dc:creator>
			<meta name="calibre:series" content="Dune"/><meta name="calibre:series_index" content="1.0"/>
			<meta name="cover" content="cov"/></metadata>
			<manifest><item id="cov" href="cover.jpeg" media-type="image/jpeg"/></manifest></package>`,
		"cover.jpeg": "JPEG",
	})
	m, _ := Read(p, "epub")
	if m.Title != "Dune" || m.Series != "Dune" || *m.SeriesIndex != 1 || m.CoverRef != "cover.jpeg" {
		t.Errorf("got %+v", m)
	}
}

func TestFilenameFallback(t *testing.T) {
	m := &Metadata{}
	FillFromFilename(m, "/books/Iain M. Banks - Excession.kepub.epub")
	if m.Title != "Excession" || len(m.Authors) != 1 || m.Authors[0] != "Iain M. Banks" {
		t.Errorf("got %q %v", m.Title, m.Authors)
	}
}

func TestReadFB2(t *testing.T) {
	src := `<?xml version="1.0" encoding="windows-1251"?><FictionBook xmlns:l="http://www.w3.org/1999/xlink"><description><title-info>
		<author><first-name>Arkady</first-name><last-name>Strugatsky</last-name></author>
		<book-title>Roadside Picnic</book-title><sequence name="Noon" number="3"/>
		<coverpage><image l:href="#c.jpg"/></coverpage></title-info></description>
		<binary id="c.jpg" content-type="image/jpeg">SlBFRw==</binary></FictionBook>`
	m, err := readFB2(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Roadside Picnic" || m.Authors[0] != "Arkady Strugatsky" || m.Series != "Noon" || m.CoverRef != "c.jpg" {
		t.Errorf("got %+v", m)
	}
	data, ctype, err := readFB2Binary(strings.NewReader(src), "c.jpg")
	if err != nil || string(data) != "JPEG" || ctype != "image/jpeg" {
		t.Errorf("binary = %q %q %v", data, ctype, err)
	}
}

func TestReadTXTHeader(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pg1342.txt")
	os.WriteFile(p, []byte("The Project Gutenberg eBook\n\nTitle: Pride and Prejudice\n\nAuthor: Jane Austen\n\nLanguage: English\n"), 0o644)
	m, _ := Read(p, "txt")
	if m.Title != "Pride and Prejudice" || m.Authors[0] != "Jane Austen" {
		t.Errorf("got %+v", m)
	}
}

func TestSortHelpers(t *testing.T) {
	if got := SortTitle("The Hobbit"); got != "Hobbit, The" {
		t.Error(got)
	}
	if got := SortName("Ursula K. Le Guin"); got != "Guin, Ursula K. Le" {
		t.Error(got)
	}
}

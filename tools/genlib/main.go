// Command genlib writes a synthetic ebook library for load testing:
//
//	go run ./tools/genlib -n 100000 -out /tmp/biglib
//
// Books are tiny EPUBs (a few KB) spread over author folders, some with
// series metadata and a small cover image, plus some TXT files.
package main

import (
	"archive/zip"
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

var words = strings.Fields(`amber archive autumn beacon bitter bridge candle cinder cobalt crimson
	dawn delta ember echo falcon feather forest frost garden glass harbor hollow iron ivory
	jasper lantern linen marble meadow midnight mirror north oak orchard paper pearl quiet
	raven river salt shadow silver smoke stone summer thistle tide timber velvet willow winter`)
var first = strings.Fields(`Ada Ben Clara Dmitri Elena Farid Grace Hiro Ines Jonas Kira Leo Maya Nils Omar Priya Quinn Rosa Sven Tara Uma Victor Wren Yusuf Zoe`)
var last = strings.Fields(`Abbott Bauer Castillo Dubois Eriksen Fontaine Gallo Hayes Ivanova Jensen Kowalski Larsen Moreau Novak Okafor Petrov Quist Romero Silva Tanaka Ueda Varga Weber Xu Yilmaz Zhou`)

func title(r *rand.Rand) string {
	n := 1 + r.IntN(4)
	var t []string
	for range n {
		w := words[r.IntN(len(words))]
		t = append(t, strings.ToUpper(w[:1])+w[1:])
	}
	if r.IntN(4) == 0 {
		return "The " + strings.Join(t, " ")
	}
	return strings.Join(t, " ")
}

func main() {
	n := flag.Int("n", 10000, "number of books")
	out := flag.String("out", "./biglib", "output folder")
	flag.Parse()
	r := rand.New(rand.NewPCG(1, 2))

	var cover bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 60, 90))
	for y := range 90 {
		for x := range 60 {
			img.Set(x, y, color.RGBA{uint8(x * 4), uint8(y * 2), 120, 255})
		}
	}
	jpeg.Encode(&cover, img, nil)

	for i := range *n {
		author := first[r.IntN(len(first))] + " " + last[r.IntN(len(last))]
		dir := filepath.Join(*out, author[:1], author)
		os.MkdirAll(dir, 0o755)
		t := fmt.Sprintf("%s %d", title(r), i)
		if i%20 == 0 {
			txt := fmt.Sprintf("Title: %s\nAuthor: %s\n\nCHAPTER I\n\nSome text.\n\nCHAPTER II\n\nMore text.\n", t, author)
			os.WriteFile(filepath.Join(dir, t+".txt"), []byte(txt), 0o644)
			continue
		}
		series := ""
		if i%5 == 0 {
			series = fmt.Sprintf(`<meta name="calibre:series" content="%s Saga"/><meta name="calibre:series_index" content="%d"/>`, words[i%len(words)], 1+i%7)
		}
		withCover := i%3 != 0
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		m, _ := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
		m.Write([]byte("application/epub+zip"))
		w, _ := zw.Create("META-INF/container.xml")
		w.Write([]byte(`<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
		manifest := `<item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`
		if withCover {
			manifest += `<item id="cover" href="cover.jpg" media-type="image/jpeg" properties="cover-image"/>`
			w, _ = zw.Create("cover.jpg")
			w.Write(cover.Bytes())
		}
		w, _ = zw.Create("content.opf")
		fmt.Fprintf(w, `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="id">gen-%d</dc:identifier><dc:title>%s</dc:title><dc:creator>%s</dc:creator><dc:language>en</dc:language>
<dc:subject>%s</dc:subject><dc:description>A generated book about %s.</dc:description>%s</metadata>
<manifest>%s</manifest><spine><itemref idref="c1"/></spine></package>`, i, t, author, words[r.IntN(len(words))], strings.ToLower(t), series, manifest)
		w, _ = zw.Create("nav.xhtml")
		w.Write([]byte(`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="c1.xhtml">One</a></li></ol></nav></body></html>`))
		w, _ = zw.Create("c1.xhtml")
		fmt.Fprintf(w, `<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>%s</h1><p>Hello.</p></body></html>`, t)
		zw.Close()
		if err := os.WriteFile(filepath.Join(dir, t+".epub"), buf.Bytes(), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

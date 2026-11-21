package txtepub

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestSplitChapters(t *testing.T) {
	text := "Preface text.\n\nCHAPTER I\n\nIt was a dark\nand stormy night.\n\nSecond para.\n\nCHAPTER II\n\nThe end."
	ch := split(text)
	if len(ch) != 3 || ch[1].Title != "CHAPTER I" || ch[2].Title != "CHAPTER II" {
		t.Fatalf("chapters = %+v", ch)
	}
	if ch[1].Paras[0] != "It was a dark and stormy night." {
		t.Errorf("hard-wrapped lines should join: %q", ch[1].Paras[0])
	}
}

func TestDecodeLatin1(t *testing.T) {
	if got := Decode([]byte("caf\xe9")); got != "café" {
		t.Errorf("got %q", got)
	}
}

func TestConvertIsValidZip(t *testing.T) {
	var buf bytes.Buffer
	if err := Convert(&buf, "Hello <world> & friends", "T & T", "A", ""); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if zr.File[0].Name != "mimetype" || zr.File[0].Method != zip.Store {
		t.Error("mimetype must be first and stored")
	}
	for _, f := range zr.File {
		if f.Name == "OEBPS/c0001.xhtml" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			if !strings.Contains(string(b), "Hello &lt;world&gt; &amp; friends") {
				t.Errorf("text not escaped: %s", b)
			}
		}
	}
}

func TestConvertParts(t *testing.T) {
	var buf bytes.Buffer
	err := ConvertParts(&buf, []Part{
		{Title: "Start", Text: "It began.\n\nThen more."},
		{Title: "Middle", Text: "Chapter 1\n\nOne.\n\nChapter 2\n\nTwo."},
	}, "Book", "Me", "")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var nav string
	for _, f := range zr.File {
		if f.Name == "OEBPS/nav.xhtml" {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			nav = string(b)
		}
	}
	for _, want := range []string{">Start<", ">Chapter 1<", ">Chapter 2<"} {
		if !strings.Contains(nav, want) {
			t.Errorf("nav missing %s:\n%s", want, nav)
		}
	}
}

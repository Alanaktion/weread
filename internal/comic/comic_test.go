package comic

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

// rar5 builds a minimal RAR 5 archive with stored (uncompressed) files,
// enough to test reading CBR files without a rar tool.
func rar5(files map[string][]byte, order []string) []byte {
	vint := func(b *bytes.Buffer, v uint64) {
		for v >= 0x80 {
			b.WriteByte(byte(v) | 0x80)
			v >>= 7
		}
		b.WriteByte(byte(v))
	}
	var out bytes.Buffer
	out.Write([]byte{0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x01, 0x00})
	header := func(body []byte) {
		var sz bytes.Buffer
		vint(&sz, uint64(len(body)))
		crc := crc32.NewIEEE()
		crc.Write(sz.Bytes())
		crc.Write(body)
		binary.Write(&out, binary.LittleEndian, crc.Sum32())
		out.Write(sz.Bytes())
		out.Write(body)
	}
	var h bytes.Buffer
	vint(&h, 1) // main archive header
	vint(&h, 0)
	vint(&h, 0)
	header(h.Bytes())
	for _, name := range order {
		data := files[name]
		h.Reset()
		vint(&h, 2)   // file header
		vint(&h, 0x2) // has data area
		vint(&h, uint64(len(data)))
		vint(&h, 0x4) // file flags: data CRC32 present
		vint(&h, uint64(len(data)))
		vint(&h, 0x20) // attributes
		binary.Write(&h, binary.LittleEndian, crc32.ChecksumIEEE(data))
		vint(&h, 0) // stored
		vint(&h, 1) // unix
		vint(&h, uint64(len(name)))
		h.WriteString(name)
		header(h.Bytes())
		out.Write(data)
	}
	h.Reset()
	vint(&h, 5) // end of archive
	vint(&h, 0)
	vint(&h, 0)
	header(h.Bytes())
	return out.Bytes()
}

var png1 = []byte("\x89PNG\r\n\x1a\n" + "page one")
var png2 = []byte("\x89PNG\r\n\x1a\n" + "page two")

func TestArchivesAndFolders(t *testing.T) {
	dir := t.TempDir()
	info := []byte(`<?xml version="1.0"?><ComicInfo><Title>T</Title><Manga>YesAndRightToLeft</Manga></ComicInfo>`)

	cbr := filepath.Join(dir, "a.cbr")
	os.WriteFile(cbr, rar5(map[string][]byte{"10.png": png2, "2.png": png1, "ComicInfo.xml": info, "notes.txt": []byte("x")},
		[]string{"10.png", "2.png", "ComicInfo.xml", "notes.txt"}), 0o644)

	cbz := filepath.Join(dir, "a.cbz")
	var zb bytes.Buffer
	z := zip.NewWriter(&zb)
	for _, f := range []struct {
		name string
		data []byte
	}{{"10.png", png2}, {"2.png", png1}, {"__MACOSX/._2.png", png1}, {"ComicInfo.xml", info}} {
		w, _ := z.Create(f.name)
		w.Write(f.data)
	}
	z.Close()
	os.WriteFile(cbz, zb.Bytes(), 0o644)

	folder := filepath.Join(dir, "pages")
	os.Mkdir(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "10.png"), png2, 0o644)
	os.WriteFile(filepath.Join(folder, "2.png"), png1, 0o644)
	os.WriteFile(filepath.Join(folder, ".hidden.png"), png1, 0o644)

	for _, c := range []struct{ path, format string }{{cbr, CBR}, {cbz, CBZ}, {folder, Dir}} {
		pages, err := Pages(c.path, c.format)
		if err != nil || len(pages) != 2 || pages[0] != "2.png" || pages[1] != "10.png" {
			t.Fatalf("%s pages: %v %v", c.format, pages, err)
		}
		data, ctype, err := ReadPage(c.path, c.format, pages[1])
		if err != nil || ctype != "image/png" || !bytes.Equal(data, png2) {
			t.Fatalf("%s page: %q %s %v", c.format, data, ctype, err)
		}
		in, err := ReadInfo(c.path, c.format)
		if err != nil || in.Pages != 2 || in.Cover != "2.png" {
			t.Fatalf("%s info: %+v %v", c.format, in, err)
		}
		if c.format != Dir && (in.Title != "T" || !in.RightToLeft()) {
			t.Fatalf("%s ComicInfo: %+v", c.format, in)
		}
	}
	if _, _, err := ReadPage(folder, Dir, "../a.cbz"); err == nil {
		t.Fatal("read outside the folder")
	}
}

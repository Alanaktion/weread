package meta

import (
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"

	"golang.org/x/text/encoding/charmap"
)

// ReadMOBI reads metadata from MOBI/AZW/AZW3 (PalmDB) files: the MOBI header
// full name and the EXTH records.
func ReadMOBI(p string) (*Metadata, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readMOBI(f)
}

func readMOBI(f io.ReaderAt) (*Metadata, error) {
	hdr := make([]byte, 78)
	if _, err := f.ReadAt(hdr, 0); err != nil {
		return nil, err
	}
	if string(hdr[60:68]) != "BOOKMOBI" {
		return nil, errors.New("mobi: not a MOBI file")
	}
	n := int(binary.BigEndian.Uint16(hdr[76:78]))
	if n == 0 {
		return nil, errors.New("mobi: no records")
	}
	offs := make([]byte, 8*n)
	if _, err := f.ReadAt(offs, 78); err != nil {
		return nil, err
	}
	recOff := func(i int) int64 { return int64(binary.BigEndian.Uint32(offs[8*i:])) }
	readRec := func(i int) ([]byte, error) {
		if i < 0 || i >= n {
			return nil, errors.New("mobi: record out of range")
		}
		start := recOff(i)
		var end int64
		if i+1 < n {
			end = recOff(i + 1)
		} else if s, ok := f.(interface{ Stat() (os.FileInfo, error) }); ok {
			fi, err := s.Stat()
			if err != nil {
				return nil, err
			}
			end = fi.Size()
		} else {
			end = start + maxCoverSize
		}
		if end < start || end-start > maxCoverSize {
			return nil, errors.New("mobi: bad record size")
		}
		buf := make([]byte, end-start)
		k, err := f.ReadAt(buf, start)
		if err != nil && err != io.EOF {
			return nil, err
		}
		return buf[:k], nil
	}
	r0, err := readRec(0)
	if err != nil {
		return nil, err
	}
	if len(r0) < 132 || string(r0[16:20]) != "MOBI" {
		return nil, errors.New("mobi: missing MOBI header")
	}
	u32 := func(b []byte, o int) int { return int(binary.BigEndian.Uint32(b[o:])) }
	headerLen := u32(r0, 20)
	encoding := u32(r0, 28)
	decode := func(b []byte) string {
		if encoding == 1252 {
			s, _ := charmap.Windows1252.NewDecoder().Bytes(b)
			return strings.TrimSpace(string(s))
		}
		return strings.TrimSpace(strings.ToValidUTF8(string(b), ""))
	}
	m := &Metadata{}
	nameOff, nameLen := u32(r0, 84), u32(r0, 88)
	if nameOff+nameLen <= len(r0) {
		m.Title = decode(r0[nameOff : nameOff+nameLen])
	}
	firstImage := u32(r0, 108)
	coverOffset := -1
	if u32(r0, 128)&0x40 != 0 {
		e := 16 + headerLen
		if e+12 <= len(r0) && string(r0[e:e+4]) == "EXTH" {
			count := u32(r0, e+8)
			pos := e + 12
			for i := 0; i < count && pos+8 <= len(r0); i++ {
				typ, l := u32(r0, pos), u32(r0, pos+4)
				if l < 8 || pos+l > len(r0) {
					break
				}
				data := r0[pos+8 : pos+l]
				switch typ {
				case 100:
					m.Authors = append(m.Authors, decode(data))
				case 101:
					m.Publisher = decode(data)
				case 103:
					m.Description = decode(data)
				case 104:
					m.ISBN = normalizeISBN(decode(data))
				case 105:
					m.Subjects = append(m.Subjects, decode(data))
				case 106:
					m.Published = decode(data)
				case 503:
					m.Title = decode(data)
				case 524:
					m.Language = decode(data)
				case 201:
					if len(data) >= 4 {
						coverOffset = u32(data, 0)
					}
				}
				pos += l
			}
		}
	}
	m.Authors = dedupe(m.Authors)
	m.Subjects = dedupe(m.Subjects)
	if coverOffset >= 0 && firstImage > 0 && firstImage != 0xFFFFFFFF {
		if img, err := readRec(firstImage + coverOffset); err == nil {
			if ct := http.DetectContentType(img); strings.HasPrefix(ct, "image/") {
				m.Cover, m.CoverType = img, ct
			}
		}
	}
	return m, nil
}

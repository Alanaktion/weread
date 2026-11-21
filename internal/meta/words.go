package meta

import (
	"archive/zip"
	"bufio"
	"io"
	"os"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// wordCounter counts words in a byte stream, written in chunks. With markup
// set it skips tags, entities and the contents of elements that hold no
// reading text (head, script, style, FB2 binary). Runs of letters or digits
// count as one word; CJK characters, written without spaces, count one each.
type wordCounter struct {
	markup bool
	words  int
	bytes  int

	carry   []byte // incomplete UTF-8 sequence from the previous chunk
	inWord  bool
	inTag   bool
	inEnt   bool
	tagName []byte
	nameEnd bool
	selfEnd bool // last byte inside the tag was '/', as in <script/>
	skip    int  // depth inside skipped elements
}

// skipElems hold no reading text. "description" is FB2's metadata header.
var skipElems = map[string]bool{"head": true, "script": true, "style": true, "binary": true, "description": true}

func (c *wordCounter) Write(p []byte) (int, error) {
	n := len(p)
	c.bytes += n
	if len(c.carry) > 0 {
		p = append(c.carry, p...)
		c.carry = nil
	}
	for len(p) > 0 {
		b := p[0]
		if b < utf8.RuneSelf {
			c.ascii(b)
			p = p[1:]
			continue
		}
		if !utf8.FullRune(p) {
			c.carry = append([]byte(nil), p...)
			break
		}
		r, size := utf8.DecodeRune(p)
		p = p[size:]
		if c.inTag || c.inEnt || c.skip > 0 {
			continue
		}
		switch {
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			c.words++
			c.inWord = false
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
			if !c.inWord {
				c.words++
				c.inWord = true
			}
		case r == '’': // curly apostrophe inside a word ("don’t")
		default:
			c.inWord = false
		}
	}
	return n, nil
}

func (c *wordCounter) ascii(b byte) {
	if c.markup {
		switch {
		case c.inTag:
			if b == '>' {
				c.inTag = false
				c.endTag()
				return
			}
			c.selfEnd = b == '/'
			if !c.nameEnd {
				if b == ' ' || b == '\t' || b == '\n' || b == '\r' || (b == '/' && len(c.tagName) > 0) {
					c.nameEnd = true
				} else if len(c.tagName) < 16 {
					c.tagName = append(c.tagName, b|0x20) // lower-case ASCII
				}
			}
			return
		case c.inEnt:
			if b == ';' || !(b == '#' || isAlnum(b)) {
				c.inEnt = false
			}
			return
		case b == '<':
			c.inTag, c.nameEnd, c.tagName, c.inWord = true, false, c.tagName[:0], false
			return
		case b == '&':
			c.inEnt, c.inWord = true, false
			return
		}
	}
	if c.skip > 0 {
		return
	}
	if isAlnum(b) || (b == '\'' && c.inWord) {
		if !c.inWord {
			c.words++
			c.inWord = true
		}
		return
	}
	c.inWord = false
}

func (c *wordCounter) endTag() {
	name := string(c.tagName)
	closing := strings.HasPrefix(name, "/")
	name = strings.TrimPrefix(name, "/")
	if i := strings.IndexByte(name, ':'); i >= 0 { // namespaced, e.g. <fb:binary>
		name = name[i+1:]
	}
	switch {
	case !skipElems[name]:
	case closing:
		if c.skip > 0 {
			c.skip--
		}
	case !c.selfEnd:
		c.skip++
	}
}

func isAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

const wordSample = 64 << 10

// estimateEPUBWords inflates a sample of the book's largest text document
// and scales its words-per-byte to the uncompressed size of all text
// documents. Sizes come from the zip directory, so nothing else is read.
func estimateEPUBWords(z *zip.Reader, opfPath string, items []manifestItem) int {
	byName := make(map[string]*zip.File, len(z.File))
	for _, f := range z.File {
		byName[strings.ToLower(f.Name)] = f
	}
	var total uint64
	var largest *zip.File
	for _, it := range items {
		if it.MediaType != "application/xhtml+xml" && it.MediaType != "text/html" {
			continue
		}
		f := byName[strings.ToLower(path.Join(path.Dir(opfPath), unescapeHref(it.Href)))]
		if f == nil {
			continue
		}
		total += f.UncompressedSize64
		if largest == nil || f.UncompressedSize64 > largest.UncompressedSize64 {
			largest = f
		}
	}
	if largest == nil || total == 0 {
		return 0
	}
	rc, err := largest.Open()
	if err != nil {
		return 0
	}
	defer rc.Close()
	c := &wordCounter{markup: true}
	io.Copy(c, io.LimitReader(rc, wordSample))
	if c.bytes == 0 {
		return 0
	}
	return int(float64(c.words) / float64(c.bytes) * float64(total))
}

// estimateTextWords counts a sample of a plain or marked-up file's words
// and scales by its size (exact when the file fits in the sample).
func estimateTextWords(sample []byte, size int64, markup bool) int {
	if len(sample) == 0 {
		return 0
	}
	c := &wordCounter{markup: markup}
	c.Write(sample)
	if int64(len(sample)) >= size {
		return c.words
	}
	return int(float64(c.words) / float64(len(sample)) * float64(size))
}

// countFB2Words counts an FB2 file's words exactly, skipping embedded
// images. FB2 files are small, so streaming the whole file is cheap.
func countFB2Words(p string) int {
	f, err := os.Open(p)
	if err != nil {
		return 0
	}
	defer f.Close()
	c := &wordCounter{markup: true}
	io.Copy(c, bufio.NewReaderSize(f, 64<<10))
	return c.words
}

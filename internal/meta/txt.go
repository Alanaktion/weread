package meta

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"strings"
)

// ReadTXT picks up "Title:" / "Author:" / "Language:" header lines, as found
// in Project Gutenberg and similar plain-text books, from the top of a file.
func ReadTXT(p string) (*Metadata, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m := &Metadata{}
	sample, _ := io.ReadAll(io.LimitReader(f, wordSample))
	if fi, err := f.Stat(); err == nil {
		m.Words = estimateTextWords(sample, fi.Size(), false)
	}
	sc := bufio.NewScanner(bytes.NewReader(sample[:min(len(sample), 16<<10)]))
	for i := 0; sc.Scan() && i < 80; i++ {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\xEF\xBB\xBF"))
		key, val, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(val) == "" {
			continue
		}
		val = strings.TrimSpace(val)
		switch strings.ToLower(key) {
		case "title":
			if m.Title == "" {
				m.Title = val
			}
		case "author":
			if len(m.Authors) == 0 {
				m.Authors = []string{val}
			}
		case "language":
			if m.Language == "" && len(val) < 20 {
				m.Language = val
			}
		}
	}
	return m, nil
}

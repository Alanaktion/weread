package meta

import (
	"strconv"
	"strings"

	"github.com/Alanaktion/weread/internal/comic"
)

// ReadComic reads a comic archive or image folder: page count, the first
// page as the cover, and ComicInfo.xml details when present.
func ReadComic(path, format string) (*Metadata, error) {
	info, err := comic.ReadInfo(path, format)
	if err != nil {
		return nil, err
	}
	m := &Metadata{
		Title:       strings.TrimSpace(info.Title),
		Series:      strings.TrimSpace(info.Series),
		Description: info.Summary,
		Publisher:   strings.TrimSpace(info.Publisher),
		Language:    strings.TrimSpace(info.LanguageISO),
		CoverRef:    info.Cover,
		Pages:       info.Pages,
	}
	if info.RightToLeft() {
		m.Direction = "rtl"
	}
	for _, s := range []string{info.Writer, info.Penciller} {
		for _, a := range strings.Split(s, ",") {
			if a = strings.TrimSpace(a); a != "" {
				m.Authors = append(m.Authors, a)
			}
		}
	}
	m.Authors = dedupe(m.Authors)
	if m.Series != "" {
		if f, err := strconv.ParseFloat(strings.TrimSpace(info.Number), 64); err == nil {
			m.SeriesIndex = &f
		} else if f, err := strconv.ParseFloat(strings.TrimSpace(info.Volume), 64); err == nil && info.Number == "" {
			m.SeriesIndex = &f
		}
	}
	if info.Year > 0 {
		m.Published = strconv.Itoa(info.Year)
		if info.Month >= 1 && info.Month <= 12 {
			m.Published += "-" + leftPad(info.Month)
		}
	}
	for _, s := range []string{info.Genre, info.Tags} {
		for _, t := range strings.Split(s, ",") {
			m.Subjects = append(m.Subjects, strings.TrimSpace(t))
		}
	}
	m.Subjects = dedupe(m.Subjects)
	return m, nil
}

func leftPad(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

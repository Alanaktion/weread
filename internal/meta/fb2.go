package meta

import (
	"encoding/base64"
	"encoding/xml"
	"io"
	"os"
	"strconv"
	"strings"
)

type fb2Author struct {
	First    string `xml:"first-name"`
	Middle   string `xml:"middle-name"`
	Last     string `xml:"last-name"`
	Nickname string `xml:"nickname"`
}

func (a fb2Author) name() string {
	n := strings.Join(strings.Fields(a.First+" "+a.Middle+" "+a.Last), " ")
	if n == "" {
		n = strings.TrimSpace(a.Nickname)
	}
	return n
}

type fb2Inner struct {
	Inner string `xml:",innerxml"`
}

func ReadFB2(p string) (*Metadata, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readFB2(f)
}

func readFB2(r io.Reader) (*Metadata, error) {
	var doc struct {
		Description struct {
			TitleInfo struct {
				Title      string      `xml:"book-title"`
				Authors    []fb2Author `xml:"author"`
				Genres     []string    `xml:"genre"`
				Annotation fb2Inner    `xml:"annotation"`
				Lang       string      `xml:"lang"`
				Date       string      `xml:"date"`
				Sequence   []struct {
					Name   string `xml:"name,attr"`
					Number string `xml:"number,attr"`
				} `xml:"sequence"`
				Cover struct {
					Images []struct {
						Attrs []xml.Attr `xml:",any,attr"`
					} `xml:"image"`
				} `xml:"coverpage"`
			} `xml:"title-info"`
			PublishInfo struct {
				Publisher string `xml:"publisher"`
				Year      string `xml:"year"`
				ISBN      string `xml:"isbn"`
			} `xml:"publish-info"`
		} `xml:"description"`
		Binaries []struct {
			ID          string `xml:"id,attr"`
			ContentType string `xml:"content-type,attr"`
			Data        string `xml:",chardata"`
		} `xml:"binary"`
	}
	dec := xml.NewDecoder(io.LimitReader(r, 200<<20))
	dec.Strict = false
	dec.CharsetReader = charsetReader
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	ti := doc.Description.TitleInfo
	m := &Metadata{
		Title:       strings.TrimSpace(ti.Title),
		Description: ti.Annotation.Inner,
		Language:    strings.TrimSpace(ti.Lang),
		Publisher:   strings.TrimSpace(doc.Description.PublishInfo.Publisher),
		Published:   strings.TrimSpace(doc.Description.PublishInfo.Year),
		ISBN:        normalizeISBN(doc.Description.PublishInfo.ISBN),
		Subjects:    dedupe(ti.Genres),
	}
	if m.Published == "" {
		m.Published = strings.TrimSpace(ti.Date)
	}
	for _, a := range ti.Authors {
		m.Authors = append(m.Authors, a.name())
	}
	m.Authors = dedupe(m.Authors)
	if len(ti.Sequence) > 0 {
		m.Series = strings.TrimSpace(ti.Sequence[0].Name)
		if f, err := strconv.ParseFloat(ti.Sequence[0].Number, 64); err == nil {
			m.SeriesIndex = &f
		}
	}
	if len(ti.Cover.Images) > 0 {
		var id string
		for _, a := range ti.Cover.Images[0].Attrs {
			if a.Name.Local == "href" {
				id = strings.TrimPrefix(a.Value, "#")
			}
		}
		for _, b := range doc.Binaries {
			if b.ID == id {
				if data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(b.Data), "")); err == nil {
					m.Cover, m.CoverType = data, b.ContentType
				}
				break
			}
		}
	}
	return m, nil
}

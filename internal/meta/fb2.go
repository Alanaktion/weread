package meta

import (
	"encoding/base64"
	"encoding/xml"
	"errors"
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

type fb2Description struct {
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
}

func fb2Decoder(r io.Reader) *xml.Decoder {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	dec.CharsetReader = charsetReader
	return dec
}

func ReadFB2(p string) (*Metadata, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readFB2(f)
}

// readFB2 decodes only the <description> header and stops, so the (often
// large) body and base64 images are never parsed during a scan.
func readFB2(r io.Reader) (*Metadata, error) {
	dec := fb2Decoder(r)
	var d fb2Description
	found := false
	for !found {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if se, ok := tok.(xml.StartElement); ok {
			switch se.Name.Local {
			case "description":
				if err := dec.DecodeElement(&d, &se); err != nil {
					return nil, err
				}
				found = true
			case "body":
				return nil, errors.New("fb2: no description")
			}
		}
	}
	ti := d.TitleInfo
	m := &Metadata{
		Title:       strings.TrimSpace(ti.Title),
		Description: ti.Annotation.Inner,
		Language:    strings.TrimSpace(ti.Lang),
		Publisher:   strings.TrimSpace(d.PublishInfo.Publisher),
		Published:   strings.TrimSpace(d.PublishInfo.Year),
		ISBN:        normalizeISBN(d.PublishInfo.ISBN),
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
		for _, a := range ti.Cover.Images[0].Attrs {
			if a.Name.Local == "href" {
				m.CoverRef = strings.TrimPrefix(a.Value, "#")
			}
		}
	}
	return m, nil
}

// readFB2Binary streams through the file to the <binary> with the given id.
func readFB2Binary(r io.Reader, id string) ([]byte, string, error) {
	dec := fb2Decoder(r)
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, "", err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "binary" {
			continue
		}
		var bid, ctype string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "id":
				bid = a.Value
			case "content-type":
				ctype = a.Value
			}
		}
		if bid != id {
			dec.Skip()
			continue
		}
		var data string
		if err := dec.DecodeElement(&data, &se); err != nil {
			return nil, "", err
		}
		b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(data), ""))
		return b, ctype, err
	}
}

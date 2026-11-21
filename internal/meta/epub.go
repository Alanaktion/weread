package meta

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"strconv"
	"strings"
)

type opfMeta struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Value   string     `xml:",chardata"`
}

type opfPackage struct {
	Version  string `xml:"version,attr"`
	Metadata struct {
		Items []opfMeta `xml:",any"`
	} `xml:"metadata"`
	Manifest struct {
		Items []manifestItem `xml:"item"`
	} `xml:"manifest"`
}

type manifestItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MediaType  string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}

func attr(m opfMeta, local string) string {
	for _, a := range m.Attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// findZipEntry finds a zip entry by name, tolerating case differences.
func findZipEntry(z *zip.Reader, name string) (int, *zip.File, error) {
	for i, f := range z.File {
		if f.Name == name {
			return i, f, nil
		}
	}
	for i, f := range z.File {
		if strings.EqualFold(f.Name, name) {
			return i, f, nil
		}
	}
	return 0, nil, errors.New("missing " + name)
}

func openZipEntry(z *zip.Reader, name string) (io.ReadCloser, *zip.File, error) {
	_, f, err := findZipEntry(z, name)
	if err != nil {
		return nil, nil, err
	}
	rc, err := f.Open()
	return rc, f, err
}

const maxCoverSize = 20 << 20

func ReadEPUB(p string) (*Metadata, error) {
	zr, err := zip.OpenReader(p)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return readEPUBZip(&zr.Reader)
}

func readEPUBZip(z *zip.Reader) (*Metadata, error) {
	rc, _, err := openZipEntry(z, "META-INF/container.xml")
	if err != nil {
		return nil, err
	}
	var container struct {
		Rootfiles []struct {
			FullPath  string `xml:"full-path,attr"`
			MediaType string `xml:"media-type,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	err = xml.NewDecoder(io.LimitReader(rc, 1<<20)).Decode(&container)
	rc.Close()
	if err != nil {
		return nil, err
	}
	if len(container.Rootfiles) == 0 {
		return nil, errors.New("epub: no rootfile")
	}
	opfPath := container.Rootfiles[0].FullPath
	for _, r := range container.Rootfiles {
		if r.MediaType == "application/oebps-package+xml" {
			opfPath = r.FullPath
			break
		}
	}
	rc, _, err = openZipEntry(z, opfPath)
	if err != nil {
		return nil, err
	}
	var pkg opfPackage
	dec := xml.NewDecoder(io.LimitReader(rc, 8<<20))
	dec.Strict = false
	dec.CharsetReader = charsetReader
	err = dec.Decode(&pkg)
	rc.Close()
	if err != nil {
		return nil, err
	}

	m := &Metadata{}
	// EPUB3 "refines" metadata keyed by the refined element's id.
	refines := map[string]map[string]string{}
	for _, it := range pkg.Metadata.Items {
		if it.XMLName.Local == "meta" {
			if r := strings.TrimPrefix(attr(it, "refines"), "#"); r != "" {
				if refines[r] == nil {
					refines[r] = map[string]string{}
				}
				refines[r][attr(it, "property")] = strings.TrimSpace(it.Value)
			}
		}
	}
	var coverID string
	var titles []opfMeta
	for _, it := range pkg.Metadata.Items {
		v := strings.TrimSpace(it.Value)
		id := attr(it, "id")
		switch it.XMLName.Local {
		case "title":
			titles = append(titles, it)
		case "creator":
			role := attr(it, "role")
			if r, ok := refines[id]["role"]; ok {
				role = r
			}
			if role == "" || role == "aut" {
				m.Authors = append(m.Authors, v)
			}
		case "description":
			if m.Description == "" {
				m.Description = v
			}
		case "language":
			if m.Language == "" {
				m.Language = v
			}
		case "publisher":
			if m.Publisher == "" {
				m.Publisher = v
			}
		case "date":
			if m.Published == "" || attr(it, "event") == "publication" {
				m.Published = v
			}
		case "identifier":
			scheme := strings.ToLower(attr(it, "scheme"))
			if isbn := normalizeISBN(v); isbn != "" && m.ISBN == "" &&
				(scheme == "isbn" || strings.HasPrefix(strings.ToLower(v), "urn:isbn:") || scheme == "") {
				m.ISBN = isbn
			}
		case "subject":
			m.Subjects = append(m.Subjects, v)
		case "meta":
			name, content := attr(it, "name"), attr(it, "content")
			switch name {
			case "cover":
				coverID = content
			case "calibre:series":
				m.Series = content
			case "calibre:series_index":
				if f, err := strconv.ParseFloat(content, 64); err == nil {
					m.SeriesIndex = &f
				}
			}
			if attr(it, "property") == "belongs-to-collection" && m.Series == "" {
				ref := refines[id]
				if t := ref["collection-type"]; t == "" || t == "series" {
					m.Series = v
					if f, err := strconv.ParseFloat(ref["group-position"], 64); err == nil {
						m.SeriesIndex = &f
					}
				}
			}
		}
	}
	for _, t := range titles {
		tt := refines[attr(t, "id")]["title-type"]
		v := strings.TrimSpace(t.Value)
		if tt == "subtitle" && m.Subtitle == "" {
			m.Subtitle = v
		} else if (tt == "" || tt == "main") && m.Title == "" {
			m.Title = v
		}
	}
	if m.Title == "" && len(titles) > 0 {
		m.Title = strings.TrimSpace(titles[0].Value)
	}
	m.Authors = dedupe(m.Authors)
	m.Subjects = dedupe(m.Subjects)

	// Cover: EPUB3 cover-image property, then EPUB2 <meta name="cover">,
	// then any image whose id or href mentions "cover".
	var href, mediaType string
	for _, it := range pkg.Manifest.Items {
		if strings.Contains(" "+it.Properties+" ", " cover-image ") {
			href, mediaType = it.Href, it.MediaType
			break
		}
	}
	if href == "" && coverID != "" {
		for _, it := range pkg.Manifest.Items {
			if it.ID == coverID && strings.HasPrefix(it.MediaType, "image/") {
				href, mediaType = it.Href, it.MediaType
				break
			}
		}
	}
	if href == "" {
		for _, it := range pkg.Manifest.Items {
			if strings.HasPrefix(it.MediaType, "image/") &&
				(strings.Contains(strings.ToLower(it.ID), "cover") || strings.Contains(strings.ToLower(it.Href), "cover")) {
				href, mediaType = it.Href, it.MediaType
				break
			}
		}
	}
	if href != "" {
		full := path.Join(path.Dir(opfPath), unescapeHref(href))
		if _, f, err := findZipEntry(z, full); err == nil {
			m.CoverRef, m.CoverType = f.Name, mediaType
		}
	}
	m.Words = estimateEPUBWords(z, opfPath, pkg.Manifest.Items)
	return m, nil
}

func unescapeHref(h string) string {
	if i := strings.IndexAny(h, "#?"); i >= 0 {
		h = h[:i]
	}
	if u, err := urlPathUnescape(h); err == nil {
		return u
	}
	return h
}

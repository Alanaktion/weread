package api

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Alanaktion/weread/internal/comic"
	"github.com/Alanaktion/weread/internal/store"
)

// OPDS 1.2 catalog at /opds, for e-reader apps (KOReader, Moon+, Thorium,
// Panels...). Apps sign in with HTTP Basic using a WeRead username and
// password; everything is limited to the user's libraries like the web app.
// Book feeds take the same filters as /api/books (q, sort, status,
// favorite, list, library, author, series, tag...).

const (
	opdsNav  = "application/atom+xml;profile=opds-catalog;kind=navigation"
	opdsAcq  = "application/atom+xml;profile=opds-catalog;kind=acquisition"
	opdsPage = 50
)

type atomFeed struct {
	XMLName xml.Name    `xml:"feed"`
	Xmlns   string      `xml:"xmlns,attr"`
	DC      string      `xml:"xmlns:dc,attr"`
	OPDS    string      `xml:"xmlns:opds,attr"`
	OS      string      `xml:"xmlns:opensearch,attr"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Author  *atomAuthor `xml:"author,omitempty"`
	Links   []atomLink  `xml:"link"`
	Total   *int        `xml:"opensearch:totalResults,omitempty"`
	Entries []atomEntry `xml:"entry"`
}

type atomAuthor struct {
	Name string `xml:"name"`
	URI  string `xml:"uri,omitempty"`
}

type atomLink struct {
	Rel   string `xml:"rel,attr,omitempty"`
	Href  string `xml:"href,attr"`
	Type  string `xml:"type,attr,omitempty"`
	Title string `xml:"title,attr,omitempty"`
}

type atomEntry struct {
	ID       string       `xml:"id"`
	Title    string       `xml:"title"`
	Updated  string       `xml:"updated"`
	Authors  []atomAuthor `xml:"author,omitempty"`
	Language string       `xml:"dc:language,omitempty"`
	Issued   string       `xml:"dc:issued,omitempty"`
	Summary  *atomText    `xml:"summary,omitempty"`
	Content  *atomText    `xml:"content,omitempty"`
	Links    []atomLink   `xml:"link"`
}

type atomText struct {
	Type string `xml:"type,attr,omitempty"`
	Text string `xml:",chardata"`
}

func atomTime(s string) string {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return time.Now().UTC().Format(time.RFC3339)
}

func newFeed(id, title, self, kind string) *atomFeed {
	return &atomFeed{
		Xmlns: "http://www.w3.org/2005/Atom", DC: "http://purl.org/dc/terms/",
		OPDS: "http://opds-spec.org/2010/catalog", OS: "http://a9.com/-/spec/opensearch/1.1/",
		ID: id, Title: title, Updated: time.Now().UTC().Format(time.RFC3339),
		Author: &atomAuthor{Name: "WeRead"},
		Links: []atomLink{
			{Rel: "self", Href: self, Type: kind},
			{Rel: "start", Href: "/opds", Type: opdsNav},
			{Rel: "search", Href: "/opds/search.xml", Type: "application/opensearchdescription+xml"},
		},
	}
}

func writeFeed(w http.ResponseWriter, kind string, f *atomFeed) {
	w.Header().Set("Content-Type", kind+";charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Write([]byte(xml.Header))
	enc := xml.NewEncoder(w)
	enc.Indent("", " ")
	enc.Encode(f)
}

func navEntry(id, title, href, kind, summary string) atomEntry {
	e := atomEntry{ID: "urn:weread:" + id, Title: title, Updated: time.Now().UTC().Format(time.RFC3339),
		Links: []atomLink{{Rel: "subsection", Href: href, Type: kind}}}
	if summary != "" {
		e.Content = &atomText{Type: "text", Text: summary}
	}
	return e
}

func (s *Server) opdsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /opds", func(w http.ResponseWriter, r *http.Request) {
		f := newFeed("urn:weread:root", "WeRead", "/opds", opdsNav)
		f.Entries = []atomEntry{
			navEntry("reading", "Continue reading", "/opds/books?status=reading&sort=recent", opdsAcq, "Books you're reading"),
			navEntry("new", "Recently added", "/opds/books?sort=added", opdsAcq, "Newest books first"),
			navEntry("favorites", "Favorites", "/opds/books?favorite=1&sort=favorited", opdsAcq, ""),
			navEntry("lists", "Reading lists", "/opds/lists", opdsNav, ""),
			navEntry("all", "All books", "/opds/books", opdsAcq, "By title"),
		}
		libs, err := s.Store.Libraries(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		if len(libs) > 1 {
			for _, l := range libs {
				f.Entries = append(f.Entries, navEntry(fmt.Sprintf("library:%d", l.ID), l.Name,
					fmt.Sprintf("/opds/books?library=%d", l.ID), opdsAcq, fmt.Sprintf("%d books", l.Books)))
			}
		}
		writeFeed(w, opdsNav, f)
	})
	mux.HandleFunc("GET /opds/lists", func(w http.ResponseWriter, r *http.Request) {
		lists, err := s.Store.Lists(r.Context(), userID(r))
		if err != nil {
			s.fail(w, err)
			return
		}
		f := newFeed("urn:weread:lists", "Reading lists", "/opds/lists", opdsNav)
		for _, l := range lists {
			f.Entries = append(f.Entries, navEntry(fmt.Sprintf("list:%d", l.ID), l.Name,
				fmt.Sprintf("/opds/books?list=%d", l.ID), opdsAcq, l.Description))
		}
		writeFeed(w, opdsNav, f)
	})
	mux.HandleFunc("GET /opds/search.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/opensearchdescription+xml;charset=utf-8")
		fmt.Fprint(w, xml.Header+`<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/">
 <ShortName>WeRead</ShortName>
 <Description>Search your WeRead library</Description>
 <InputEncoding>UTF-8</InputEncoding>
 <OutputEncoding>UTF-8</OutputEncoding>
 <Url type="`+opdsAcq+`" template="/opds/books?q={searchTerms}&amp;sort=relevance"/>
</OpenSearchDescription>
`)
	})
	mux.HandleFunc("GET /opds/books", s.opdsBooks)
}

func (s *Server) opdsBooks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := store.ParseListParams(q)
	page, _ := strconv.Atoi(q.Get("page"))
	page = max(page, 1)
	p.Limit, p.Offset, p.WithTotal = opdsPage, (page-1)*opdsPage, true
	books, total, err := s.Store.ListBooks(r.Context(), userID(r), p)
	if err != nil {
		s.fail(w, err)
		return
	}
	title := "Books"
	switch {
	case q.Get("q") != "":
		title = "Search: " + q.Get("q")
	case q.Get("status") == "reading":
		title = "Continue reading"
	case q.Get("sort") == "added":
		title = "Recently added"
	case q.Get("favorite") != "":
		title = "Favorites"
	case p.ListID > 0:
		if l, err := s.Store.GetList(r.Context(), userID(r), p.ListID); err == nil {
			title = l.Name
		}
	case p.Library > 0:
		if libs, err := s.Store.Libraries(r.Context()); err == nil {
			for _, l := range libs {
				if l.ID == p.Library {
					title = l.Name
				}
			}
		}
	}
	pageURL := func(n int) string {
		v := url.Values{}
		for k, vs := range q {
			v[k] = vs
		}
		v.Del("page")
		if n > 1 {
			v.Set("page", strconv.Itoa(n))
		}
		if e := v.Encode(); e != "" {
			return "/opds/books?" + e
		}
		return "/opds/books"
	}
	f := newFeed("urn:weread:books:"+q.Encode(), title, pageURL(page), opdsAcq)
	f.Total = &total
	if page > 1 {
		f.Links = append(f.Links, atomLink{Rel: "previous", Href: pageURL(page - 1), Type: opdsAcq})
	}
	if page*opdsPage < total {
		f.Links = append(f.Links, atomLink{Rel: "next", Href: pageURL(page + 1), Type: opdsAcq})
	}
	for _, b := range books {
		e, err := s.opdsEntry(r, b)
		if err != nil {
			s.fail(w, err)
			return
		}
		f.Entries = append(f.Entries, e)
	}
	writeFeed(w, opdsAcq, f)
}

func (s *Server) opdsEntry(r *http.Request, b *store.Book) (atomEntry, error) {
	e := atomEntry{ID: fmt.Sprintf("urn:weread:book:%d", b.ID), Title: b.Title, Updated: atomTime(b.UpdatedAt)}
	for _, a := range b.Authors {
		e.Authors = append(e.Authors, atomAuthor{Name: a.Name, URI: fmt.Sprintf("/opds/books?author=%d", a.ID)})
	}
	if b.Series != nil {
		label := b.Series.Name
		if b.Series.Index != nil {
			label += fmt.Sprintf(" #%g", *b.Series.Index)
		}
		e.Summary = &atomText{Type: "text", Text: label}
	}
	if b.HasCover {
		v := url.QueryEscape(b.UpdatedAt)
		e.Links = append(e.Links,
			atomLink{Rel: "http://opds-spec.org/image", Href: fmt.Sprintf("/api/books/%d/cover?v=%s", b.ID, v), Type: "image/jpeg"},
			atomLink{Rel: "http://opds-spec.org/image/thumbnail", Href: fmt.Sprintf("/api/books/%d/cover?w=200&v=%s", b.ID, v), Type: "image/webp"})
	}
	files, err := s.Store.BookFiles(r.Context(), b.ID)
	if err != nil {
		return e, err
	}
	for _, f := range files {
		switch {
		case f.Format == comic.Dir:
			continue // a folder of images isn't one file
		case f.Part > 0 || f.Format == "txt":
			// Combined books and plain text: the EPUB the web reader uses.
			e.Links = append(e.Links, atomLink{Rel: "http://opds-spec.org/acquisition",
				Href: fmt.Sprintf("/api/books/%d/files/%d/read", b.ID, f.ID), Type: contentTypes["epub"], Title: "EPUB"})
			if f.Part > 0 {
				return e, nil // one link for the whole combined book
			}
		}
		e.Links = append(e.Links, atomLink{Rel: "http://opds-spec.org/acquisition",
			Href: fmt.Sprintf("/api/books/%d/files/%d?download", b.ID, f.ID), Type: contentTypes[f.Format]})
	}
	return e, nil
}

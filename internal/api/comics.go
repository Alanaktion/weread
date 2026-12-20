package api

import (
	"fmt"
	"hash/crc32"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Alanaktion/weread/internal/comic"
)

func pageCount(full, format string) int {
	pages, _ := comic.Pages(full, format)
	return len(pages)
}

// comicRoutes: the comic reader's manifest and pages, read one at a time
// out of the archive or folder.
func (s *Server) comicRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/books/{id}/comic", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		c, err := s.Store.Comic(r.Context(), id, pageCount)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, c)
	})
	mux.HandleFunc("GET /api/books/{id}/pages/{n}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		n, err := strconv.Atoi(r.PathValue("n"))
		if !ok || err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "bad page")
			return
		}
		c, err := s.Store.Comic(r.Context(), id, pageCount)
		if err != nil {
			s.fail(w, err)
			return
		}
		ch, i, ok := c.Page(n)
		if !ok {
			writeError(w, http.StatusNotFound, "no such page")
			return
		}
		full := filepath.Join(c.Root, filepath.FromSlash(ch.Path))
		if rel, err := filepath.Rel(c.Root, full); err != nil || strings.HasPrefix(rel, "..") {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		pages, err := comic.Pages(full, ch.Format)
		if err != nil {
			s.fail(w, err)
			return
		}
		if i >= len(pages) {
			// The chapter changed on disk since it was indexed.
			writeError(w, http.StatusNotFound, "no such page")
			return
		}
		etag := fmt.Sprintf(`"p%d-%d-%d-%x"`, id, ch.FileID, len(pages), crc32.ChecksumIEEE([]byte(pages[i])))
		w.Header().Set("ETag", etag)
		// Clients add ?v=<book updatedAt>, so pages can be cached for long.
		w.Header().Set("Cache-Control", "private, max-age=604800")
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		data, ctype, err := comic.ReadPage(full, ch.Format, pages[i])
		if err != nil {
			s.Log.Debug("page", "book", id, "page", n, "err", err)
			writeError(w, http.StatusNotFound, "page could not be read")
			return
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'")
		w.Write(data)
	})
}

// libraryRoutes: the library roots, their types, and how comics in their
// folders are grouped.
func (s *Server) libraryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/libraries", func(w http.ResponseWriter, r *http.Request) {
		libs, err := s.Store.Libraries(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		if a := authOf(r); a.user == nil || !a.user.Admin {
			for i := range libs {
				libs[i].Path = "" // server paths are for admins
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"libraries": libs})
	})
	admin(mux, "PATCH /api/libraries/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		var in struct {
			Name *string `json:"name"`
			Type *string `json:"type"`
		}
		if !decode(w, r, &in) {
			return
		}
		changed, err := s.Store.UpdateLibrary(r.Context(), id, in.Name, in.Type)
		if err != nil {
			s.fail(w, err)
			return
		}
		if changed {
			s.Scanner.Request() // image folders are indexed or not by type
		}
		writeJSON(w, http.StatusOK, map[string]any{"rescan": changed})
	})
	admin(mux, "GET /api/libraries/{id}/layout", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		l, err := s.Store.GetFolderLayout(r.Context(), id, r.URL.Query().Get("folder"))
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, l)
	})
	admin(mux, "PUT /api/libraries/{id}/layout", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		var in struct {
			Folder string `json:"folder"`
			Mode   string `json:"mode"` // "" clears the folder's own setting
		}
		if !decode(w, r, &in) {
			return
		}
		if err := s.Store.SetFolderLayout(r.Context(), id, in.Folder, in.Mode); err != nil {
			s.fail(w, err)
			return
		}
		s.Scanner.Request() // regroup books
		l, err := s.Store.GetFolderLayout(r.Context(), id, in.Folder)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, l)
	})
}

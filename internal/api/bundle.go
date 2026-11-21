package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Alanaktion/weread/internal/store"
	"github.com/Alanaktion/weread/internal/txtepub"
)

// bundleRoutes: combine plain-text books into one, reorder and split back.
func (s *Server) bundleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/books/combine/plan", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			BookIDs []int64 `json:"bookIds"`
			Folder  string  `json:"folder"`
			Library int64   `json:"library"`
		}
		if !decode(w, r, &in) {
			return
		}
		p, err := s.Store.PlanCombine(r.Context(), in.BookIDs, in.Library, in.Folder)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, p)
	})
	mux.HandleFunc("POST /api/books/combine", func(w http.ResponseWriter, r *http.Request) {
		var in store.CombineInput
		if !decode(w, r, &in) {
			return
		}
		id, err := s.Store.Combine(r.Context(), in)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"bookId": id})
	})
	mux.HandleFunc("PUT /api/books/{id}/parts", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		var in struct {
			FileIDs []int64 `json:"fileIds"`
		}
		if !decode(w, r, &in) {
			return
		}
		if err := s.Store.ReorderParts(r.Context(), id, in.FileIDs); err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/books/{id}/split", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		var in struct {
			FileIDs []int64 `json:"fileIds"`
		}
		if !decode(w, r, &in) {
			return
		}
		ids, err := s.Store.Split(r.Context(), id, in.FileIDs)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"bookIds": ids})
	})
}

// readBundle serves a combined book as one EPUB, a chapter or more per
// part, cached until any part, the order or the title changes.
func (s *Server) readBundle(w http.ResponseWriter, r *http.Request, f *store.FileLocation) {
	parts, err := s.Store.BundleParts(r.Context(), f.BookID)
	if err != nil {
		s.fail(w, err)
		return
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00", f.BookTitle, f.BookAuthor, f.Language)
	for _, p := range parts {
		fi, err := os.Stat(p.Path)
		if err != nil {
			continue // a missing part is left out
		}
		fmt.Fprintf(h, "%d:%d:%d:%s\x00", p.FileID, fi.ModTime().UnixNano(), fi.Size(), p.Title)
	}
	dir := filepath.Join(s.CacheDir, "txt")
	cached := filepath.Join(dir, fmt.Sprintf("b%d-%s.epub", f.BookID, hex.EncodeToString(h.Sum(nil)[:8])))
	if _, err := os.Stat(cached); err != nil {
		texts := make([]txtepub.Part, 0, len(parts))
		for _, p := range parts {
			data, err := os.ReadFile(p.Path)
			if err != nil {
				continue
			}
			texts = append(texts, txtepub.Part{Title: p.Title, Text: txtepub.Decode(data)})
		}
		var buf bytes.Buffer
		if err := txtepub.ConvertParts(&buf, texts, f.BookTitle, f.BookAuthor, f.Language); err != nil {
			s.fail(w, err)
			return
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			s.fail(w, err)
			return
		}
		old, _ := filepath.Glob(filepath.Join(dir, fmt.Sprintf("b%d-*.epub", f.BookID)))
		for _, o := range old {
			os.Remove(o)
		}
		tmp := cached + ".tmp"
		if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
			s.fail(w, err)
			return
		}
		if err := os.Rename(tmp, cached); err != nil {
			s.fail(w, err)
			return
		}
	}
	name := strings.NewReplacer("/", "-", "\\", "-").Replace(f.BookTitle) + ".epub"
	s.serveFile(w, r, cached, name, contentTypes["epub"], false)
}

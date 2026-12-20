// Package api serves the JSON API, book files and the embedded web app.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Alanaktion/weread/internal/comic"
	"github.com/Alanaktion/weread/internal/meta"
	"github.com/Alanaktion/weread/internal/scanner"
	"github.com/Alanaktion/weread/internal/store"
	"github.com/Alanaktion/weread/internal/thumbs"
	"github.com/Alanaktion/weread/internal/txtepub"
)

type Server struct {
	Store    *store.Store
	Scanner  *scanner.Scanner
	CacheDir string
	Web      fs.FS // built SPA; may be nil in development
	Log      *slog.Logger

	Auth AuthConfig

	thumbOnce  sync.Once
	thumbCache *thumbs.Cache
	authOnce   sync.Once
	auth       *authState
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/stats", s.stats)
	mux.HandleFunc("GET /api/books", s.listBooks)
	mux.HandleFunc("GET /api/books/{id}", s.getBook)
	mux.HandleFunc("GET /api/books/jump", func(w http.ResponseWriter, r *http.Request) {
		letters, err := s.Store.JumpLetters(r.Context(), userID(r), listParams(r))
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"letters": letters})
	})
	mux.HandleFunc("GET /api/books/{id}/similar", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		books, err := s.Store.Similar(r.Context(), userID(r), id, 18)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"books": books})
	})
	mux.HandleFunc("GET /api/books/{id}/cover", s.cover)
	mux.HandleFunc("GET /api/books/{id}/files/{fileId}", s.downloadFile)
	mux.HandleFunc("GET /api/books/{id}/files/{fileId}/read", s.readFile)
	mux.HandleFunc("PUT /api/books/{id}/progress", s.putProgress)
	mux.HandleFunc("PUT /api/books/{id}/favorite", s.setFavorite(true))
	mux.HandleFunc("DELETE /api/books/{id}/favorite", s.setFavorite(false))
	mux.HandleFunc("GET /api/lists", s.lists)
	mux.HandleFunc("POST /api/lists", s.createList)
	mux.HandleFunc("GET /api/lists/{id}", s.getList)
	mux.HandleFunc("PATCH /api/lists/{id}", s.updateList)
	mux.HandleFunc("DELETE /api/lists/{id}", s.deleteList)
	mux.HandleFunc("POST /api/lists/{id}/books", s.addToList)
	mux.HandleFunc("DELETE /api/lists/{id}/books/{bookId}", s.removeFromList)
	mux.HandleFunc("PUT /api/lists/{id}/books/{bookId}/position", s.moveInList)
	s.browseRoutes(mux)
	s.tagRoutes(mux)
	s.statsRoutes(mux)
	s.organizeRoutes(mux)
	s.ruleRoutes(mux)
	s.bundleRoutes(mux)
	s.comicRoutes(mux)
	s.libraryRoutes(mux)
	s.authRoutes(mux)
	s.opdsRoutes(mux)
	mux.HandleFunc("GET /api/home", func(w http.ResponseWriter, r *http.Request) {
		h, err := s.Store.Home(r.Context(), userID(r))
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, h)
	})
	mux.HandleFunc("GET /api/scan", s.scanStatus)
	mux.HandleFunc("POST /api/scan", adminOnly(s.startScan))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	mux.Handle("/", s.spa())
	app := s.requireAuth(mux)
	kosync := s.kosyncHandler()
	return logRequests(s.Log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/kosync" || strings.HasPrefix(r.URL.Path, "/kosync/") {
			kosync.ServeHTTP(w, r)
			return
		}
		app.ServeHTTP(w, r)
	}))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrInvalid) {
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), store.ErrInvalid.Error()+": "))
		return
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	s.Log.Error("request failed", "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

func queryInt(r *http.Request, name string) int64 {
	v, _ := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
	return v
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	st, err := s.Store.Stats(r.Context(), userID(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func listParams(r *http.Request) store.ListParams { return store.ParseListParams(r.URL.Query()) }

func (s *Server) listBooks(w http.ResponseWriter, r *http.Request) {
	books, total, err := s.Store.ListBooks(r.Context(), userID(r), listParams(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"books": books, "total": total})
}

func (s *Server) getBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	b, err := s.Store.GetBook(r.Context(), userID(r), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// cover streams a book's embedded cover straight out of the book file. There
// is no thumbnail cache and no image processing: the browser caches the
// response (the client adds ?v=<updatedAt>), and books without a cover get a
// generated SVG in the web app instead.
func (s *Server) cover(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	c, err := s.Store.Cover(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	// ?w= asks for a thumbnail, rounded up to one of a few widths and
	// cached on disk; without it the original cover is sent.
	width, _ := strconv.Atoi(r.URL.Query().Get("w"))
	width = thumbs.Snap(width)
	version := fmt.Sprintf("%d-%d-%x", c.Size, c.Mtime, crc32.ChecksumIEEE([]byte(c.Ref)))
	etag := fmt.Sprintf(`"%d-%s-w%d"`, id, version, width)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=604800")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	full := filepath.Join(c.Root, filepath.FromSlash(c.Path))
	if rel, err := filepath.Rel(c.Root, full); err != nil || strings.HasPrefix(rel, "..") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// SVG covers come from book files: never let them run scripts.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	load := func() ([]byte, string, error) { return meta.ReadCover(full, c.Format, c.Ref) }
	if width > 0 {
		p, ctype, err := s.thumbs().Get(id, width, version, load)
		if err == nil {
			w.Header().Set("Content-Type", ctype)
			http.ServeFile(w, r, p)
			return
		}
		s.Log.Debug("cover", "book", id, "err", err)
		writeError(w, http.StatusNotFound, "no cover")
		return
	}
	data, ctype, err := load()
	if err != nil {
		s.Log.Debug("cover", "book", id, "err", err)
		writeError(w, http.StatusNotFound, "no cover")
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Write(data)
}

func (s *Server) thumbs() *thumbs.Cache {
	s.thumbOnce.Do(func() {
		s.thumbCache = &thumbs.Cache{Dir: filepath.Join(s.CacheDir, "thumbs")}
		go os.RemoveAll(filepath.Join(s.CacheDir, "covers")) // JPEG/PNG thumbnails from before WebP
	})
	return s.thumbCache
}

// resolve finds a book file on disk, refusing paths that escape the source root.
func (s *Server) resolve(r *http.Request) (*store.FileLocation, string, error) {
	id, ok1 := pathID(r, "id")
	fid, ok2 := pathID(r, "fileId")
	if !ok1 || !ok2 {
		return nil, "", store.ErrNotFound
	}
	f, err := s.Store.GetFile(r.Context(), id, fid)
	if err != nil {
		return nil, "", err
	}
	full := filepath.Join(f.Root, filepath.FromSlash(f.Path))
	if rel, err := filepath.Rel(f.Root, full); err != nil || strings.HasPrefix(rel, "..") {
		return nil, "", fmt.Errorf("path escapes library: %s", f.Path)
	}
	return f, full, nil
}

var contentTypes = map[string]string{
	"epub": "application/epub+zip",
	"fb2":  "application/x-fictionbook+xml",
	"mobi": "application/x-mobipocket-ebook",
	"azw3": "application/vnd.amazon.ebook",
	"txt":  "text/plain; charset=utf-8",
	"cbz":  "application/vnd.comicbook+zip",
	"cbr":  "application/vnd.comicbook-rar",
}

func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, full, name, ctype string, download bool) {
	f, err := os.Open(full)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	disp := "inline"
	if download {
		disp = "attachment"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	http.ServeContent(w, r, name, fi.ModTime(), f) // handles Range and conditional requests
}

func (s *Server) downloadFile(w http.ResponseWriter, r *http.Request) {
	f, full, err := s.resolve(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if f.Format == comic.Dir {
		writeError(w, http.StatusBadRequest, "a folder of images can't be downloaded as one file")
		return
	}
	s.serveFile(w, r, full, path.Base(f.Path), contentTypes[f.Format], r.URL.Query().Has("download"))
}

// readFile serves the file in a form the browser reader can open. Formats
// the reader handles natively are served as-is; TXT is converted to EPUB.
func (s *Server) readFile(w http.ResponseWriter, r *http.Request) {
	f, full, err := s.resolve(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if f.Part > 0 {
		s.readBundle(w, r, f)
		return
	}
	if f.Format != "txt" {
		s.serveFile(w, r, full, path.Base(f.Path), contentTypes[f.Format], false)
		return
	}
	fi, err := os.Stat(full)
	if err != nil {
		s.fail(w, err)
		return
	}
	cached := filepath.Join(s.CacheDir, "txt", fmt.Sprintf("%d-%d-%d.epub", f.ID, fi.ModTime().Unix(), fi.Size()))
	if _, err := os.Stat(cached); err != nil {
		if err := s.convertTXT(full, cached, f); err != nil {
			s.fail(w, err)
			return
		}
	}
	name := strings.TrimSuffix(path.Base(f.Path), path.Ext(f.Path)) + ".epub"
	s.serveFile(w, r, cached, name, contentTypes["epub"], false)
}

func (s *Server) convertTXT(src, dst string, f *store.FileLocation) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := txtepub.Convert(&buf, txtepub.Decode(data), f.BookTitle, f.BookAuthor, f.Language); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	// Remove older conversions of the same file.
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(dst), fmt.Sprintf("%d-*.epub", f.ID)))
	for _, o := range old {
		os.Remove(o)
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func (s *Server) putProgress(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	var u store.ProgressUpdate
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&u); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	p, err := s.Store.SaveProgress(r.Context(), userID(r), id, u)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.fail(w, err)
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) scanStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Scanner.Status())
}

func (s *Server) startScan(w http.ResponseWriter, r *http.Request) {
	if s.Scanner.Status().Running {
		writeJSON(w, http.StatusAccepted, s.Scanner.Status())
		return
	}
	go s.Scanner.ScanAll(context.Background())
	time.Sleep(50 * time.Millisecond) // let the status flip to running
	writeJSON(w, http.StatusAccepted, s.Scanner.Status())
}

// spa serves the built web app, falling back to index.html for client routes.
func (s *Server) spa() http.Handler {
	if s.Web == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "web app not built: run `npm run build` in web/", http.StatusNotFound)
		})
	}
	files := http.FileServerFS(s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if st, err := fs.Stat(s.Web, p); err != nil || st.IsDir() {
			// Client-side route.
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, s.Web, "index.html")
			return
		}
		if strings.HasPrefix(p, "_app/immutable/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(s int) { w.status = s; w.ResponseWriter.WriteHeader(s) }

func logRequests(log *slog.Logger, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		h.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			log.Debug("http", "method", r.Method, "path", r.URL.Path, "status", sw.status, "took", time.Since(start))
		}
	})
}

func (s *Server) statsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/books/facets", func(w http.ResponseWriter, r *http.Request) {
		f, err := s.Store.Facets(r.Context(), userID(r), listParams(r))
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, f)
	})
	mux.HandleFunc("GET /api/stats/reading", func(w http.ResponseWriter, r *http.Request) {
		st, err := s.Store.ReadingStats(r.Context(), userID(r))
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	})
}

func (s *Server) organizeRoutes(mux *http.ServeMux) {
	admin(mux, "GET /api/books/{id}/details", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		d, err := s.Store.Details(r.Context(), id)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	})
	// PUT edits one book: {"title": "x"} sets an edit, {"title": null}
	// clears it (back to what the file says).
	admin(mux, "PUT /api/books/{id}/details", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		var changes map[string]json.RawMessage
		if !decode(w, r, &changes) {
			return
		}
		if n, err := s.Store.EditBooks(r.Context(), []int64{id}, changes, false); err != nil {
			s.fail(w, err)
			return
		} else if n == 0 {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		d, err := s.Store.Details(r.Context(), id)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	})
	admin(mux, "POST /api/books/edit", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			BookIDs      []int64                    `json:"bookIds"`
			Changes      map[string]json.RawMessage `json:"changes"`
			NumberSeries bool                       `json:"numberSeries"`
		}
		if !decode(w, r, &in) {
			return
		}
		n, err := s.Store.EditBooks(r.Context(), in.BookIDs, in.Changes, in.NumberSeries)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"changed": n})
	})
}

type ruleInput struct {
	Library int64             `json:"library"`
	Folder  string            `json:"folder"`
	Pattern string            `json:"pattern"`
	Mode    string            `json:"mode"`
	Set     map[string]string `json:"set"`
	Tags    []string          `json:"tags"`
	Enabled *bool             `json:"enabled"`
}

func (in ruleInput) rule(id int64) *store.Rule {
	r := &store.Rule{ID: id, SourceID: in.Library, Folder: in.Folder, Pattern: in.Pattern, Mode: in.Mode, Set: in.Set, Tags: in.Tags, Enabled: true}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	return r
}

func (s *Server) ruleRoutes(mux *http.ServeMux) {
	admin(mux, "GET /api/rules", func(w http.ResponseWriter, r *http.Request) {
		rules, err := s.Store.Rules(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
	})
	save := func(w http.ResponseWriter, r *http.Request, id int64) {
		var in ruleInput
		if !decode(w, r, &in) {
			return
		}
		rule, n, err := s.Store.SaveRule(r.Context(), in.rule(id))
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rule": rule, "rebuilt": n})
	}
	admin(mux, "POST /api/rules", func(w http.ResponseWriter, r *http.Request) { save(w, r, 0) })
	admin(mux, "PUT /api/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		save(w, r, id)
	})
	admin(mux, "DELETE /api/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		n, err := s.Store.DeleteRule(r.Context(), id)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rebuilt": n})
	})
	admin(mux, "PUT /api/rules/{id}/position", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		var in struct {
			Position int `json:"position"`
		}
		if !decode(w, r, &in) {
			return
		}
		n, err := s.Store.MoveRule(r.Context(), id, in.Position)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rebuilt": n})
	})
	admin(mux, "GET /api/rules/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.Store.Rebuilding())
	})
	admin(mux, "POST /api/rules/preview", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ruleInput
			ID int64 `json:"id"`
		}
		if !decode(w, r, &in) {
			return
		}
		p, err := s.Store.PreviewRule(r.Context(), in.rule(in.ID), 12)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, p)
	})
	admin(mux, "GET /api/folders", func(w http.ResponseWriter, r *http.Request) {
		parent := r.URL.Query().Get("path")
		lib, _ := strconv.ParseInt(r.URL.Query().Get("library"), 10, 64)
		folders, loose, err := s.Store.Folders(r.Context(), lib, parent)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"path": parent, "folders": folders, "loose": loose})
	})
}

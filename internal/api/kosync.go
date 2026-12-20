package api

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Alanaktion/weread/internal/comic"
	"github.com/Alanaktion/weread/internal/store"
)

// KOReader progress sync, compatible with koreader-sync-server: in
// KOReader, Progress sync → Custom sync server → https://<host>/kosync,
// then log in with your WeRead username and password.
//
// KOReader's own positions are kept exactly as sent, and also copied into
// WeRead's progress as a percentage (comics: as a page), so the web reader
// opens near the same place. Going the other way, WeRead positions are
// handed to KOReader for comics (a page) and EPUBs (the start of the
// chapter, from the CFI's spine step); for other formats KOReader only
// gets its own positions back.

func (s *Server) kosyncHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// KOReader joins the server URL and the API path as typed, so
		// "https://host/kosync/" gives "//users/auth". Clean it up here,
		// before ServeMux would answer with a redirect.
		p := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/kosync"))
		switch {
		case p == "/healthcheck" && r.Method == http.MethodGet:
			kosyncJSON(w, http.StatusOK, map[string]string{"state": "OK"})
		case p == "/users/create" && r.Method == http.MethodPost:
			kosyncJSON(w, http.StatusPaymentRequired, map[string]any{"code": 2002,
				"message": "Accounts are made in WeRead. Use Login with your WeRead username and password."})
		case p == "/users/auth" && r.Method == http.MethodGet:
			if _, ok := s.kosyncUser(w, r); ok {
				kosyncJSON(w, http.StatusOK, map[string]string{"authorized": "OK"})
			}
		case p == "/syncs/progress" && r.Method == http.MethodPut:
			s.kosyncPut(w, r)
		case strings.HasPrefix(p, "/syncs/progress/") && r.Method == http.MethodGet:
			s.kosyncGet(w, r, strings.TrimPrefix(p, "/syncs/progress/"))
		default:
			kosyncJSON(w, http.StatusNotFound, map[string]string{"message": "not found"})
		}
	})
}

func kosyncJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// kosyncUser checks x-auth-user / x-auth-key (the MD5 of the password).
func (s *Server) kosyncUser(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	deny := func() (*http.Request, bool) {
		kosyncJSON(w, http.StatusUnauthorized, map[string]any{"code": 2001, "message": "Unauthorized"})
		return r, false
	}
	name, key := r.Header.Get("x-auth-user"), r.Header.Get("x-auth-key")
	if name == "" || key == "" {
		return deny()
	}
	var u *store.User
	var err error
	if s.Auth.Disabled {
		// No passwords to check: anyone reaching the server is the admin.
		u, err = s.Store.FirstAdmin(r.Context())
	} else {
		u, err = s.checkSyncKey(r, name, key)
	}
	if errors.Is(err, store.ErrBadLogin) {
		return deny()
	} else if err != nil {
		s.fail(w, err)
		return r, false
	}
	ctx := r.Context()
	ctx = store.WithViewer(ctx, s.Store.ViewerFor(ctx, u))
	return r.WithContext(ctx), true
}

func (s *Server) checkSyncKey(r *http.Request, name, key string) (*store.User, error) {
	s.authInit()
	k := sha256.Sum256([]byte("kosync\x00" + name + "\x00" + strings.ToLower(key)))
	s.auth.mu.Lock()
	e, ok := s.auth.basic[k]
	s.auth.mu.Unlock()
	if ok && time.Now().Before(e.expires) {
		return s.Store.GetUser(r.Context(), e.userID)
	}
	if _, allowed := s.loginAllowed(r); !allowed {
		return nil, store.ErrBadLogin
	}
	u, err := s.Store.CheckSyncKey(r.Context(), name, key)
	s.loginResult(r, err == nil)
	if err != nil {
		return nil, err
	}
	s.auth.mu.Lock()
	s.auth.basic[k] = basicEntry{userID: u.ID, expires: time.Now().Add(5 * time.Minute)}
	s.auth.mu.Unlock()
	return u, nil
}

func (s *Server) kosyncPut(w http.ResponseWriter, r *http.Request) {
	r, ok := s.kosyncUser(w, r)
	if !ok {
		return
	}
	var in struct {
		Document   string          `json:"document"`
		Progress   json.RawMessage `json:"progress"`
		Percentage float64         `json:"percentage"`
		Device     string          `json:"device"`
		DeviceID   string          `json:"device_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil || in.Document == "" || len(in.Progress) == 0 {
		kosyncJSON(w, http.StatusBadRequest, map[string]any{"code": 2003, "message": "Invalid request"})
		return
	}
	// progress is an XPointer string for reflowable books and a page
	// number (sometimes sent as a number) for paged ones.
	var progress string
	if json.Unmarshal(in.Progress, &progress) != nil {
		progress = strings.Trim(string(in.Progress), `"`)
	}
	ctx := r.Context()
	uid := store.ViewerFrom(ctx).UserID
	rec := store.KoProgress{Document: strings.ToLower(in.Document), Progress: progress, Percentage: min(max(in.Percentage, 0), 1),
		Device: in.Device, DeviceID: in.DeviceID, Timestamp: time.Now().Unix()}
	if err := s.Store.SaveKoProgress(ctx, uid, rec); err != nil {
		s.fail(w, err)
		return
	}
	if doc, err := s.Store.KoDocument(ctx, rec.Document); err == nil && doc.Part == 0 {
		u := store.ProgressUpdate{BookFileID: &doc.FileID, Percent: &rec.Percentage, Device: koDevice(in.Device)}
		loc := "" // no CFI for this spot: the web reader opens at the percentage
		if doc.Format == comic.CBZ || doc.Format == comic.CBR {
			if n, err := strconv.Atoi(progress); err == nil && n > 0 {
				if start, ok := s.comicStart(r, doc); ok {
					loc = fmt.Sprintf("page:%d", start+n-1)
				}
			}
		}
		u.Locator = &loc
		if rec.Percentage >= 0.9999 {
			// KOReader has no "finished" of its own to send; the last page is it.
			st := "finished"
			u.Status = &st
		}
		if _, err := s.Store.SaveProgress(ctx, uid, doc.BookID, u); err != nil {
			s.Log.Warn("kosync: saving progress", "book", doc.BookID, "err", err)
		}
	}
	kosyncJSON(w, http.StatusOK, map[string]any{"document": rec.Document, "timestamp": rec.Timestamp})
}

func koDevice(d string) string {
	if d == "" {
		return "KOReader"
	}
	return "KOReader (" + d + ")"
}

// comicStart is the book page where a comic file's pages begin.
func (s *Server) comicStart(r *http.Request, doc *store.KoDocument) (int, bool) {
	c, err := s.Store.Comic(r.Context(), doc.BookID, pageCount)
	if err != nil {
		return 0, false
	}
	for _, ch := range c.Chapters {
		if ch.FileID == doc.FileID {
			return ch.Start, true
		}
	}
	return 0, false
}

func (s *Server) kosyncGet(w http.ResponseWriter, r *http.Request, document string) {
	r, ok := s.kosyncUser(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	uid := store.ViewerFrom(ctx).UserID
	document = strings.ToLower(document)
	rec, err := s.Store.GetKoProgress(ctx, uid, document)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.fail(w, err)
		return
	}
	// A newer position from the web reader wins, where it can be turned
	// into something KOReader understands. A push from KOReader updates
	// both in the same second, so KOReader's own record wins those ties.
	if doc, err := s.Store.KoDocument(ctx, document); err == nil && doc.Part == 0 {
		if p, err := s.Store.BookProgress(ctx, uid, doc.BookID); err == nil {
			t, _ := time.Parse(time.RFC3339, p.UpdatedAt)
			if rec == nil || t.Unix() > rec.Timestamp {
				if prog, ok := s.koPosition(r, doc, p); ok {
					rec = &store.KoProgress{Document: document, Progress: prog, Percentage: p.Percent,
						Device: "WeRead", DeviceID: "weread", Timestamp: t.Unix()}
				}
			}
		}
	}
	if rec == nil {
		kosyncJSON(w, http.StatusOK, map[string]any{})
		return
	}
	kosyncJSON(w, http.StatusOK, rec)
}

// koPosition turns a WeRead position into a KOReader one, when possible.
func (s *Server) koPosition(r *http.Request, doc *store.KoDocument, p *store.Progress) (string, bool) {
	if p.BookFileID != nil && *p.BookFileID != doc.FileID {
		return "", false // read in another format; positions don't carry over
	}
	switch {
	case (doc.Format == comic.CBZ || doc.Format == comic.CBR):
		var page int
		if _, err := fmt.Sscanf(p.Locator, "page:%d", &page); err != nil {
			return "", false
		}
		start, ok := s.comicStart(r, doc)
		if !ok {
			return "", false
		}
		c, err := s.Store.Comic(r.Context(), doc.BookID, pageCount)
		if err != nil {
			return "", false
		}
		for _, ch := range c.Chapters {
			if ch.FileID == doc.FileID && page >= start && page < start+max(ch.Pages, 1) {
				return strconv.Itoa(page - start + 1), true
			}
		}
	case doc.Format == "epub":
		if n := cfiSpineIndex(p.Locator); n > 0 {
			return fmt.Sprintf("/body/DocFragment[%d]", n), true
		}
	}
	return "", false
}

var cfiSpine = regexp.MustCompile(`^epubcfi\(/\d+/(\d+)`)

// cfiSpineIndex returns the 1-based spine position an EPUB CFI points
// into: in "epubcfi(/6/14!/4/2)", /14 is the 7th spine item, which
// KOReader calls DocFragment[7]. 0 if it can't tell.
func cfiSpineIndex(cfi string) int {
	m := cfiSpine.FindStringSubmatch(cfi)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	if n < 2 || n%2 != 0 {
		return 0
	}
	return n / 2
}

package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Alanaktion/weread/internal/store"
)

// AuthConfig says how people sign in.
type AuthConfig struct {
	// Disabled turns sign-in off: every request is the first admin. For
	// servers that only you can reach, or that sit behind another login.
	Disabled bool
	// Header, if set, is a request header naming the signed-in user
	// (e.g. Remote-User), set by a reverse proxy that does the login.
	// It is only believed from TrustedProxies. Unknown names become
	// readers with access to every library.
	Header         string
	TrustedProxies []netip.Prefix
}

const sessionCookie = "weread_session"

type authState struct {
	mu        sync.Mutex
	failures  map[string]*loginFailures // by client IP
	basic     map[[32]byte]basicEntry   // verified Basic credentials
	basicSeen time.Time
}

type loginFailures struct {
	n     int
	until time.Time
}

type basicEntry struct {
	userID  int64
	expires time.Time
}

func (s *Server) authInit() {
	s.authOnce.Do(func() {
		s.auth = &authState{failures: map[string]*loginFailures{}, basic: map[[32]byte]basicEntry{}}
	})
}

// clientIP is the direct peer's address (proxies are not trusted for this:
// it's only used to slow down password guessing).
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) fromTrustedProxy(r *http.Request) bool {
	addr, err := netip.ParseAddr(clientIP(r))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, p := range s.Auth.TrustedProxies {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// loginAllowed slows down repeated failed sign-ins from one address: after
// 5 failures each further try waits 2, 4, 8... seconds, up to 5 minutes.
func (s *Server) loginAllowed(r *http.Request) (time.Duration, bool) {
	s.authInit()
	s.auth.mu.Lock()
	defer s.auth.mu.Unlock()
	f := s.auth.failures[clientIP(r)]
	if f == nil || time.Now().After(f.until) {
		return 0, true
	}
	return time.Until(f.until), false
}

func (s *Server) loginResult(r *http.Request, ok bool) {
	s.auth.mu.Lock()
	defer s.auth.mu.Unlock()
	ip := clientIP(r)
	if ok {
		delete(s.auth.failures, ip)
		return
	}
	f := s.auth.failures[ip]
	if f == nil {
		if len(s.auth.failures) > 10000 {
			s.auth.failures = map[string]*loginFailures{}
		}
		f = &loginFailures{}
		s.auth.failures[ip] = f
	}
	f.n++
	if f.n >= 5 {
		f.until = time.Now().Add(min(time.Duration(1<<min(f.n-4, 9))*time.Second, 5*time.Minute))
	}
}

// checkBasic verifies HTTP Basic credentials (OPDS readers use these),
// remembering good ones for a few minutes since bcrypt is slow by design.
func (s *Server) checkBasic(r *http.Request, user, pass string) (*store.User, error) {
	s.authInit()
	key := sha256.Sum256([]byte(user + "\x00" + pass))
	s.auth.mu.Lock()
	e, ok := s.auth.basic[key]
	if time.Since(s.auth.basicSeen) > time.Minute {
		for k, v := range s.auth.basic {
			if time.Now().After(v.expires) {
				delete(s.auth.basic, k)
			}
		}
		s.auth.basicSeen = time.Now()
	}
	s.auth.mu.Unlock()
	if ok && time.Now().Before(e.expires) {
		return s.Store.GetUser(r.Context(), e.userID)
	}
	if _, allowed := s.loginAllowed(r); !allowed {
		return nil, store.ErrBadLogin
	}
	u, err := s.Store.CheckPassword(r.Context(), user, pass)
	s.loginResult(r, err == nil)
	if err != nil {
		return nil, err
	}
	s.auth.mu.Lock()
	s.auth.basic[key] = basicEntry{userID: u.ID, expires: time.Now().Add(5 * time.Minute)}
	s.auth.mu.Unlock()
	return u, nil
}

func (s *Server) forgetBasic() {
	s.authInit()
	s.auth.mu.Lock()
	s.auth.basic = map[[32]byte]basicEntry{}
	s.auth.mu.Unlock()
}

// how a request was signed in
const (
	viaNone = iota
	viaOff
	viaProxy
	viaSession
	viaBasic
)

type authInfo struct {
	user  *store.User
	via   int
	token string // session token, for viaSession
}

type authKey struct{}

func authOf(r *http.Request) *authInfo {
	a, _ := r.Context().Value(authKey{}).(*authInfo)
	if a == nil {
		return &authInfo{}
	}
	return a
}

// identify works out who a request is from, without failing it.
func (s *Server) identify(r *http.Request) (*authInfo, error) {
	ctx := r.Context()
	if s.Auth.Disabled {
		u, err := s.Store.FirstAdmin(ctx)
		return &authInfo{user: u, via: viaOff}, err
	}
	if s.Auth.Header != "" && s.fromTrustedProxy(r) {
		if name := strings.TrimSpace(r.Header.Get(s.Auth.Header)); name != "" {
			u, err := s.Store.EnsureUser(ctx, name)
			if err != nil {
				return nil, err
			}
			return &authInfo{user: u, via: viaProxy}, nil
		}
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		u, err := s.Store.SessionUser(ctx, c.Value)
		if err == nil {
			return &authInfo{user: u, via: viaSession, token: c.Value}, nil
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	if user, pass, ok := r.BasicAuth(); ok {
		u, err := s.checkBasic(r, user, pass)
		if err == nil {
			return &authInfo{user: u, via: viaBasic}, nil
		} else if !errors.Is(err, store.ErrBadLogin) {
			return nil, err
		}
	}
	return &authInfo{}, nil
}

// requireAuth signs requests in and enforces library access. The web app's
// own files are public (the app shows the sign-in page); everything under
// /api/ and /opds needs a user, except sign-in itself.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		api := strings.HasPrefix(p, "/api/")
		opds := p == "/opds" || strings.HasPrefix(p, "/opds/")
		if (!api && !opds) || p == "/api/auth" || strings.HasPrefix(p, "/api/auth/") {
			next.ServeHTTP(w, r)
			return
		}
		a, err := s.identify(r)
		if err != nil {
			s.fail(w, err)
			return
		}
		if a.user == nil {
			if opds || r.Header.Get("Authorization") != "" {
				w.Header().Set("WWW-Authenticate", `Basic realm="WeRead", charset="UTF-8"`)
			}
			writeError(w, http.StatusUnauthorized, "sign in required")
			return
		}
		if a.via == viaSession && !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "cross-site request refused")
			return
		}
		ctx := context.WithValue(r.Context(), authKey{}, a)
		ctx = store.WithViewer(ctx, s.Store.ViewerFor(ctx, a.user))
		r = r.WithContext(ctx)
		// Any /api/books/{id}/... route: the book must be in a library the
		// user can see. Not found rather than forbidden, so ids don't leak.
		if id, ok := bookIDFromPath(p); ok {
			if ok, err := s.Store.CanSeeBook(ctx, id); err != nil {
				s.fail(w, err)
				return
			} else if !ok {
				writeError(w, http.StatusNotFound, "not found")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func bookIDFromPath(p string) (int64, bool) {
	rest, ok := strings.CutPrefix(p, "/api/books/")
	if !ok {
		return 0, false
	}
	seg, _, _ := strings.Cut(rest, "/")
	id, err := strconv.ParseInt(seg, 10, 64)
	return id, err == nil && id > 0
}

// sameOrigin refuses cookie-authenticated changes coming from other sites.
// SameSite=Lax cookies already stop most of these; this covers old
// browsers and same-site subdomains.
func sameOrigin(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return false
		}
	}
	return true
}

// admin registers a route only admins may use.
func admin(mux *http.ServeMux, pattern string, h http.HandlerFunc) {
	mux.HandleFunc(pattern, adminOnly(h))
}

// adminOnly wraps handlers that change the library or manage users.
func adminOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a := authOf(r); a.user == nil || !a.user.Admin {
			writeError(w, http.StatusForbidden, "only admins can do that")
			return
		}
		h(w, r)
	}
}

func userID(r *http.Request) int64 {
	if a := authOf(r); a.user != nil {
		return a.user.ID
	}
	return store.DefaultUserID
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u *store.User) bool {
	token, err := s.Store.CreateSession(r.Context(), u.ID, r.UserAgent())
	if err != nil {
		s.fail(w, err)
		return false
	}
	s.setSessionCookie(w, r, token, 400*24*3600) // the server-side session expires first
	return true
}

// Me is the signed-in user as the web app sees them.
type Me struct {
	*store.User
	// Via says how they signed in: "session", "proxy", "basic" or "off".
	Via string `json:"via"`
}

func me(a *authInfo) *Me {
	if a.user == nil {
		return nil
	}
	via := map[int]string{viaOff: "off", viaProxy: "proxy", viaSession: "session", viaBasic: "basic"}[a.via]
	return &Me{User: a.user, Via: via}
}

func (s *Server) authRoutes(mux *http.ServeMux) {
	// Status for the web app's start: who am I, or do I need to sign in or
	// set up the first account.
	mux.HandleFunc("GET /api/auth", func(w http.ResponseWriter, r *http.Request) {
		a, err := s.identify(r)
		if err != nil {
			s.fail(w, err)
			return
		}
		setup := false
		if a.user == nil {
			if setup, err = s.Store.NeedsSetup(r.Context()); err != nil {
				s.fail(w, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"user": me(a), "setup": setup})
	})
	mux.HandleFunc("POST /api/auth/setup", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Username, Password string }
		if !decode(w, r, &in) {
			return
		}
		u, err := s.Store.Setup(r.Context(), in.Username, in.Password)
		if err != nil {
			s.fail(w, err)
			return
		}
		if s.startSession(w, r, u) {
			writeJSON(w, http.StatusOK, map[string]any{"user": &Me{User: u, Via: "session"}})
		}
	})
	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Username, Password string }
		if !decode(w, r, &in) {
			return
		}
		if wait, ok := s.loginAllowed(r); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			writeError(w, http.StatusTooManyRequests, "too many failed sign-ins, try again in a little while")
			return
		}
		u, err := s.Store.CheckPassword(r.Context(), in.Username, in.Password)
		s.loginResult(r, err == nil)
		if errors.Is(err, store.ErrBadLogin) {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		} else if err != nil {
			s.fail(w, err)
			return
		}
		if s.startSession(w, r, u) {
			writeJSON(w, http.StatusOK, map[string]any{"user": &Me{User: u, Via: "session"}})
		}
	})
	mux.HandleFunc("POST /api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil {
			s.Store.DeleteSession(r.Context(), c.Value)
		}
		s.setSessionCookie(w, r, "", -1)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, me(authOf(r)))
	})
	mux.HandleFunc("PUT /api/me/password", func(w http.ResponseWriter, r *http.Request) {
		a := authOf(r)
		var in struct {
			Current  string `json:"current"`
			Password string `json:"password"`
		}
		if !decode(w, r, &in) {
			return
		}
		if a.via == viaOff {
			writeError(w, http.StatusBadRequest, "sign-in is turned off on this server")
			return
		}
		if a.user.HasPassword {
			if _, err := s.Store.CheckPassword(r.Context(), a.user.Username, in.Current); err != nil {
				writeError(w, http.StatusBadRequest, "your current password is wrong")
				return
			}
		}
		if in.Password == "" {
			writeError(w, http.StatusBadRequest, "choose a new password")
			return
		}
		u, err := s.Store.UpdateUser(r.Context(), a.user.ID, store.UserInput{Password: &in.Password})
		if err != nil {
			s.fail(w, err)
			return
		}
		s.forgetBasic()
		// Changing the password signs out every session; keep this one.
		if a.via == viaSession && !s.startSession(w, r, u) {
			return
		}
		writeJSON(w, http.StatusOK, &Me{User: u, Via: me(a).Via})
	})
	mux.HandleFunc("POST /api/me/sign-out-others", func(w http.ResponseWriter, r *http.Request) {
		a := authOf(r)
		n, err := s.Store.DeleteOtherSessions(r.Context(), a.user.ID, a.token)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int64{"signedOut": n})
	})

	mux.HandleFunc("GET /api/users", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		users, err := s.Store.Users(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"users": users})
	}))
	mux.HandleFunc("POST /api/users", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		var in store.UserInput
		if !decode(w, r, &in) {
			return
		}
		u, err := s.Store.CreateUser(r.Context(), in)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, u)
	}))
	mux.HandleFunc("PATCH /api/users/{id}", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		var in store.UserInput
		if !decode(w, r, &in) {
			return
		}
		a := authOf(r)
		if id == a.user.ID && in.Admin != nil && !*in.Admin {
			writeError(w, http.StatusBadRequest, "you can't remove your own admin role")
			return
		}
		u, err := s.Store.UpdateUser(r.Context(), id, in)
		if err != nil {
			s.fail(w, err)
			return
		}
		if in.Password != nil {
			s.forgetBasic()
			if id == a.user.ID && a.via == viaSession && !s.startSession(w, r, u) {
				return
			}
		}
		writeJSON(w, http.StatusOK, u)
	}))
	mux.HandleFunc("DELETE /api/users/{id}", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			writeError(w, http.StatusBadRequest, "bad id")
			return
		}
		if id == authOf(r).user.ID {
			writeError(w, http.StatusBadRequest, "you can't delete your own account")
			return
		}
		if err := s.Store.DeleteUser(r.Context(), id); err != nil {
			s.fail(w, err)
			return
		}
		s.forgetBasic()
		w.WriteHeader(http.StatusNoContent)
	}))
}

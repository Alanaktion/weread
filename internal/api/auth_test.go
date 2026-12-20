package api

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Alanaktion/weread/internal/store"
)

// testServer has two libraries: Books (id 1, book 1 "Alpha") and Manga
// (id 2, book 2 "Beta", a CBZ).
func testServer(t *testing.T, auth AuthConfig) (*httptest.Server, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	books, manga := filepath.Join(dir, "books"), filepath.Join(dir, "manga")
	os.MkdirAll(books, 0o755)
	os.MkdirAll(manga, 0o755)
	os.WriteFile(filepath.Join(books, "alpha.epub"), []byte(strings.Repeat("alpha", 3000)), 0o644)
	os.WriteFile(filepath.Join(manga, "beta.cbz"), []byte("beta"), 0o644)
	for _, q := range []string{
		`INSERT INTO library_source (id, kind, path, name, type) VALUES (1, 'directory', '` + books + `', 'Books', 'books')`,
		`INSERT INTO library_source (id, kind, path, name, type) VALUES (2, 'directory', '` + manga + `', 'Manga', 'manga')`,
		`INSERT INTO book (id, source_id, source_key, title, sort_title) VALUES (1, 1, 'alpha.epub', 'Alpha', 'Alpha')`,
		`INSERT INTO book (id, source_id, source_key, title, sort_title) VALUES (2, 2, 'beta.cbz', 'Beta', 'Beta')`,
		`INSERT INTO book_file (id, book_id, format, path, size, mtime) VALUES (1, 1, 'epub', 'alpha.epub', 15000, 1)`,
		`INSERT INTO book_file (id, book_id, format, path, size, mtime, pages) VALUES (2, 2, 'cbz', 'beta.cbz', 4, 1, 20)`,
		`INSERT INTO author (id, name, sort_name) VALUES (1, 'Ann Author', 'Author, Ann'), (2, 'Manga Ka', 'Ka, Manga')`,
		`INSERT INTO book_author (book_id, author_id, position) VALUES (1, 1, 0), (2, 2, 0)`,
	} {
		if _, err := st.DB.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	srv := &Server{Store: st, CacheDir: filepath.Join(dir, "cache"), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Auth: auth}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, st, dir
}

type client struct {
	t  *testing.T
	ts *httptest.Server
	c  *http.Client
}

func newClient(t *testing.T, ts *httptest.Server) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t, ts, &http.Client{Jar: jar}}
}

func (c *client) do(method, path, body string, hdr ...string) (int, string) {
	c.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, c.ts.URL+path, r)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func (c *client) want(status int, method, path, body string, hdr ...string) string {
	c.t.Helper()
	got, b := c.do(method, path, body, hdr...)
	if got != status {
		c.t.Fatalf("%s %s: status %d, want %d: %s", method, path, got, status, b)
	}
	return b
}

func TestAuthFlowAndLibraryAccess(t *testing.T) {
	ts, _, _ := testServer(t, AuthConfig{})
	admin := newClient(t, ts)

	// Nobody can use the API before setup; the app is told to set up.
	admin.want(401, "GET", "/api/books", "")
	if b := admin.want(200, "GET", "/api/auth", ""); !strings.Contains(b, `"setup":true`) {
		t.Fatalf("auth status before setup: %s", b)
	}
	admin.want(400, "POST", "/api/auth/setup", `{"username":"alan","password":"short"}`)
	admin.want(200, "POST", "/api/auth/setup", `{"username":"alan","password":"correct horse"}`)
	admin.want(400, "POST", "/api/auth/setup", `{"username":"eve","password":"correct horse"}`)
	if b := admin.want(200, "GET", "/api/me", ""); !strings.Contains(b, `"username":"alan"`) || !strings.Contains(b, `"admin":true`) {
		t.Fatalf("me: %s", b)
	}
	if b := admin.want(200, "GET", "/api/books", ""); !strings.Contains(b, "Alpha") || !strings.Contains(b, "Beta") {
		t.Fatalf("admin sees all: %s", b)
	}

	// A reader limited to the Manga library.
	admin.want(201, "POST", "/api/users", `{"username":"kid","password":"kid password","allLibraries":false,"libraries":[2]}`)
	reader := newClient(t, ts)
	reader.want(401, "POST", "/api/auth/login", `{"username":"kid","password":"wrong password"}`)
	reader.want(200, "POST", "/api/auth/login", `{"username":"KID","password":"kid password"}`)

	b := reader.want(200, "GET", "/api/books?total=1", "")
	if strings.Contains(b, "Alpha") || !strings.Contains(b, "Beta") || !strings.Contains(b, `"total":1`) {
		t.Fatalf("reader books: %s", b)
	}
	reader.want(404, "GET", "/api/books/1", "")
	reader.want(404, "GET", "/api/books/1/files/1", "")
	reader.want(404, "PUT", "/api/books/1/favorite", "")
	reader.want(200, "GET", "/api/books/2", "")
	reader.want(200, "PUT", "/api/books/2/favorite", "")
	reader.want(200, "PUT", "/api/books/2/progress", `{"locator":"page:3","percent":0.2}`)
	if b := reader.want(200, "GET", "/api/authors", ""); strings.Contains(b, "Ann Author") || !strings.Contains(b, "Manga Ka") {
		t.Fatalf("reader authors: %s", b)
	}
	reader.want(404, "GET", "/api/authors/1", "")
	if b := reader.want(200, "GET", "/api/libraries", ""); strings.Contains(b, `"Books"`) || strings.Contains(b, ts.URL) || strings.Contains(b, "/manga") {
		t.Fatalf("reader libraries (no paths, only theirs): %s", b)
	}
	if b := reader.want(200, "GET", "/api/stats", ""); !strings.Contains(b, `"books":1`) {
		t.Fatalf("reader stats: %s", b)
	}
	// Lists can't smuggle in hidden books.
	reader.want(201, "POST", "/api/lists", `{"name":"Mine"}`)
	lists := reader.want(200, "GET", "/api/lists", "")
	var lr struct{ Lists []struct{ ID int } }
	json.Unmarshal([]byte(lists), &lr)
	if len(lr.Lists) != 1 {
		t.Fatalf("lists: %s", lists)
	}
	reader.want(404, "POST", "/api/lists/"+itoa(lr.Lists[0].ID)+"/books", `{"bookId":1}`)

	// Readers can't change the library.
	reader.want(403, "PUT", "/api/books/2/details", `{"title":"x"}`)
	reader.want(403, "POST", "/api/scan", "")
	reader.want(403, "PATCH", "/api/libraries/2", `{"name":"x"}`)
	reader.want(403, "GET", "/api/rules", "")
	reader.want(403, "GET", "/api/users", "")
	reader.want(403, "POST", "/api/books/combine", `{}`)

	// Tags are private to whoever added them.
	reader.want(200, "POST", "/api/books/2/tags", `{"name":"secret"}`)
	if b := admin.want(200, "GET", "/api/tags", ""); strings.Contains(b, "secret") {
		t.Fatalf("admin sees the reader's tag: %s", b)
	}
	if b := reader.want(200, "GET", "/api/tags", ""); !strings.Contains(b, "secret") {
		t.Fatalf("reader's own tag: %s", b)
	}
	// Progress and favorites are per user.
	if b := admin.want(200, "GET", "/api/books/2", ""); strings.Contains(b, `"favorite":true`) || strings.Contains(b, "page:3") {
		t.Fatalf("admin sees reader's progress: %s", b)
	}

	// Widening access works on the next request, no new sign-in.
	admin.want(200, "PATCH", "/api/users/2", `{"allLibraries":true}`)
	reader.want(200, "GET", "/api/books/1", "")

	// Cross-site writes with the cookie are refused.
	reader.want(403, "PUT", "/api/books/2/favorite", "", "Origin", "https://evil.example")
	reader.want(200, "PUT", "/api/books/2/favorite", "", "Origin", ts.URL)

	// The last admin stays an admin; you can't delete yourself.
	admin.want(400, "PATCH", "/api/users/1", `{"admin":false}`)
	admin.want(400, "DELETE", "/api/users/1", "")

	// A password change signs out other sessions but keeps this one.
	other := newClient(t, ts)
	other.want(200, "POST", "/api/auth/login", `{"username":"kid","password":"kid password"}`)
	reader.want(200, "PUT", "/api/me/password", `{"current":"kid password","password":"new kid password"}`)
	reader.want(200, "GET", "/api/me", "")
	other.want(401, "GET", "/api/me", "")

	// Deleting a user drops their sessions and data.
	admin.want(204, "DELETE", "/api/users/2", "")
	reader.want(401, "GET", "/api/me", "")

	admin.want(200, "POST", "/api/auth/logout", "")
	admin.want(401, "GET", "/api/me", "")
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestAuthDisabledAndProxyHeader(t *testing.T) {
	ts, _, _ := testServer(t, AuthConfig{Disabled: true})
	c := newClient(t, ts)
	if b := c.want(200, "GET", "/api/me", ""); !strings.Contains(b, `"admin":true`) || !strings.Contains(b, `"via":"off"`) {
		t.Fatalf("me with auth off: %s", b)
	}

	ts2, _, _ := testServer(t, AuthConfig{Header: "Remote-User", TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}})
	c2 := newClient(t, ts2)
	c2.want(401, "GET", "/api/me", "")
	if b := c2.want(200, "GET", "/api/me", "", "Remote-User", "sam"); !strings.Contains(b, `"username":"sam"`) || !strings.Contains(b, `"admin":false`) {
		t.Fatalf("proxy user: %s", b)
	}
	ts3, _, _ := testServer(t, AuthConfig{Header: "Remote-User", TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}})
	newClient(t, ts3).want(401, "GET", "/api/me", "", "Remote-User", "sam")
}

func TestOPDS(t *testing.T) {
	ts, _, _ := testServer(t, AuthConfig{})
	c := newClient(t, ts)
	c.want(200, "POST", "/api/auth/setup", `{"username":"alan","password":"correct horse"}`)
	anon := newClient(t, ts)
	code, _ := anon.do("GET", "/opds", "")
	if code != 401 {
		t.Fatalf("opds without credentials: %d", code)
	}
	basic := func(path string) string {
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		req.SetBasicAuth("alan", "correct horse")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, res.StatusCode, b)
		}
		return string(b)
	}
	if b := basic("/opds"); !strings.Contains(b, "Recently added") || !strings.Contains(b, "/opds/books?library=2") {
		t.Fatalf("root: %s", b)
	}
	b := basic("/opds/books")
	if !strings.Contains(b, "<title>Alpha</title>") || !strings.Contains(b, `/api/books/1/files/1?download`) ||
		!strings.Contains(b, "Ann Author") || !strings.Contains(b, "<opensearch:totalResults>2<") {
		t.Fatalf("books: %s", b)
	}
	basic("/api/books/1/files/1?download")
}

func TestKOReaderSync(t *testing.T) {
	ts, st, _ := testServer(t, AuthConfig{})
	c := newClient(t, ts)
	c.want(200, "POST", "/api/auth/setup", `{"username":"alan","password":"correct horse"}`)
	if _, err := st.FillKoDigests(t.Context()); err != nil {
		t.Fatal(err)
	}
	sum := md5.Sum([]byte("correct horse"))
	key := hex.EncodeToString(sum[:])
	auth := []string{"x-auth-user", "alan", "x-auth-key", key, "Accept", "application/vnd.koreader.v1+json"}
	ko := newClient(t, ts)
	ko.want(401, "GET", "/kosync/users/auth", "", "x-auth-user", "alan", "x-auth-key", "nope")
	ko.want(200, "GET", "/kosync/users/auth", "", auth...)
	ko.want(200, "GET", "//kosync//users/auth", "", auth...) // server URL typed with a trailing slash
	ko.want(402, "POST", "/kosync/users/create", `{"username":"x","password":"y"}`)

	doc, err := store.PartialMD5(filepath.Join(must(st.Libraries(t.Context()))[0].Path, "alpha.epub"))
	if err != nil {
		t.Fatal(err)
	}
	ko.want(200, "PUT", "/kosync/syncs/progress",
		`{"document":"`+doc+`","progress":"/body/DocFragment[3]/body/p[2]/text().5","percentage":0.42,"device":"Kobo","device_id":"abc"}`, auth...)
	// KOReader gets its own position back.
	if b := ko.want(200, "GET", "/kosync/syncs/progress/"+doc, "", auth...); !strings.Contains(b, `DocFragment[3]/body/p[2]`) {
		t.Fatalf("pull: %s", b)
	}
	// The web app sees the percentage, with no CFI so it opens there.
	b := c.want(200, "GET", "/api/books/1", "")
	if !strings.Contains(b, `"percent":0.42`) || !strings.Contains(b, `"locator":""`) || !strings.Contains(b, "KOReader (Kobo)") {
		t.Fatalf("web progress after push: %s", b)
	}
	// A newer web position goes back as the chapter start.
	c.want(200, "PUT", "/api/books/1/progress", `{"fileId":1,"locator":"epubcfi(/6/10[c5]!/4/2/1:0)","percent":0.6,"updatedAt":"2999-01-01T00:00:00Z"}`)
	st.DB.Exec(`UPDATE kosync_progress SET timestamp = timestamp - 100`)
	if b := ko.want(200, "GET", "/kosync/syncs/progress/"+doc, "", auth...); !strings.Contains(b, `"/body/DocFragment[5]"`) || !strings.Contains(b, `"percentage":0.6`) {
		t.Fatalf("pull after web read: %s", b)
	}
	// Unknown documents: empty answer, as the reference server gives.
	if b := ko.want(200, "GET", "/kosync/syncs/progress/0123", "", auth...); strings.TrimSpace(b) != "{}" {
		t.Fatalf("unknown doc: %s", b)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestCFISpineIndex(t *testing.T) {
	for cfi, want := range map[string]int{
		"epubcfi(/6/14[chap07]!/4/2/6:12)": 7,
		"epubcfi(/6/2!/4)":                 1,
		"epubcfi(/6/14!/4,/2:1,/2:5)":      7,
		"page:3":                           0,
		"":                                 0,
		"epubcfi(/6/15!/4)":                0,
	} {
		if got := cfiSpineIndex(cfi); got != want {
			t.Errorf("%s: got %d, want %d", cfi, got, want)
		}
	}
}

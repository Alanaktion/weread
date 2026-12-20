package store

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

// User is an account. Admins manage the library (Organize, edits, rules,
// libraries, users); readers can read, keep progress, favorites, lists and
// their own tags, but can't change anything about the library itself.
type User struct {
	ID           int64   `json:"id"`
	Username     string  `json:"username"`
	Admin        bool    `json:"admin"`
	AllLibraries bool    `json:"allLibraries"` // every library, including future ones
	Libraries    []int64 `json:"libraries"`    // when AllLibraries is false
	HasPassword  bool    `json:"hasPassword"`  // false for proxy-only accounts and before setup
	CreatedAt    string  `json:"createdAt"`
	LastSeenAt   *string `json:"lastSeenAt,omitempty"` // latest session activity
}

// Viewer is who a request is for: the user and the libraries they may see.
// The API puts one in every request's context; store queries that list or
// count books limit themselves to the viewer's libraries. Internal callers
// (scanner, tests) have no viewer and see everything.
type Viewer struct {
	UserID int64
	Admin  bool
	// Libraries the viewer may see; nil means all of them.
	Libraries []int64
}

type viewerKey struct{}

func WithViewer(ctx context.Context, v *Viewer) context.Context {
	return context.WithValue(ctx, viewerKey{}, v)
}

func ViewerFrom(ctx context.Context) *Viewer {
	v, _ := ctx.Value(viewerKey{}).(*Viewer)
	return v
}

// CanSeeLibrary reports whether the viewer may see books in library id.
func (v *Viewer) CanSeeLibrary(id int64) bool {
	if v == nil || v.Libraries == nil {
		return true
	}
	for _, l := range v.Libraries {
		if l == id {
			return true
		}
	}
	return false
}

// libFilter returns an SQL condition, starting with " AND", limiting col (a
// book's source_id) to the viewer's libraries, or "" when they see all.
// Ids are integers from the database, so inlining them is safe and keeps
// placeholder numbering in the callers' queries intact.
func libFilter(ctx context.Context, col string) string {
	v := ViewerFrom(ctx)
	if v == nil || v.Libraries == nil {
		return ""
	}
	if len(v.Libraries) == 0 {
		return " AND 0"
	}
	ids := make([]string, len(v.Libraries))
	for i, id := range v.Libraries {
		ids[i] = fmt.Sprint(id)
	}
	return " AND " + col + " IN (" + strings.Join(ids, ",") + ")"
}

// tagFilter limits book_tag rows (alias bt) to tags from the books
// themselves and the viewer's own tags: other users' tags are private.
func tagFilter(ctx context.Context, bt string) string {
	v := ViewerFrom(ctx)
	if v == nil {
		return ""
	}
	return fmt.Sprintf(" AND (%[1]s.user_id IS NULL OR %[1]s.user_id = %[2]d)", bt, v.UserID)
}

// ViewerFor builds the viewer for a user.
func (s *Store) ViewerFor(ctx context.Context, u *User) *Viewer {
	v := &Viewer{UserID: u.ID, Admin: u.Admin}
	if !u.Admin && !u.AllLibraries {
		v.Libraries = append([]int64{}, u.Libraries...)
	}
	return v
}

// CanSeeBook reports whether the viewer in ctx may open a book (missing
// books included, so progress pages still work).
func (s *Store) CanSeeBook(ctx context.Context, bookID int64) (bool, error) {
	var n int
	err := s.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM book b WHERE b.id = ?`+libFilter(ctx, "b.source_id"), bookID).Scan(&n)
	return n > 0, err
}

var (
	ErrBadLogin  = errors.New("wrong username or password")
	ErrLastAdmin = fmt.Errorf("%w: there must be at least one admin", ErrInvalid)
)

const minPassword = 8

func cleanUsername(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return "", fmt.Errorf("%w: username must be 1-64 characters", ErrInvalid)
	}
	for _, r := range name {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == ':' {
			return "", fmt.Errorf("%w: usernames can't contain spaces or colons", ErrInvalid)
		}
	}
	return name, nil
}

func hashPassword(pw string) (hash, syncKey string, err error) {
	if len(pw) < minPassword {
		return "", "", fmt.Errorf("%w: passwords need at least %d characters", ErrInvalid, minPassword)
	}
	if len(pw) > 72 {
		return "", "", fmt.Errorf("%w: passwords can be at most 72 bytes", ErrInvalid)
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return "", "", err
	}
	sum := md5.Sum([]byte(pw))
	k, err := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(sum[:])), bcrypt.DefaultCost)
	return string(h), string(k), err
}

const userCols = `u.id, u.username, u.is_admin, u.all_libraries, u.password_hash != '', u.created_at,
	(SELECT MAX(seen_at) FROM session WHERE user_id = u.id)`

func (s *Store) scanUsers(ctx context.Context, q querier, where string, args ...any) ([]*User, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+userCols+` FROM user u `+where, args...)
	if err != nil {
		return nil, err
	}
	var out []*User
	byID := map[int64]*User{}
	for rows.Next() {
		u := &User{Libraries: []int64{}}
		var seen sql.NullString
		if err := rows.Scan(&u.ID, &u.Username, &u.Admin, &u.AllLibraries, &u.HasPassword, &u.CreatedAt, &seen); err != nil {
			rows.Close()
			return nil, err
		}
		if seen.Valid {
			u.LastSeenAt = &seen.String
		}
		out = append(out, u)
		byID[u.ID] = u
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	lr, err := q.QueryContext(ctx, `SELECT ul.user_id, ul.source_id FROM user_library ul
		JOIN library_source src ON src.id = ul.source_id AND src.enabled = 1 ORDER BY ul.source_id`)
	if err != nil {
		return nil, err
	}
	defer lr.Close()
	for lr.Next() {
		var uid, sid int64
		if err := lr.Scan(&uid, &sid); err != nil {
			return nil, err
		}
		if u := byID[uid]; u != nil {
			u.Libraries = append(u.Libraries, sid)
		}
	}
	return out, lr.Err()
}

func (s *Store) Users(ctx context.Context) ([]*User, error) {
	users, err := s.scanUsers(ctx, s.R, `ORDER BY u.username COLLATE NOCASE`)
	if users == nil && err == nil {
		users = []*User{}
	}
	return users, err
}

func (s *Store) GetUser(ctx context.Context, id int64) (*User, error) {
	return s.oneUser(ctx, s.R, `WHERE u.id = ?`, id)
}

func (s *Store) UserByName(ctx context.Context, name string) (*User, error) {
	return s.oneUser(ctx, s.R, `WHERE u.username = ? COLLATE NOCASE`, strings.TrimSpace(name))
}

func (s *Store) oneUser(ctx context.Context, q querier, where string, args ...any) (*User, error) {
	users, err := s.scanUsers(ctx, q, where, args...)
	if err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, ErrNotFound
	}
	return users[0], nil
}

// UserInput creates or changes a user. Nil fields are left as they are.
type UserInput struct {
	Username     *string  `json:"username"`
	Password     *string  `json:"password"`
	Admin        *bool    `json:"admin"`
	AllLibraries *bool    `json:"allLibraries"`
	Libraries    *[]int64 `json:"libraries"`
}

func (s *Store) CreateUser(ctx context.Context, in UserInput) (*User, error) {
	if in.Username == nil {
		return nil, fmt.Errorf("%w: username is required", ErrInvalid)
	}
	name, err := cleanUsername(*in.Username)
	if err != nil {
		return nil, err
	}
	var hash, key string
	if in.Password != nil && *in.Password != "" {
		if hash, key, err = hashPassword(*in.Password); err != nil {
			return nil, err
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := usernameFree(ctx, tx, name, 0); err != nil {
		return nil, err
	}
	admin := in.Admin != nil && *in.Admin
	all := in.AllLibraries == nil || *in.AllLibraries
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO user (username, password_hash, sync_key_hash, is_admin, all_libraries, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`, name, hash, key, admin, all, now(), now()).Scan(&id); err != nil {
		return nil, err
	}
	if in.Libraries != nil {
		if err := setUserLibraries(ctx, tx, id, *in.Libraries); err != nil {
			return nil, err
		}
	}
	u, err := s.oneUser(ctx, tx, `WHERE u.id = ?`, id)
	if err != nil {
		return nil, err
	}
	return u, tx.Commit()
}

func usernameFree(ctx context.Context, tx *sql.Tx, name string, except int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM user WHERE username = ? COLLATE NOCASE AND id != ?`, name, except).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: that username is taken", ErrInvalid)
	}
	return nil
}

func setUserLibraries(ctx context.Context, tx *sql.Tx, userID int64, libs []int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_library WHERE user_id = ?`, userID); err != nil {
		return err
	}
	for _, l := range libs {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO user_library (user_id, source_id)
			SELECT ?, id FROM library_source WHERE id = ?`, userID, l); err != nil {
			return err
		}
	}
	return nil
}

// UpdateUser changes a user. A new password signs the user out everywhere
// else (the caller keeps its own session by creating a new one).
func (s *Store) UpdateUser(ctx context.Context, id int64, in UserInput) (*User, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	cur, err := s.oneUser(ctx, tx, `WHERE u.id = ?`, id)
	if err != nil {
		return nil, err
	}
	if in.Username != nil {
		name, err := cleanUsername(*in.Username)
		if err != nil {
			return nil, err
		}
		if err := usernameFree(ctx, tx, name, id); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE user SET username = ? WHERE id = ?`, name, id); err != nil {
			return nil, err
		}
	}
	if in.Password != nil {
		hash, key := "", ""
		if *in.Password != "" {
			if hash, key, err = hashPassword(*in.Password); err != nil {
				return nil, err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE user SET password_hash = ?, sync_key_hash = ? WHERE id = ?`, hash, key, id); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM session WHERE user_id = ?`, id); err != nil {
			return nil, err
		}
	}
	if in.Admin != nil && *in.Admin != cur.Admin {
		if !*in.Admin {
			if err := otherAdminExists(ctx, tx, id); err != nil {
				return nil, err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE user SET is_admin = ? WHERE id = ?`, *in.Admin, id); err != nil {
			return nil, err
		}
	}
	if in.AllLibraries != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE user SET all_libraries = ? WHERE id = ?`, *in.AllLibraries, id); err != nil {
			return nil, err
		}
	}
	if in.Libraries != nil {
		if err := setUserLibraries(ctx, tx, id, *in.Libraries); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE user SET updated_at = ? WHERE id = ?`, now(), id); err != nil {
		return nil, err
	}
	u, err := s.oneUser(ctx, tx, `WHERE u.id = ?`, id)
	if err != nil {
		return nil, err
	}
	return u, tx.Commit()
}

func otherAdminExists(ctx context.Context, tx *sql.Tx, id int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM user WHERE is_admin = 1 AND id != ?`, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrLastAdmin
	}
	return nil
}

// DeleteUser removes a user with their progress, favorites, lists and tags.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var admin bool
	if err := tx.QueryRowContext(ctx, `SELECT is_admin FROM user WHERE id = ?`, id).Scan(&admin); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if admin {
		if err := otherAdminExists(ctx, tx, id); err != nil {
			return err
		}
	}
	// Reindex the books this user tagged, so their tags leave search.
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT book_id FROM book_tag WHERE user_id = ?`, id)
	if err != nil {
		return err
	}
	var tagged []int64
	for rows.Next() {
		var b int64
		rows.Scan(&b)
		tagged = append(tagged, b)
	}
	rows.Close()
	if _, err := tx.ExecContext(ctx, `DELETE FROM user WHERE id = ?`, id); err != nil {
		return err
	}
	if err := cleanupTags(ctx, tx); err != nil {
		return err
	}
	for _, b := range tagged {
		if err := ReindexFTS(ctx, tx, b); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// NeedsSetup reports whether nobody can sign in yet: no account has a
// password. The first visitor then picks the admin's name and password.
func (s *Store) NeedsSetup(ctx context.Context) (bool, error) {
	var n int
	err := s.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM user WHERE password_hash != ''`).Scan(&n)
	return n == 0, err
}

// Setup gives the first admin (the account that has owned all progress so
// far) a name and password. It fails once any account has a password.
func (s *Store) Setup(ctx context.Context, username, password string) (*User, error) {
	name, err := cleanUsername(username)
	if err != nil {
		return nil, err
	}
	hash, key, err := hashPassword(password)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM user WHERE password_hash != ''`).Scan(&n); err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, fmt.Errorf("%w: setup is already done", ErrInvalid)
	}
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM user WHERE is_admin = 1 ORDER BY id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `INSERT INTO user (username, is_admin, created_at) VALUES (?, 1, ?) RETURNING id`, name, now()).Scan(&id)
	}
	if err != nil {
		return nil, err
	}
	if err := usernameFree(ctx, tx, name, id); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE user SET username = ?, password_hash = ?, sync_key_hash = ?, is_admin = 1,
		all_libraries = 1, updated_at = ? WHERE id = ?`, name, hash, key, now(), id); err != nil {
		return nil, err
	}
	u, err := s.oneUser(ctx, tx, `WHERE u.id = ?`, id)
	if err != nil {
		return nil, err
	}
	return u, tx.Commit()
}

// dummyHash keeps sign-in time the same whether or not the user exists.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not a real password"), bcrypt.DefaultCost)

// CheckPassword returns the user for a username and password.
func (s *Store) CheckPassword(ctx context.Context, username, password string) (*User, error) {
	return s.checkHash(ctx, "password_hash", username, password)
}

// CheckSyncKey checks a KOReader sync key (the MD5 of the password).
func (s *Store) CheckSyncKey(ctx context.Context, username, key string) (*User, error) {
	return s.checkHash(ctx, "sync_key_hash", username, strings.ToLower(key))
}

func (s *Store) checkHash(ctx context.Context, col, username, secret string) (*User, error) {
	var id int64
	var hash string
	err := s.R.QueryRowContext(ctx, `SELECT id, `+col+` FROM user WHERE username = ? COLLATE NOCASE`, strings.TrimSpace(username)).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && hash == "") {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(secret))
		return nil, ErrBadLogin
	} else if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(secret)) != nil {
		return nil, ErrBadLogin
	}
	return s.GetUser(ctx, id)
}

// EnsureUser returns the user with this name, creating a reader with
// access to every library if there is none (reverse-proxy sign-in).
func (s *Store) EnsureUser(ctx context.Context, username string) (*User, error) {
	u, err := s.UserByName(ctx, username)
	if !errors.Is(err, ErrNotFound) {
		return u, err
	}
	all := true
	u, err = s.CreateUser(ctx, UserInput{Username: &username, AllLibraries: &all})
	if errors.Is(err, ErrInvalid) {
		// Lost a race with another request creating the same user.
		return s.UserByName(ctx, username)
	}
	return u, err
}

// Sessions last 30 days from their last use.
const sessionTTL = 30 * 24 * time.Hour

func tokenHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// CreateSession signs a user in and returns the session token for the cookie.
func (s *Store) CreateSession(ctx context.Context, userID int64, userAgent string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	t := time.Now().UTC()
	if len(userAgent) > 200 {
		userAgent = userAgent[:200]
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO session (token_hash, user_id, created_at, seen_at, expires_at, user_agent)
		VALUES (?, ?, ?, ?, ?, ?)`, tokenHash(token), userID, t.Format(time.RFC3339), t.Format(time.RFC3339),
		t.Add(sessionTTL).Format(time.RFC3339), userAgent)
	// Clear out expired sessions now and then.
	s.DB.ExecContext(ctx, `DELETE FROM session WHERE expires_at < ?`, t.Format(time.RFC3339))
	return token, err
}

// SessionUser returns the user a session token belongs to, extending the
// session (at most once an hour, to keep writes rare).
func (s *Store) SessionUser(ctx context.Context, token string) (*User, error) {
	if token == "" {
		return nil, ErrNotFound
	}
	h := tokenHash(token)
	var uid int64
	var seen, expires string
	err := s.R.QueryRowContext(ctx, `SELECT user_id, seen_at, expires_at FROM session WHERE token_hash = ?`, h).Scan(&uid, &seen, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	t := time.Now().UTC()
	if exp, _ := time.Parse(time.RFC3339, expires); t.After(exp) {
		s.DB.ExecContext(ctx, `DELETE FROM session WHERE token_hash = ?`, h)
		return nil, ErrNotFound
	}
	if last, _ := time.Parse(time.RFC3339, seen); t.Sub(last) > time.Hour {
		s.DB.ExecContext(ctx, `UPDATE session SET seen_at = ?, expires_at = ? WHERE token_hash = ?`,
			t.Format(time.RFC3339), t.Add(sessionTTL).Format(time.RFC3339), h)
	}
	return s.GetUser(ctx, uid)
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM session WHERE token_hash = ?`, tokenHash(token))
	return err
}

// DeleteOtherSessions signs a user out everywhere except this session.
func (s *Store) DeleteOtherSessions(ctx context.Context, userID int64, keepToken string) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM session WHERE user_id = ? AND token_hash != ?`, userID, tokenHash(keepToken))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// FirstAdmin is the account used when sign-in is turned off.
func (s *Store) FirstAdmin(ctx context.Context) (*User, error) {
	return s.oneUser(ctx, s.R, `WHERE u.is_admin = 1 ORDER BY u.id LIMIT 1`)
}

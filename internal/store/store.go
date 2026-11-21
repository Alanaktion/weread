// Package store owns the SQLite database: schema migrations and queries.
package store

import (
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// DefaultUserID is the single user in single-user mode. Per-user tables carry
// user_id so multi-user support can be added later without reshaping data.
const DefaultUserID = 1

// Store holds two pools over one WAL-mode database: a single writer
// connection (SQLite allows one writer at a time) and several read-only
// connections, so browsing never waits behind a scan's write batch.
type Store struct {
	DB *sql.DB // writer
	R  *sql.DB // readers

	rulesMu sync.Mutex
	rules   []*Rule // enabled folder rules, cached; nil = reload

	rebuildMu     sync.Mutex
	rebuildQueue  map[int64]bool
	rebuildStatus RebuildStatus
	rebuildWG     sync.WaitGroup
}

func Open(path string) (*Store, error) {
	base := "file:" + filepath.ToSlash(path) +
		"?_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)" +
		"&_pragma=cache_size(-32000)&_pragma=temp_store(MEMORY)"
	db, err := sql.Open("sqlite", base+"&_pragma=journal_mode(WAL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{DB: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	r, err := sql.Open("sqlite", base+"&_pragma=query_only(1)")
	if err != nil {
		db.Close()
		return nil, err
	}
	r.SetMaxOpenConns(8)
	r.SetMaxIdleConns(8)
	s.R = r
	return s, nil
}

func (s *Store) Close() error {
	s.WaitRebuild()
	s.R.Close()
	return s.DB.Close()
}

func (s *Store) migrate() error {
	if _, err := s.DB.Exec(`CREATE TABLE IF NOT EXISTS schema_migration (name TEXT PRIMARY KEY)`); err != nil {
		return err
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		base := strings.TrimPrefix(name, "migrations/")
		var exists int
		if err := s.DB.QueryRow(`SELECT COUNT(*) FROM schema_migration WHERE name = ?`, base).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		body, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", base, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migration (name) VALUES (?)`, base); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

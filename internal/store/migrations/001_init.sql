CREATE TABLE library_source (
    id           INTEGER PRIMARY KEY,
    kind         TEXT NOT NULL CHECK (kind IN ('directory', 'calibre')),
    path         TEXT NOT NULL UNIQUE,
    name         TEXT NOT NULL,
    enabled      INTEGER NOT NULL DEFAULT 1,
    last_scan_at TEXT
);

CREATE TABLE series (
    id        INTEGER PRIMARY KEY,
    name      TEXT NOT NULL UNIQUE COLLATE NOCASE,
    sort_name TEXT NOT NULL
);

CREATE TABLE book (
    id           INTEGER PRIMARY KEY,
    source_id    INTEGER NOT NULL REFERENCES library_source(id) ON DELETE CASCADE,
    source_key   TEXT NOT NULL,
    title        TEXT NOT NULL,
    sort_title   TEXT NOT NULL,
    subtitle     TEXT NOT NULL DEFAULT '',
    description  TEXT NOT NULL DEFAULT '',
    language     TEXT NOT NULL DEFAULT '',
    publisher    TEXT NOT NULL DEFAULT '',
    published_at TEXT NOT NULL DEFAULT '',
    isbn         TEXT NOT NULL DEFAULT '',
    cover_path   TEXT NOT NULL DEFAULT '',
    series_id    INTEGER REFERENCES series(id) ON DELETE SET NULL,
    series_index REAL,
    added_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    missing_at   TEXT,
    UNIQUE (source_id, source_key)
);
CREATE INDEX book_sort_title ON book(sort_title);
CREATE INDEX book_added_at ON book(added_at);

-- A book_file is one readable rendition of a book. `path` is relative to the
-- source root and may later point at a directory (e.g. a folder of comic pages).
CREATE TABLE book_file (
    id      INTEGER PRIMARY KEY,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    format  TEXT NOT NULL,
    path    TEXT NOT NULL,
    size    INTEGER NOT NULL,
    mtime   INTEGER NOT NULL,
    hash    TEXT NOT NULL DEFAULT '',
    UNIQUE (book_id, path)
);
CREATE INDEX book_file_hash ON book_file(hash);

CREATE TABLE author (
    id        INTEGER PRIMARY KEY,
    name      TEXT NOT NULL UNIQUE COLLATE NOCASE,
    sort_name TEXT NOT NULL
);

CREATE TABLE book_author (
    book_id   INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    author_id INTEGER NOT NULL REFERENCES author(id) ON DELETE CASCADE,
    role      TEXT NOT NULL DEFAULT 'author',
    position  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (book_id, author_id, role)
);

CREATE TABLE tag (
    id     INTEGER PRIMARY KEY,
    name   TEXT NOT NULL COLLATE NOCASE,
    origin TEXT NOT NULL CHECK (origin IN ('user', 'source')),
    UNIQUE (name, origin)
);

-- user_id is NULL for tags that come from the book source itself.
CREATE TABLE book_tag (
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    tag_id  INTEGER NOT NULL REFERENCES tag(id) ON DELETE CASCADE,
    user_id INTEGER REFERENCES user(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX book_tag_unique ON book_tag(book_id, tag_id, IFNULL(user_id, 0));

CREATE TABLE user (
    id            INTEGER PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL DEFAULT '',
    is_admin      INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);
-- Single-user mode uses this account for everything.
INSERT INTO user (id, username, is_admin) VALUES (1, 'admin', 1);

-- locator is format-native: an EPUB CFI for reflowable books, a page number
-- for PDFs/comics later. percent is 0..1 and is what other clients can sync.
CREATE TABLE progress (
    user_id      INTEGER NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    book_id      INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    book_file_id INTEGER REFERENCES book_file(id) ON DELETE SET NULL,
    locator      TEXT NOT NULL DEFAULT '',
    percent      REAL NOT NULL DEFAULT 0,
    status       TEXT NOT NULL DEFAULT 'unread'
                 CHECK (status IN ('unread', 'reading', 'finished', 'abandoned')),
    started_at   TEXT,
    finished_at  TEXT,
    updated_at   TEXT NOT NULL,
    device       TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (user_id, book_id)
);
CREATE INDEX progress_updated ON progress(user_id, updated_at);

CREATE TABLE favorite (
    user_id    INTEGER NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    book_id    INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (user_id, book_id)
);

CREATE TABLE reading_list (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE reading_list_item (
    list_id  INTEGER NOT NULL REFERENCES reading_list(id) ON DELETE CASCADE,
    book_id  INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    added_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (list_id, book_id)
);

-- Full-text index, rebuilt per book by the application (rowid = book.id).
CREATE VIRTUAL TABLE book_fts USING fts5(
    title, subtitle, authors, series, tags, description,
    tokenize = 'unicode61 remove_diacritics 2'
);

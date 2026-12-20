-- Users, sessions, library access and KOReader sync (M5).

-- all_libraries: the user sees every library, including ones added later.
-- Otherwise only the libraries in user_library. Admins always see all.
-- sync_key_hash is bcrypt(md5(password)): KOReader sends the MD5 of the
-- password, so it can't be checked against password_hash.
ALTER TABLE user ADD COLUMN all_libraries INTEGER NOT NULL DEFAULT 1;
ALTER TABLE user ADD COLUMN sync_key_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE user ADD COLUMN updated_at TEXT NOT NULL DEFAULT '';

CREATE TABLE user_library (
    user_id   INTEGER NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    source_id INTEGER NOT NULL REFERENCES library_source(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, source_id)
);

-- Only a SHA-256 of the session token is stored.
CREATE TABLE session (
    token_hash TEXT PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL,
    seen_at    TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    user_agent TEXT NOT NULL DEFAULT ''
);
CREATE INDEX session_by_user ON session(user_id);

-- KOReader identifies a document by an MD5 of samples of the file (its
-- "binary" method) or of the file name. Filled in the background after
-- scans; size and mtime say which version of the file it was made from.
CREATE TABLE kosync_digest (
    book_file_id INTEGER PRIMARY KEY REFERENCES book_file(id) ON DELETE CASCADE,
    size         INTEGER NOT NULL,
    mtime        INTEGER NOT NULL,
    md5          TEXT NOT NULL,
    name_md5     TEXT NOT NULL
);
CREATE INDEX kosync_digest_md5 ON kosync_digest(md5);
CREATE INDEX kosync_digest_name ON kosync_digest(name_md5);

-- The last position KOReader pushed for a document, kept as sent so that
-- KOReader gets its own exact position back.
CREATE TABLE kosync_progress (
    user_id    INTEGER NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    document   TEXT NOT NULL,
    progress   TEXT NOT NULL,
    percentage REAL NOT NULL,
    device     TEXT NOT NULL DEFAULT '',
    device_id  TEXT NOT NULL DEFAULT '',
    timestamp  INTEGER NOT NULL,
    PRIMARY KEY (user_id, document)
);

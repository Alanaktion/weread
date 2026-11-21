-- Folder rules: book details from where files sit (see store/rules.go).
CREATE TABLE path_rule (
    id         INTEGER PRIMARY KEY,
    folder     TEXT NOT NULL DEFAULT '',
    pattern    TEXT NOT NULL DEFAULT '',
    mode       TEXT NOT NULL DEFAULT 'fill' CHECK (mode IN ('fill', 'replace')),
    set_values TEXT NOT NULL DEFAULT '{}',
    tags       TEXT NOT NULL DEFAULT '[]',
    enabled    INTEGER NOT NULL DEFAULT 1,
    position   INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);
CREATE INDEX book_file_by_path ON book_file(path);

-- Organizing books without touching files: what each book's file says
-- (raw), and the user's edits on top (override). The book row holds the
-- result, rebuilt whenever either changes.
CREATE TABLE book_meta (
    book_id INTEGER PRIMARY KEY REFERENCES book(id) ON DELETE CASCADE,
    raw     TEXT NOT NULL
);
CREATE TABLE book_override (
    book_id    INTEGER PRIMARY KEY REFERENCES book(id) ON DELETE CASCADE,
    fields     TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
-- Set when the title had to be taken from the file name.
ALTER TABLE book ADD COLUMN title_guessed INTEGER NOT NULL DEFAULT 0;
-- Have the next scan record each book's raw metadata.
UPDATE book_file SET mtime = -1;

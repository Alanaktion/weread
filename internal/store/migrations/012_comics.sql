-- Several libraries, each with a type, and comics.

-- type decides defaults: comics and manga libraries index folders of images
-- as comics, and manga reads right to left.
ALTER TABLE library_source ADD COLUMN type TEXT NOT NULL DEFAULT 'books'
    CHECK (type IN ('books', 'comics', 'manga'));

-- Folder rules can be limited to one library (NULL = every library).
ALTER TABLE path_rule ADD COLUMN source_id INTEGER REFERENCES library_source(id) ON DELETE CASCADE;

-- How comics inside a folder are grouped (see scanner): 'chapters' makes
-- image folders and archives chapters of the folder holding them, 'books'
-- makes each one a book, 'ignore' skips image folders. Subfolders inherit
-- the nearest setting; folders without one use the library's default.
CREATE TABLE folder_layout (
    source_id INTEGER NOT NULL REFERENCES library_source(id) ON DELETE CASCADE,
    folder    TEXT NOT NULL,
    mode      TEXT NOT NULL CHECK (mode IN ('auto', 'chapters', 'books', 'ignore')),
    PRIMARY KEY (source_id, folder)
);

-- Comic pages: per file (archive or image folder) and per book.
ALTER TABLE book_file ADD COLUMN pages INTEGER NOT NULL DEFAULT 0;
ALTER TABLE book ADD COLUMN page_count INTEGER NOT NULL DEFAULT 0;
CREATE INDEX book_by_source ON book(source_id) WHERE missing_at IS NULL;

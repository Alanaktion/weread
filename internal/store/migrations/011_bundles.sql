-- Combined books: several plain-text files read as one book, in order.
-- The combined book owns its files; part is the 1-based order (0 for an
-- ordinary file), and words keeps each part's own word count so the book's
-- total can be recomputed when parts change or are split off.
ALTER TABLE book_file ADD COLUMN part INTEGER NOT NULL DEFAULT 0;
ALTER TABLE book_file ADD COLUMN words INTEGER NOT NULL DEFAULT 0;
CREATE INDEX book_file_parts ON book_file(book_id, part) WHERE part > 0;

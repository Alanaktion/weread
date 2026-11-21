-- Per-column term statistics over the full-text index (no storage of its
-- own). "Similar books" uses it to pick a description's rarest words.
CREATE VIRTUAL TABLE book_fts_vocab USING fts5vocab(book_fts, col);

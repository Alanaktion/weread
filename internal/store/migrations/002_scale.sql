-- Large-library support: denormalized, indexed sort keys and on-demand covers.

ALTER TABLE book ADD COLUMN author_sort TEXT NOT NULL DEFAULT '';
ALTER TABLE book ADD COLUMN series_sort TEXT NOT NULL DEFAULT '';
-- Embedded cover location: which file, and where inside it (see meta.ReadCover).
ALTER TABLE book ADD COLUMN cover_file_id INTEGER REFERENCES book_file(id) ON DELETE SET NULL;
ALTER TABLE book ADD COLUMN cover_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE book DROP COLUMN cover_path;

UPDATE book SET
    author_sort = IFNULL((SELECT a.sort_name FROM book_author ba JOIN author a ON a.id = ba.author_id
                          WHERE ba.book_id = book.id ORDER BY ba.position LIMIT 1), ''),
    series_sort = IFNULL((SELECT sort_name FROM series WHERE id = book.series_id), '');

-- Force covers to be located again on the next scan.
UPDATE book_file SET mtime = 0;

DROP INDEX IF EXISTS book_sort_title;
DROP INDEX IF EXISTS book_added_at;
-- Books with no author/series sort last (the `= ''` term). Partial indexes match the library's default "not missing" filter, so every
-- sort order is an index walk rather than a full sort.
CREATE INDEX book_by_title  ON book(sort_title COLLATE NOCASE, id) WHERE missing_at IS NULL;
CREATE INDEX book_by_author ON book(author_sort = '', author_sort COLLATE NOCASE, sort_title COLLATE NOCASE, id) WHERE missing_at IS NULL;
CREATE INDEX book_by_series ON book(series_sort = '', series_sort COLLATE NOCASE, series_index, sort_title COLLATE NOCASE, id) WHERE missing_at IS NULL;
CREATE INDEX book_by_added  ON book(added_at DESC, id DESC) WHERE missing_at IS NULL;
CREATE INDEX book_by_series_id ON book(series_id);
CREATE INDEX book_author_by_author ON book_author(author_id);
CREATE INDEX book_tag_by_tag ON book_tag(tag_id);
CREATE INDEX progress_by_status ON progress(user_id, status, updated_at);

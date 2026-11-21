-- Book length (estimated words) and file size, for filters and sorts.
ALTER TABLE book ADD COLUMN word_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE book ADD COLUMN file_size INTEGER NOT NULL DEFAULT 0;
UPDATE book SET file_size = IFNULL((SELECT MAX(size) FROM book_file WHERE book_id = book.id), 0);
CREATE INDEX book_by_words ON book(word_count DESC, id) WHERE missing_at IS NULL;
CREATE INDEX book_by_size ON book(file_size DESC, id) WHERE missing_at IS NULL;
-- Word counts come from the files, so have the next scan re-read every
-- book once (ids, progress, lists and user tags are kept).
UPDATE book_file SET mtime = -1;

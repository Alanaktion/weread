CREATE INDEX reading_list_by_user ON reading_list(user_id, name COLLATE NOCASE);
CREATE INDEX reading_list_item_by_position ON reading_list_item(list_id, position);
CREATE INDEX reading_list_item_by_book ON reading_list_item(book_id);
CREATE INDEX favorite_by_time ON favorite(user_id, created_at);
ALTER TABLE reading_list ADD COLUMN updated_at TEXT NOT NULL DEFAULT '';
UPDATE reading_list SET updated_at = created_at;

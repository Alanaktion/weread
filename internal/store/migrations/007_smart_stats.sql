-- Smart lists: a saved library query (URL query string) instead of items.
ALTER TABLE reading_list ADD COLUMN query TEXT NOT NULL DEFAULT '';

-- One row per day with any reading progress, for streaks and the activity
-- calendar on the stats page. Days are in the server's local time zone.
CREATE TABLE reading_day (
    user_id INTEGER NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    day     TEXT NOT NULL,
    PRIMARY KEY (user_id, day)
) WITHOUT ROWID;
INSERT OR IGNORE INTO reading_day (user_id, day)
    SELECT user_id, substr(updated_at, 1, 10) FROM progress WHERE updated_at != '';
INSERT OR IGNORE INTO reading_day (user_id, day)
    SELECT user_id, substr(finished_at, 1, 10) FROM progress WHERE IFNULL(finished_at, '') != '';

CREATE INDEX progress_by_finished ON progress(user_id, finished_at) WHERE finished_at IS NOT NULL;

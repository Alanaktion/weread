-- Libraries are named after their type by default ("Books", "Books 2",
-- "Manga"). name_custom says where the name comes from: 0 the default,
-- 1 renamed in the web app, 2 the server configuration. NULL marks rows from
-- before this migration; SyncSources sorts those out once (a name that
-- isn't the old folder-based default was set by hand).
ALTER TABLE library_source ADD COLUMN name_custom INTEGER;

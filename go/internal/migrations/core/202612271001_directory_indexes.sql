-- +goose NO TRANSACTION
-- +goose Up
-- Directory search and pagination (plan v2 §4.2, PR-07, PR-08): the indexes the core_api directory functions of
-- 202612271000_core_api_directory.sql read, on the folded name keys core.name_fold / core.name_fold_last (defined
-- there). Spec 7.3: indexes on large tables are built CONCURRENTLY outside a transaction; each one is dropped first so
-- a re-run after a failed build (INVALID index) rebuilds it. Kept apart from the functions (concurrent.go).
--
-- Why new keys: the existing users_name_sort_idx (lower(name), id) uses the database collation (en_US.UTF-8 here), so
-- a LIKE prefix cannot use it, and lower() keeps the diacritics. The folded key with COLLATE "C" (byte order: stable
-- across glibc/ICU upgrades, "Đặng" sorts as "dang") serves the order, the keyset and a prefix range. The trigram
-- indexes on core.users.name are not used: a word search through them rechecks every candidate row by recomputing
-- the folded name (~7 us a row; 3,000 candidates for "nguyen van" at 50,000 users), which a range scan never does.

-- users: the directory order and the full-name prefix range, keyset (folded name, id). Covering (INCLUDE the columns
-- of users_directory): an index-only scan reads the folded key from the index instead of recomputing it per row.
DROP INDEX CONCURRENTLY IF EXISTS core.users_name_fold_idx;
CREATE INDEX CONCURRENTLY users_name_fold_idx ON core.users ((core.name_fold(name) COLLATE "C"), id)
    INCLUDE (name, status, created_at);
-- users: the last-word prefix range of a one-word search ("an" -> "Nguyễn Văn An"), then sorted on the folded name
-- read from the index.
DROP INDEX CONCURRENTLY IF EXISTS core.users_name_last_idx;
CREATE INDEX CONCURRENTLY users_name_last_idx ON core.users ((core.name_fold_last(name) COLLATE "C"),
    (core.name_fold(name) COLLATE "C"), id) INCLUDE (name, status, created_at);
-- groups: the order, the prefix range and the keyset of groups_search / groups_page (covering groups_public).
DROP INDEX CONCURRENTLY IF EXISTS core.groups_name_fold_idx;
CREATE INDEX CONCURRENTLY groups_name_fold_idx ON core.groups ((core.name_fold(name) COLLATE "C"), id)
    INCLUDE (name, source);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS core.groups_name_fold_idx;
DROP INDEX CONCURRENTLY IF EXISTS core.users_name_last_idx;
DROP INDEX CONCURRENTLY IF EXISTS core.users_name_fold_idx;

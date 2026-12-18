-- +goose Up
-- v2 review D3: the directory search folds the query's whitespace (runs become one space) but not the stored name's, so a
-- name saved as "Nguyễn  Văn" (two blanks) or "Văn<TAB>An" was not found by "van an", and the isolated, trusted and fake
-- directories could disagree about it. core.name_fold now folds the name the same way: every run of blanks, tabs, line
-- breaks, form feeds and vertical tabs (an explicit ASCII class, not \s, which follows the server locale) is one space,
-- outer blanks go. Other Unicode spaces (U+00A0 ...) are left as they are, like Go's moduletest.FoldName does.
-- core_api_search_term folds with the same function, so a query and a name can never be folded apart.
--
-- name_fold is the key of users_name_fold_idx / groups_name_fold_idx and of the word-suffix tables: they are rebuilt here
-- (REINDEX, and the tables recomputed) so that no key keeps the old fold. The lock is held for the rebuild only.

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.name_fold(p text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
RETURN pg_catalog.btrim(pg_catalog.regexp_replace(pg_catalog.lower(pg_catalog.translate(
         pg_catalog.regexp_replace(pg_catalog.normalize(p, 'NFD'), '[̀-ͯ]', '', 'g'), 'Đđ', 'Dd')),
         '[ \t\n\r\f\v]+', ' ', 'g'));
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.core_api_search_term(p_query text) RETURNS text
LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE q text := core.name_fold(coalesce(p_query, ''));
BEGIN
  IF q = '' OR length(q) > 100 THEN
    RAISE EXCEPTION 'core_api: p_query must have 1 to 100 characters' USING ERRCODE = '22023';
  END IF;
  RETURN replace(replace(replace(q, '\', '\\'), '%', '\%'), '_', '\_');
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_search_term(text) FROM PUBLIC;

REINDEX INDEX core.users_name_fold_idx;
REINDEX INDEX core.groups_name_fold_idx;

DELETE FROM core.user_name_words;
INSERT INTO core.user_name_words (user_id, pos, suffix, key)
SELECT u.id, w.pos, w.suffix, f.k FROM core.users u, LATERAL (SELECT core.name_fold(u.name) AS k) f, LATERAL core.name_word_suffixes(f.k) w;
DELETE FROM core.group_name_words;
INSERT INTO core.group_name_words (group_id, pos, suffix, key)
SELECT g.id, w.pos, w.suffix, f.k FROM core.groups g, LATERAL (SELECT core.name_fold(g.name) AS k) f, LATERAL core.name_word_suffixes(f.k) w;

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.name_fold(p text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
RETURN pg_catalog.btrim(pg_catalog.lower(pg_catalog.translate(
         pg_catalog.regexp_replace(pg_catalog.normalize(p, 'NFD'), '[̀-ͯ]', '', 'g'), 'Đđ', 'Dd')));
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.core_api_search_term(p_query text) RETURNS text
LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE q text := core.name_fold(btrim(regexp_replace(coalesce(p_query, ''), '\s+', ' ', 'g')));
BEGIN
  IF q = '' OR length(q) > 100 THEN
    RAISE EXCEPTION 'core_api: p_query must have 1 to 100 characters' USING ERRCODE = '22023';
  END IF;
  RETURN replace(replace(replace(q, '\', '\\'), '%', '\%'), '_', '\_');
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_search_term(text) FROM PUBLIC;
REINDEX INDEX core.users_name_fold_idx;
REINDEX INDEX core.groups_name_fold_idx;
DELETE FROM core.user_name_words;
INSERT INTO core.user_name_words (user_id, pos, suffix, key)
SELECT u.id, w.pos, w.suffix, f.k FROM core.users u, LATERAL (SELECT core.name_fold(u.name) AS k) f, LATERAL core.name_word_suffixes(f.k) w;
DELETE FROM core.group_name_words;
INSERT INTO core.group_name_words (group_id, pos, suffix, key)
SELECT g.id, w.pos, w.suffix, f.k FROM core.groups g, LATERAL (SELECT core.name_fold(g.name) AS k) f, LATERAL core.name_word_suffixes(f.k) w;

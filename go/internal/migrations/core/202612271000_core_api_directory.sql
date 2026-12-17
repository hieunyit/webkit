-- +goose Up
-- core_api directory functions (plan v2 §4.2, PR-07 user search and keyset pagination, PR-08 group and membership
-- API; contracts/core-api/catalog.yaml). Read-only, SECURITY DEFINER, search_path pg_catalog, pg_temp, every name
-- schema-qualified, EXECUTE revoked from PUBLIC.
--
-- Privilege (PR-04 rule, unchanged): a new core_api function is never granted until core.core_api_function_capability
-- maps it. Each function here maps to the core_read view whose rows it returns ('core_read:<view>'), so EXECUTE goes
-- only to a plugin role whose provisioned core_read lists that view and whose approval covers it
-- (core.plugin_core_api_allowed below); no new manifest field. In the body the function checks the caller again with
-- core.plugin_may_read('<view>') — the same gate as the view, so the same lifecycle (these four views are data
-- obligations: readable by a disabled or tripped plugin within its approval) — and raises 42501 instead of answering.
--
-- Data: exactly the columns of that view (users_directory, groups_public, group_members_public), never an e-mail
-- (users_contact stays the only source of e-mails; a search never looks at e-mails). Memberships expired at now() are
-- not returned (as group_members_public). The caller passes values only (a text, ids, a cursor, a limit), never an
-- SQL expression, an order or a user id to act as.
--
-- Pagination is keyset, with the id as tie-breaker (stable with duplicate names): users and groups by
-- (core.name_fold(name) COLLATE "C", id), the cursor being the name and id of the last row returned (the function
-- folds the name again); memberships by the other id. Hard limits in SQL: users/groups 1..100, memberships 1..200,
-- NULL = 50; a value outside raises 22023. No total count.

-- +goose StatementBegin
-- Folded name key for matching and ordering: Unicode NFD (NFC and decomposed input compare equal), combining marks
-- U+0300-U+036F removed (Vietnamese tones and vowel marks, Latin accents), Đ/đ -> d (not decomposable), lower case,
-- outer blanks trimmed. Letters that do not decompose (ø, æ, ß) stay as they are. IMMUTABLE with a SQL-standard body:
-- the functions it calls are bound at creation (no search_path lookup at run time) and the planner inlines it, so
-- the indexes of 202612271001_directory_indexes.sql match the queries. No extension (unaccent) is needed.
CREATE OR REPLACE FUNCTION core.name_fold(p text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
RETURN pg_catalog.btrim(pg_catalog.lower(pg_catalog.translate(
         pg_catalog.regexp_replace(pg_catalog.normalize(p, 'NFD'), '[\u0300-\u036f]', '', 'g'), 'Đđ', 'Dd')));
-- +goose StatementEnd

-- +goose StatementBegin
-- The last word of the folded name (the given name of a Vietnamese name, the family name of most Western ones): the
-- second entry point of a search besides the start of the name.
CREATE OR REPLACE FUNCTION core.name_fold_last(p text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
RETURN pg_catalog.regexp_replace(core.name_fold(p), '^.*\s', '');
-- +goose StatementEnd

-- +goose StatementBegin
-- The validated page size: NULL -> 50, otherwise 1..p_max or 22023.
CREATE OR REPLACE FUNCTION core.core_api_limit(p_limit integer, p_max integer) RETURNS integer
LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
BEGIN
  IF p_limit IS NULL THEN
    RETURN least(50, p_max);
  END IF;
  IF p_limit < 1 OR p_limit > p_max THEN
    RAISE EXCEPTION 'core_api: p_limit must be between 1 and %', p_max USING ERRCODE = '22023';
  END IF;
  RETURN p_limit;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_limit(integer, integer) FROM PUBLIC;

-- +goose StatementBegin
-- The folded search text, a LIKE pattern body (wildcards escaped), or 22023. Whitespace runs become one space.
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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.core_api_cursor(p_after_name text, p_after_id uuid) RETURNS text
LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
BEGIN
  IF (p_after_name IS NULL) <> (p_after_id IS NULL) THEN
    RAISE EXCEPTION 'core_api: p_after_name and p_after_id go together (both NULL for the first page)' USING ERRCODE = '22023';
  END IF;
  RETURN core.name_fold(p_after_name);
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_cursor(text, uuid) FROM PUBLIC;

-- +goose StatementBegin
-- Users whose folded name starts with the folded p_query ("nguyen van" finds "Nguyễn Văn An" and "Nguyen Van Binh"),
-- or, for a one-word p_query, whose last word does ("an" finds "Nguyễn Văn An", "mul" finds "Anna Müller"); a
-- p_query that is a uuid finds that user (first page only). Ordered by (folded name, id); next page: p_after_name /
-- p_after_id = name / id of the last row. Columns of users_directory.
-- Plan: each branch is a range scan of its covering index (users_name_fold_idx, users_name_last_idx: index-only, the
-- folded keys are read from the index, never recomputed per row), LIMIT n each, then the union is cut to n. Planned
-- with the actual values (EXECUTE ... USING) so a range is a range, not a generic plan. enable_seqscan and
-- enable_bitmapscan off (this function only): both would read the heap and recompute the folded name of every row
-- they filter or sort (~7 us a row, 350 ms for a frequent letter at 50,000 users); the planner does not know an
-- index-only scan avoids that.
CREATE OR REPLACE FUNCTION core_api.users_search(p_query text, p_after_name text, p_after_id uuid, p_limit integer)
RETURNS TABLE (id uuid, name text, status text, created_at timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
SET enable_seqscan = off SET enable_bitmapscan = off AS $fn$
DECLARE n integer; t text; c text; keyset text := ''; last text := '';
BEGIN
  IF NOT core.plugin_may_read('users_directory') THEN
    RAISE EXCEPTION 'core_api: users_search needs core_read users_directory' USING ERRCODE = '42501';
  END IF;
  n := core.core_api_limit(p_limit, 100);
  c := core.core_api_cursor(p_after_name, p_after_id);
  IF btrim(coalesce(p_query, '')) ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN
    RETURN QUERY SELECT u.id, u.name, u.status, u.created_at FROM core.users u
                  WHERE u.id = btrim(p_query)::uuid AND p_after_id IS NULL;
    RETURN;
  END IF;
  t := core.core_api_search_term(p_query) || '%';
  IF c IS NOT NULL THEN
    keyset := ' AND (core.name_fold(u.name) COLLATE "C", u.id) > ($2 COLLATE "C", $3)';
  END IF;
  IF position(' ' IN t) = 0 THEN
    last := ' UNION ALL (SELECT u.id, u.name, u.status, u.created_at, core.name_fold(u.name) COLLATE "C" AS k
        FROM core.users u WHERE core.name_fold_last(u.name) COLLATE "C" LIKE $1
         AND core.name_fold(u.name) COLLATE "C" NOT LIKE $1' || keyset || ' ORDER BY 5, 1 LIMIT $4)';
  END IF;
  RETURN QUERY EXECUTE
    'SELECT s.id, s.name, s.status, s.created_at FROM (
       (SELECT u.id, u.name, u.status, u.created_at, core.name_fold(u.name) COLLATE "C" AS k
          FROM core.users u WHERE core.name_fold(u.name) COLLATE "C" LIKE $1' || keyset || ' ORDER BY 5, 1 LIMIT $4)'
    || last || ') s ORDER BY s.k, s.id LIMIT $4'
    USING t, c, p_after_id, n;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.users_search(text, text, uuid, integer) FROM PUBLIC;

-- +goose StatementBegin
-- The user directory in (folded name, id) order, keyset. Columns of users_directory.
CREATE OR REPLACE FUNCTION core_api.users_page(p_after_name text, p_after_id uuid, p_limit integer)
RETURNS TABLE (id uuid, name text, status text, created_at timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE n integer; c text;
BEGIN
  IF NOT core.plugin_may_read('users_directory') THEN
    RAISE EXCEPTION 'core_api: users_page needs core_read users_directory' USING ERRCODE = '42501';
  END IF;
  n := core.core_api_limit(p_limit, 100);
  c := core.core_api_cursor(p_after_name, p_after_id);
  IF c IS NULL THEN
    RETURN QUERY SELECT u.id, u.name, u.status, u.created_at FROM core.users u
                  ORDER BY core.name_fold(u.name) COLLATE "C", u.id LIMIT n;
  ELSE
    RETURN QUERY SELECT u.id, u.name, u.status, u.created_at FROM core.users u
                  WHERE (core.name_fold(u.name) COLLATE "C", u.id) > (c COLLATE "C", p_after_id)
                  ORDER BY core.name_fold(u.name) COLLATE "C", u.id LIMIT n;
  END IF;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.users_page(text, uuid, integer) FROM PUBLIC;

-- +goose StatementBegin
-- Groups whose folded name starts with the folded p_query or has a word that does ("ha noi" finds "Phòng Hà Nội 012");
-- a uuid finds that group. Ordered and paged as users_search. Columns of groups_public. Groups are few (thousands):
-- the plan walks groups_name_fold_idx in order, index-only (the folded name is read from the index), up to the limit;
-- seq and bitmap scans off for the same reason as users_search (a search without match: 2.6 ms instead of 135 ms).
CREATE OR REPLACE FUNCTION core_api.groups_search(p_query text, p_after_name text, p_after_id uuid, p_limit integer)
RETURNS TABLE (id uuid, name text, source text)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
SET enable_seqscan = off SET enable_bitmapscan = off AS $fn$
DECLARE n integer; t text; c text; keyset text := '';
BEGIN
  IF NOT core.plugin_may_read('groups_public') THEN
    RAISE EXCEPTION 'core_api: groups_search needs core_read groups_public' USING ERRCODE = '42501';
  END IF;
  n := core.core_api_limit(p_limit, 100);
  c := core.core_api_cursor(p_after_name, p_after_id);
  IF btrim(coalesce(p_query, '')) ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN
    RETURN QUERY SELECT g.id, g.name, g.source FROM core.groups g WHERE g.id = btrim(p_query)::uuid AND p_after_id IS NULL;
    RETURN;
  END IF;
  t := core.core_api_search_term(p_query);
  IF c IS NOT NULL THEN
    keyset := ' AND (core.name_fold(g.name) COLLATE "C", g.id) > ($3 COLLATE "C", $4)';
  END IF;
  RETURN QUERY EXECUTE
    'SELECT g.id, g.name, g.source FROM core.groups g
      WHERE (core.name_fold(g.name) COLLATE "C" LIKE $1 OR core.name_fold(g.name) COLLATE "C" LIKE $2)' || keyset ||
    ' ORDER BY core.name_fold(g.name) COLLATE "C", g.id LIMIT $5'
    USING t || '%', '% ' || t || '%', c, p_after_id, n;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.groups_search(text, text, uuid, integer) FROM PUBLIC;

-- +goose StatementBegin
-- Every group in (folded name, id) order, keyset. Columns of groups_public.
CREATE OR REPLACE FUNCTION core_api.groups_page(p_after_name text, p_after_id uuid, p_limit integer)
RETURNS TABLE (id uuid, name text, source text)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE n integer; c text;
BEGIN
  IF NOT core.plugin_may_read('groups_public') THEN
    RAISE EXCEPTION 'core_api: groups_page needs core_read groups_public' USING ERRCODE = '42501';
  END IF;
  n := core.core_api_limit(p_limit, 100);
  c := core.core_api_cursor(p_after_name, p_after_id);
  IF c IS NULL THEN
    RETURN QUERY SELECT g.id, g.name, g.source FROM core.groups g
                  ORDER BY core.name_fold(g.name) COLLATE "C", g.id LIMIT n;
  ELSE
    RETURN QUERY SELECT g.id, g.name, g.source FROM core.groups g
                  WHERE (core.name_fold(g.name) COLLATE "C", g.id) > (c COLLATE "C", p_after_id)
                  ORDER BY core.name_fold(g.name) COLLATE "C", g.id LIMIT n;
  END IF;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.groups_page(text, uuid, integer) FROM PUBLIC;

-- +goose StatementBegin
-- Non-expired members of p_group in user_id order, keyset on user_id (p_after: the last user_id returned). Columns of
-- group_members_public. Names: one batch read of users_public / users_directory with = ANY of the page's ids.
CREATE OR REPLACE FUNCTION core_api.group_members_page(p_group uuid, p_after uuid, p_limit integer)
RETURNS TABLE (group_id uuid, user_id uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE n integer;
BEGIN
  IF NOT core.plugin_may_read('group_members_public') THEN
    RAISE EXCEPTION 'core_api: group_members_page needs core_read group_members_public' USING ERRCODE = '42501';
  END IF;
  n := core.core_api_limit(p_limit, 200);
  IF p_after IS NULL THEN
    RETURN QUERY SELECT m.group_id, m.user_id FROM core.group_members m
                  WHERE m.group_id = p_group AND (m.expires_at IS NULL OR m.expires_at > now())
                  ORDER BY m.user_id LIMIT n;
  ELSE
    RETURN QUERY SELECT m.group_id, m.user_id FROM core.group_members m
                  WHERE m.group_id = p_group AND m.user_id > p_after AND (m.expires_at IS NULL OR m.expires_at > now())
                  ORDER BY m.user_id LIMIT n;
  END IF;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.group_members_page(uuid, uuid, integer) FROM PUBLIC;

-- +goose StatementBegin
-- Non-expired groups of p_user in group_id order, keyset on group_id. Columns of group_members_public.
CREATE OR REPLACE FUNCTION core_api.user_groups_page(p_user uuid, p_after uuid, p_limit integer)
RETURNS TABLE (group_id uuid, user_id uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE n integer;
BEGIN
  IF NOT core.plugin_may_read('group_members_public') THEN
    RAISE EXCEPTION 'core_api: user_groups_page needs core_read group_members_public' USING ERRCODE = '42501';
  END IF;
  n := core.core_api_limit(p_limit, 200);
  RETURN QUERY SELECT m.group_id, m.user_id FROM core.group_members m
                WHERE m.user_id = p_user AND (p_after IS NULL OR m.group_id > p_after)
                  AND (m.expires_at IS NULL OR m.expires_at > now())
                ORDER BY m.group_id LIMIT n;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.user_groups_page(uuid, uuid, integer) FROM PUBLIC;

-- +goose StatementBegin
-- Whether p_user is a non-expired member of p_group (false for unknown ids).
CREATE OR REPLACE FUNCTION core_api.group_has_member(p_group uuid, p_user uuid) RETURNS boolean
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
BEGIN
  IF NOT core.plugin_may_read('group_members_public') THEN
    RAISE EXCEPTION 'core_api: group_has_member needs core_read group_members_public' USING ERRCODE = '42501';
  END IF;
  RETURN EXISTS (SELECT 1 FROM core.group_members m
                  WHERE m.group_id = p_group AND m.user_id = p_user AND (m.expires_at IS NULL OR m.expires_at > now()));
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.group_has_member(uuid, uuid) FROM PUBLIC;

-- +goose StatementBegin
-- 202612261000_core_api_grants.sql plus the directory functions ('core_read:<view>': granted with the approved view).
CREATE OR REPLACE FUNCTION core.core_api_function_capability(p_name text) RETURNS text
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT CASE p_name WHEN 'publish_event'      THEN 'events_publish'
                     WHEN 'enqueue_job'        THEN 'jobs'
                     WHEN 'audit_append'       THEN 'audit_actions'
                     WHEN 'notify_send'        THEN 'notify'
                     WHEN 'users_search'       THEN 'core_read:users_directory'
                     WHEN 'users_page'         THEN 'core_read:users_directory'
                     WHEN 'groups_search'      THEN 'core_read:groups_public'
                     WHEN 'groups_page'        THEN 'core_read:groups_public'
                     WHEN 'group_members_page' THEN 'core_read:group_members_public'
                     WHEN 'user_groups_page'   THEN 'core_read:group_members_public'
                     WHEN 'group_has_member'   THEN 'core_read:group_members_public' END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_function_capability(text) FROM PUBLIC;

-- +goose StatementBegin
-- As 202612261000_core_api_grants.sql, plus the capability 'core_read:<view>' for every view of the provisioned
-- core_read that the approval covers (no core.plugins row: first start, the provisioned list). A view's SELECT still
-- follows the provisioned core_read alone (the approval stays its row gate); a function's EXECUTE needs the approval.
CREATE OR REPLACE FUNCTION core.plugin_core_api_allowed(p_plugin text) RETURNS text[]
LANGUAGE plpgsql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; a jsonb; caps text[] := '{}'; reads text[];
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE plugin_id = p_plugin;
  IF NOT FOUND THEN
    RETURN '{}';
  END IF;
  reads := g.core_read;
  SELECT p.approved_capabilities INTO a FROM core.plugins p WHERE p.id = p_plugin;
  IF FOUND THEN
    a := coalesce(a, '{}'::jsonb);
    g.audit_actions  := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
    g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
    g.jobs           := core.plugin_approved_list(g.jobs, a -> 'jobs');
    g.notify         := g.notify AND coalesce(a -> 'notify' = 'true'::jsonb, false);
    reads            := core.plugin_approved_list(g.core_read, a -> 'core_read');
    -- g.core_read is not narrowed: the approval of a view is the row gate of core.plugin_may_read
  END IF;
  IF cardinality(g.audit_actions) > 0 THEN caps := caps || 'audit_actions'::text; END IF;
  IF cardinality(g.events_publish) > 0 THEN caps := caps || 'events_publish'::text; END IF;
  IF cardinality(g.jobs) > 0 THEN caps := caps || 'jobs'::text; END IF;
  IF g.notify THEN caps := caps || 'notify'::text; END IF;
  caps := caps || ARRAY(SELECT 'core_read:' || v FROM unnest(coalesce(reads, '{}')) v);
  RETURN ARRAY(
    SELECT c.relname::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
     WHERE n.nspname = 'core_api' AND c.relkind = 'v' AND c.relname::text = ANY (g.core_read)
    UNION
    SELECT p.proname::text FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
     WHERE n.nspname = 'core_api' AND core.core_api_function_capability(p.proname::text) = ANY (caps)
    ORDER BY 1);
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_core_api_allowed(text) FROM PUBLIC;

-- Plugin roles already approved for these views get EXECUTE now (the next migrate job and core start re-run it).
SELECT core.plugin_core_api_apply();

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.core_api_function_capability(p_name text) RETURNS text
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT CASE p_name WHEN 'publish_event' THEN 'events_publish'
                     WHEN 'enqueue_job'   THEN 'jobs'
                     WHEN 'audit_append'  THEN 'audit_actions'
                     WHEN 'notify_send'   THEN 'notify' END
$fn$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_core_api_allowed(p_plugin text) RETURNS text[]
LANGUAGE plpgsql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; a jsonb; caps text[] := '{}';
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE plugin_id = p_plugin;
  IF NOT FOUND THEN
    RETURN '{}';
  END IF;
  SELECT p.approved_capabilities INTO a FROM core.plugins p WHERE p.id = p_plugin;
  IF FOUND THEN
    a := coalesce(a, '{}'::jsonb);
    g.audit_actions  := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
    g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
    g.jobs           := core.plugin_approved_list(g.jobs, a -> 'jobs');
    g.notify         := g.notify AND coalesce(a -> 'notify' = 'true'::jsonb, false);
  END IF;
  IF cardinality(g.audit_actions) > 0 THEN caps := caps || 'audit_actions'::text; END IF;
  IF cardinality(g.events_publish) > 0 THEN caps := caps || 'events_publish'::text; END IF;
  IF cardinality(g.jobs) > 0 THEN caps := caps || 'jobs'::text; END IF;
  IF g.notify THEN caps := caps || 'notify'::text; END IF;
  RETURN ARRAY(
    SELECT c.relname::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
     WHERE n.nspname = 'core_api' AND c.relkind = 'v' AND c.relname::text = ANY (g.core_read)
    UNION
    SELECT p.proname::text FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
     WHERE n.nspname = 'core_api' AND core.core_api_function_capability(p.proname::text) = ANY (caps)
    ORDER BY 1);
END $fn$;
-- +goose StatementEnd
DROP FUNCTION IF EXISTS core_api.group_has_member(uuid, uuid);
DROP FUNCTION IF EXISTS core_api.user_groups_page(uuid, uuid, integer);
DROP FUNCTION IF EXISTS core_api.group_members_page(uuid, uuid, integer);
DROP FUNCTION IF EXISTS core_api.groups_page(text, uuid, integer);
DROP FUNCTION IF EXISTS core_api.groups_search(text, text, uuid, integer);
DROP FUNCTION IF EXISTS core_api.users_page(text, uuid, integer);
DROP FUNCTION IF EXISTS core_api.users_search(text, text, uuid, integer);
DROP FUNCTION IF EXISTS core.core_api_cursor(text, uuid);
DROP FUNCTION IF EXISTS core.core_api_search_term(text);
DROP FUNCTION IF EXISTS core.core_api_limit(integer, integer);
-- Last: the indexes of 202612271001_directory_indexes.sql use these two (its Down runs first and drops them).
DROP FUNCTION IF EXISTS core.name_fold_last(text);
DROP FUNCTION IF EXISTS core.name_fold(text);

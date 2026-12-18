# core_api directory functions: search and pagination (PR-07, PR-08)

Plan v2 §4.2. Seven read functions in schema `core_api` for user pickers, directories and group membership, added by
`go/internal/migrations/core/202612271000_core_api_directory.sql` (functions) and `202612271001_directory_indexes.sql`
(indexes). They are in `contracts/core-api/catalog.yaml` (lifecycle `experimental`: the signatures may still change once, with
a catalog entry, before they become `stable`). The Go SDK over them is `Deps.Directory` (section "Go SDK" below).

Every SQL block of this page runs in `TestCoreAPIDirectoryGuideSQL` (`go/internal/platform/pluginiso`) against the
migrated schema.

## What a plugin needs

No new manifest field. Each function returns the rows of one `core_read` view and is granted with it:

| Function | Returns (the view's columns) | Needs `capabilities.core_read` | Limit |
|---|---|---|---:|
| `users_search(p_query text, p_after_name text, p_after_id uuid, p_limit integer)` | `id, name, status, created_at` | `users_directory` | 1..100 |
| `users_page(p_after_name text, p_after_id uuid, p_limit integer)` | `id, name, status, created_at` | `users_directory` | 1..100 |
| `groups_search(p_query text, p_after_name text, p_after_id uuid, p_limit integer)` | `id, name, source` | `groups_public` | 1..100 |
| `groups_page(p_after_name text, p_after_id uuid, p_limit integer)` | `id, name, source` | `groups_public` | 1..100 |
| `group_members_page(p_group uuid, p_after uuid, p_limit integer)` | `group_id, user_id` | `group_members_public` | 1..200 |
| `user_groups_page(p_user uuid, p_after uuid, p_limit integer)` | `group_id, user_id` | `group_members_public` | 1..200 |
| `group_has_member(p_group uuid, p_user uuid)` | `boolean` | `group_members_public` | 1 |

- **Grant**: `EXECUTE` only for a plugin role whose provisioned `core_read` lists the view **and** whose approval covers
  it (`core.core_api_function_grants` maps each function to `core_read:<view>`; `pluginiso.Provision` and
  `core.plugin_core_api_apply` grant it, PR-04 rules). A plugin with `users_public` only gets neither users function:
  enumerating or searching the directory is `users_directory`.
- **Gate**: the function checks its caller with `core.plugin_may_read('<view>')`, exactly like the view, and raises
  `42501` instead of answering. The four views are data obligations, so a disabled or tripped plugin keeps these
  functions within its approval (the PR-05 lifecycle matrix covers every function).
- **Data**: never an e-mail (`users_contact` stays the only source; a search never looks at e-mails), never an expired
  membership (`expires_at <= now()`), nothing but the view's columns. The caller passes values only: no SQL
  expression, no order, no user id to act as.
- **Errors**: `22023` for a limit outside the range (NULL = 50), an empty or longer than 100 characters `p_query`, or a
  cursor with only one of its two parts.

## Matching (`users_search`, `groups_search`)

Names and the query are folded by `core.name_fold`: Unicode NFD (NFC and decomposed input are the same), combining
marks U+0300-U+036F removed (Vietnamese tones and vowel marks, Latin accents), `Đ/đ` -> `d`, lower case, blanks
trimmed, and every run of blanks, tabs and line breaks (`[ \t\n\r\f\v]+`) one space, in the stored name as well as the query (other Unicode spaces such as U+00A0 are kept). `Nguyễn`, `nguyen`, `NGUYỄN` and an NFD `Nguyễn` are the same
key. Letters that do not decompose (`ø`, `æ`, `ß`) are kept.

- `users_search`: the folded name **starts with** the query, or **any of its words** does (`nguyen van` finds every
  `Nguyễn Văn …`; `van` and `van an` find `Nguyễn Văn An`, `an` finds `Nguyễn Văn An` and `Anna Müller`; a multi-word
  query matches consecutive words). A substring that is not the start of a word (`uyen`) does not match. A query that is
  a uuid returns that user. Words are separated by a single blank of the folded name.
- `groups_search`: the same rule for groups (`ha noi` and `noi` find `Phòng Hà Nội 012`).
- `%` and `_` are literal.

## Pagination

Keyset, never `OFFSET`, never a total count. Users and groups are ordered by `(core.name_fold(name) COLLATE "C", id)`:
the id breaks ties between equal names, so a page never repeats or skips a row. The next page takes the `name` and `id`
of the last row of the previous one (the function folds the name again). Memberships are ordered by the other id:
`p_after` is the last `user_id` (`group_members_page`) or `group_id` (`user_groups_page`).

```sql
-- a picker: the first 20 users whose name (or one of its words) starts with what was typed
SELECT id, name, status FROM core_api.users_search('nguyen van', NULL, NULL, 20);
```

```sql
-- the next page: name and id of the last row of the previous page
SELECT id, name, status
  FROM core_api.users_search('nguyen van', 'Nguyễn Văn An', 'f4f0f9a2-6a50-4ad2-9a51-6fcb59a6b8f1', 20);
```

```sql
-- the directory, 100 at a time, then from a cursor
SELECT id, name, status, created_at FROM core_api.users_page(NULL, NULL, 100);
SELECT id, name, status, created_at FROM core_api.users_page('Trần Thị Bình', 'f4f0f9a2-6a50-4ad2-9a51-6fcb59a6b8f1', 100);
```

```sql
-- groups
SELECT id, name, source FROM core_api.groups_search('hà nội', NULL, NULL, 20);
SELECT id, name, source FROM core_api.groups_page(NULL, NULL, 100);
```

```sql
-- membership: one page of members, the groups of a user, one check
SELECT group_id, user_id FROM core_api.group_members_page('9b2f6c3e-0d5a-4f7e-8c1b-2a3d4e5f6a7b', NULL, 200);
SELECT group_id, user_id FROM core_api.user_groups_page('f4f0f9a2-6a50-4ad2-9a51-6fcb59a6b8f1', NULL, 200);
SELECT core_api.group_has_member('9b2f6c3e-0d5a-4f7e-8c1b-2a3d4e5f6a7b', 'f4f0f9a2-6a50-4ad2-9a51-6fcb59a6b8f1');
```

Member names: one page of ids, then **one** batch read of `users_directory` (or `users_public`) by primary key. Never a
JOIN with the view, never a query per member (N+1):

```sql
WITH page AS (
  SELECT user_id FROM core_api.group_members_page('9b2f6c3e-0d5a-4f7e-8c1b-2a3d4e5f6a7b', NULL, 200)
)
SELECT u.id, u.name, u.status
  FROM core_api.users_directory u
 WHERE u.id = ANY (ARRAY(SELECT user_id FROM page));
```

(In Go: run the page, collect the ids, then `WHERE id = ANY($1)`; the benchmark's two-step query does exactly that.)
`group_has_member` answers one pair; to filter many of your rows by membership, read the group's members page by
page (or `group_members_public` with `= ANY` of your ids), not one call per row.

Members sorted by **name** are not offered: that needs every member joined to `core.users` before the limit (plan
§4.1); page by id and sort the page in the UI, or use `users_search` for a picker.

## When to use what

| Need | Use |
|---|---|
| one user / group by id | `users_public` / `groups_public` `WHERE id = $1` |
| names for a page of your rows (≤ 500 ids) | `users_public` `WHERE id = ANY($1)` (batch; no `users_by_ids` function: the view with `= ANY` uses the primary key, 3.9 ms p50 / 5.3 ms p95 for 100 ids) |
| a picker, a "find user" box | `users_search` / `groups_search` |
| a directory or a group list | `users_page` / `groups_page` |
| members of a group, groups of a user | `group_members_page` / `user_groups_page` |
| is X in group G | `group_has_member` |

Do not search or sort by name through the views (`ILIKE`, `ORDER BY name` on `users_public` / `users_directory`): the
`security_barrier` keeps PostgreSQL from using an index there (sequential scan of `core.users`, see
`docs/guides/plugin-isolation.md`).

## Go SDK: `Deps.Directory` (PR-10)

Plan v2 §5.2. `go/module/directory.go` (public; no internal import) wraps the functions above for an isolated plugin.
Raw SQL on `core_api` keeps working: the SDK runs the same statements on the same pool.

```go
type Directory struct {
	Users       DirectoryUsers       // Get, GetMany, Search, Page
	Groups      DirectoryGroups      // Get, GetMany, Search, Page
	Memberships DirectoryMemberships // MembersPage, UserGroupsPage, HasMember
}

Users.Get(ctx, id) (DirectoryUser, error)                                   // ErrNotFound
Users.GetMany(ctx, ids) (map[uuid.UUID]DirectoryUser, error)                 // ≤ 500 distinct ids
Users.Search(ctx, query, PageRequest{After, Limit}) (Page[DirectoryUser], error)
Users.Page(ctx, PageRequest) (Page[DirectoryUser], error)
Memberships.MembersPage(ctx, groupID, PageRequest) (Page[GroupMembership], error)
Memberships.UserGroupsPage(ctx, userID, PageRequest) (Page[GroupMembership], error)
Memberships.HasMember(ctx, groupID, userID) (bool, error)

module.BatchLoad(ctx, keys, chunk, fetch)   // dedupe, drop zero keys, one fetch per chunk
module.LoadUsers / LoadGroups / UserNames   // GetMany in chunks of 500
```

| Call | SQL | Needs `core_read` (approved) | Limit (`PageRequest.Limit`) |
|---|---|---|---|
| `Users.Get`, `Users.GetMany` | `users_directory` (else `users_public`, `CreatedAt` zero) `WHERE id = ANY($1)` | `users_directory` or `users_public` | ≤ 500 ids |
| `Users.Search`, `Users.Page` | `users_search`, `users_page` | `users_directory` | default 50, max 100 |
| `Groups.Get`, `Groups.GetMany` | `groups_public WHERE id = ANY($1)` | `groups_public` | ≤ 500 ids |
| `Groups.Search`, `Groups.Page` | `groups_search`, `groups_page` | `groups_public` | default 50, max 100 |
| `Memberships.MembersPage`, `UserGroupsPage` | `group_members_page`, `user_groups_page` | `group_members_public` | default 50, max 200 |
| `Memberships.HasMember` | `group_has_member` | `group_members_public` | 1 |

Plan names: `Users.List` = `Users.Page`, `Memberships.ListByGroup` / `ListByUser` / `Contains` = `MembersPage` /
`UserGroupsPage` / `HasMember`.

- **Pages**: `Page[T]{Items, Next}`. `Next` is an opaque `Cursor` (the keyset of the last row: name and id, or the
  membership id); pass it as `PageRequest.After`; empty on the last page. The SDK reads one row ahead (limit+1, no
  `COUNT`), so `Next` is set only when a row follows and the last page is never empty (at the SQL ceiling of 100 or 200
  rows a full page costs one extra one-row probe query). A cursor of another call (users vs groups vs memberships) or a damaged one is `ErrInvalidArgument`. Cursors
  are not signed: they only position the plugin's own walk, which raw SQL could start anywhere. A limit ≤ 0 is 50, a
  limit above the maximum is the maximum (no error).
- **Errors**: `*module.PermissionError` (`errors.Is(err, module.ErrPermissionDenied)`, `Permission` =
  `core_read:<view>`) for a capability not approved or a SQLSTATE 42501; `module.ErrNotFound` (`Get`);
  `module.ErrInvalidArgument` (empty search text, 22023 / 22021 / 22P02 / 54000, more than 500 ids, a bad cursor or
  range); `module.ErrUnavailable` (connection, pool, `statement_timeout`, call timeout; a timeout also matches
  `context.DeadlineExceeded`); a cancelled `ctx` returns `context.Canceled`. One call gets at most
  `module.DirectoryTimeout` (5 s) when `ctx` has no earlier deadline.
- **Data**: never an e-mail (`Deps.Users` with `users_contact` stays the only way), never an expired membership,
  no cache.

**Where it runs.** Isolated plugin: `pluginiso.Builder` wires it on the plugin's own pool, as `webkit_plugin_<id>`;
`plugins.Manager.Seal` wraps it in closures (P7). Before each query the SDK checks the plugin's effective `core_read`
(manifest narrowed to the approval, re-read on every call: an approval applies without a restart) and returns the
`PermissionError` without a query; the database then decides again (EXECUTE of PR-04, `core.plugin_may_read`), so a
wrong Go-level list could never read more (`TestPR10_DirectorySDKAsPluginRole` runs every call with a list that claims
every view: functions answer 42501, view reads answer no row). A plugin that is not approved for a view never gets an
empty result for it: an empty page always means the directory has no such row.

**Trusted plugin** (plan v2 A3): `Builder.BuildTrusted` wires the same interface with `DirectorySDK{Direct: true}` on the
plugin's pool, which is the core role. It reads `core.users`, `core.groups` and `core.group_members` with the statements
of the functions (same folding, order, keyset, limits 100 / 200, expired memberships dropped, a uuid finds that row) and
needs **no** `EXECUTE` on `core_api` (the functions belong to the migrate role and stay that way: no migration, no new
grant). The row gate is the approved `core_read` checked in Go, the counterpart of `core.plugin_may_read`; without it the
calls return the same `*PermissionError` as an isolated plugin. `TestA3_TrustedDirectoryParity` runs one contract on both
adapters (same items, cursors and error classes). `Deps.CoreStats` stays nil for a trusted plugin (the statistics
functions refuse a core role; use `Deps.Datasets` with an actor). Core components and plain modules keep `Directory`
zero and read `core.*` with SQL.

**Ask before you sync** (plan v2 A1): `deps.Capabilities.Has(module.CapUsersDirectory)` and
`deps.Capabilities.Require(module.CapUsersDirectory)` (a `*PermissionError`) answer from the same effective capabilities.
A job that mirrors the directory must `Require` first, or treat `ErrPermissionDenied` as "stop", and never read an empty
list as "everyone was deleted".

**Enrichment two-step** (plan §4.3): a page of the plugin's rows, then one `UserNames` / `LoadUsers` for their owner
ids (deduplicated, `uuid.Nil` skipped, 500 per query). Never a query per row, never a JOIN with the views.

```go
names, err := module.UserNames(ctx, deps.Directory.Users, ownerIDs)
```

**Statistics** (`Deps.CoreStats`, `docs/guides/reporting.md` §3): `AuditRange(ctx, StatsRange{From, To})` /
`LoginsRange(...)` over `stats_audit_range` / `stats_logins_range`. UTC days, `[From, To)`; zero range = the last 30
days including today; only `From` or only `To` = 30 days from / before it; a `To` with a time of day includes that day;
more than 366 days, empty or reversed is `ErrInvalidArgument` before any query. Needs the approved `core_read`
`stats_audit_daily` / `stats_logins_daily` and an active plugin. For numbers shown to a person use `Deps.Datasets`.

**Tests**: `go/module/moduletest` (light, no core, no database) has an in-memory fake, `moduletest.NewDirectory()` (`AddUser`, `AddGroup`, `AddMember`,
`Deny(view...)`, `FailWith(err)`, `Calls()` to assert batch loading; `.Directory()` goes in `module.Deps`), with the
same folding, order, limits and errors, and `moduletest.CoreStats` (`testkit.NewDirectory` / `testkit.CoreStats` are wrappers). `Example_enrichment` and
`Example_picker` (`go/module/moduletest/directory_test.go`) are compiled and run by `go test ./go/module/moduletest`.

## Indexes and plans

- `users_name_fold_idx` on `core.users ((core.name_fold(name) COLLATE "C"), id) INCLUDE (name, status, created_at)`:
  directory order, keyset, prefix range. `COLLATE "C"` lets `LIKE 'x%'` become a range and keeps the order stable
  across glibc/ICU upgrades; the INCLUDE makes every scan index-only, so the folded key is read from the index instead
  of recomputed (~7 µs a row).
- `core.user_name_words` / `core.group_name_words` (B1, migration `202612281300`): one row per word after the first of a
  folded name (its suffix from that word, `(suffix, key, id)` index, kept by triggers on `core.users.name` /
  `core.groups.name`). A term is a prefix range of that index: exact, index-only, no recheck. A rare term is answered by
  it; a common one by an in-order walk of `users_name_fold_idx` that stops at the first `limit` matches (the function
  counts the index entries of the term first, up to 1,500 for users / 600 for groups, to choose). `users_name_last_idx`
  of PR-07 is dropped (its range is a special case).
- `groups_name_fold_idx` on `core.groups ((core.name_fold(name) COLLATE "C"), id) INCLUDE (name, source)`.
- Memberships use the existing `group_members_pkey (group_id, user_id)` and `group_members_user_idx (user_id)`.

Not used: the existing `users_name_sort_idx (lower(name), id)` (database collation: no prefix range, no diacritics
folding) and trigram / full-text GIN indexes (smaller, but they recheck every candidate by recomputing the folded name
from the heap, 7-27 us a row: a few thousand candidates of a middle-word term cost 120-160 ms at 500,000 users; B1
benchmark in `docs/architecture/v2-open-decisions.md`). The search functions run with
`enable_seqscan` and `enable_bitmapscan` off (function-level `SET`): both would recompute the key per row, which the
planner does not cost. The inner plans were captured with `auto_explain.log_nested_statements` (a Function Scan
alone says nothing).

## Benchmark (Standard: 50,000 users, 5,000 groups, 200,000 memberships)

`tools/core-api-bench` (query files `16*`-`19*`, each with a `ref.*` twin on the base tables that returned the same
rows; outputs in `tools/core-api-bench/baselines/standard-directory/`), PostgreSQL 16.15, plugin role `webkit_plugin_corebench`, client wall time in ms, warm. "Before" is the same
need through the views on the base branch (same host, same day). Budgets: plan v2 §8.1 (p95).

| Need | Before (view) p50 / p95 | After (function) p50 / p95 / p99 | Budget p95 |
|---|---:|---:|---:|
| user search, selective (`Trương Gia`) | 70.4 / 121.8 | 3.13 / 4.19 / 5.73 | 15 |
| user search, low selectivity (`Nguyễn`) | 96.9 / 163.8 | 3.84 / 5.50 / 6.04 | 15 |
| user search, no match | 62.4 / 110.2 | 3.53 / 5.03 / 5.37 | 15 |
| user search, unaccented (`Nguyen Van`) | 66.9 / 122.6 | 2.95 / 4.23 / 5.55 | 15 |
| user search, one word matching last words (`Hương`) | 76.2 / 131.4 (contains) | 6.78 / 8.97 / 13.26 | 15 |
| directory first page (50) | 69.0 / 123.4 | 2.59 / 3.57 / 4.46 | 15 |
| directory page after a mid cursor (50) | 99.8 / 179.0 | 2.72 / 3.80 / 4.36 | 15 |
| group search (`Phòng Hà`) | 14.7 / 19.3 | 4.63 / 5.63 / 6.78 | 15 |
| group list first page (100) | - | 2.41 / 3.06 / 3.49 | 15 |
| members of the biggest group, page of 200 after a cursor | 11.7 / 14.5 | 2.67 / 3.49 / 4.12 | 20 |
| members page + names (two-step `= ANY`) | 60.7 / 95.7 (JOIN by name) | 8.50 / 11.04 / 14.54 | 20 |
| groups of a user | 5.1 / 7.7 (JOIN) | 2.24 / 2.77 / 3.25 | 20 |
| membership check | - | 2.27 / 3.12 / 3.55 | 5 |

Not measured: Large (500,000 users; the plans are index range scans bounded by the limit, except `groups_search`,
which walks the group index: ~0.4 µs a group), API end-to-end latency.

Concurrency (one plugin pool of 4, 10 s): `users_search` selective 1,249 q/s (4 workers, p95 4.52 ms; the view query:
49 q/s), `users_page` 1,466 q/s, `group_members_page` 1,182 q/s, no errors.

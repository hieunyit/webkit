# Standard runs of the core_api directory functions (PR-07, PR-08), 2026-12-17/18

Same host and conditions as `../standard/` (see `env.txt` files: shared PostgreSQL 16.15, load average 2-5).

| file | run | code |
|---|---|---|
| `before-summary.md`, `before-env.txt` | `run.sh standard -- -only 'search\|directory\|group_members\|groups_of_user\|lookup\|batch'` | base branch `feat/core-api-grants` (894cac9), views only |
| `summary.md`, `env.txt` | the same plus the new query files 16-19 | this branch (migrations 202612271000, 202612271001) |
| `users_search-summary.md`, `users_search-env.txt` | `-only users_search` | this branch, `ref.users_search.*` rewritten to the final matching rule |

The `users_search` rows of `summary.md` were compared with an earlier draft of the `ref.users_search.*` queries
(any-word prefix); the business results were identical for those parameters, but use `users_search-summary.md`,
whose references express the shipped rule (prefix of the folded name, or of its last word for a one-word query).

`explain/`: the plans of the new query files. A SECURITY DEFINER function shows as a Function Scan; its inner plans
were read with `auto_explain` (`log_nested_statements`, `log_analyze`) as the migrate role on the seeded database:
every search / page is an Index Only Scan of `users_name_fold_idx`, `users_name_last_idx` or `groups_name_fold_idx`
(Heap Fetches 0 after VACUUM), memberships an Index Scan of `group_members_pkey` / a bitmap of `group_members_user_idx`.

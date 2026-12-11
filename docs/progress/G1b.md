# G1b - sqlc for iam, rbac, audit

## sqlc
- go/core/{iam,rbac,audit}/sqlc.yaml (same template as core/auth), queries/*.sql, generated store/ (package store).
- All static SQL goes through store. Hand-written SQL lives in <comp>/dynamic.go with a reason comment:
  - iam: list users/groups/group members/service accounts/user sessions (runtime filters + keyset).
  - rbac: list permissions/roles/role bindings (runtime filters + keyset).
  - audit: partition DDL + pg_inherits catalog read (sqlc cannot see the catalog) and the audit list query.
- Keyset: rbac (permissions, roles, role-bindings) and iam (groups, group members) moved from OFFSET to
  pagination.KeysetParams/KeysetWhere/KeysetNext. Offset helpers (parsePageParams, encode/decodePageToken) deleted.

## Router permissions
- Moved to module.Require: GET /users/{id} (user:manage). Handler duplicate check and the self-read branch removed.
- Left in knownGaps on purpose (handlers admit scoped holders, a global Require would deny them; behaviour kept):
  audit-events, audit-events/{id}, audit-actions (scoped audit:read, AUD-06); role-bindings x4 (member:manage at a scope);
  service-accounts x9 (IAM-08: member:manage at every binding scope / any scope); groups/{id}/members.
  Needs an "any-scope" RouteOption in go/module/router.go (outside this zone) before they can leave knownGaps.

## CLI partitions
- cliPartitions reads setting core.audit.retention_months (audit.RetentionMonthsSetting) first, cfg only as fallback.
- Removed audit retentionMonths method, cfgMonths, Service.Settings, MaintenanceDB, Jobs() override (Base returns nil).

## Cleanup
- iam: dedup issuePasswordReset (two copies), ifMatchTx table switch (no string-built SQL), dead pageCursor/maxPageSize, `var _ = errors.New`.
- Errors in store call sites use the same pattern: pgx.ErrNoRows -> apierr.NotFound, unique violation -> apierr.AlreadyExists.

# Coding conventions (Go and web)

These apply to every core component and module. golangci-lint (`.golangci.yml`, `make golangci`) must report 0 issues.

| Topic | Convention |
|---|---|
| Returned errors | `apierr` only (`go/platform/errors`). Handlers call `httpx.Fail(w, r, err)`. Never write error JSON by hand. |
| DB errors | `pgx.ErrNoRows` becomes NotFound through `db.NotFound(err)`. A unique violation becomes `apierr.AlreadyExists(...)` through `db.IsUniqueViolation(err)`. Do not read SQLSTATE anywhere else. |
| Reading an apierr error | `apierr.As(err)` / `apierr.HasCode(err, code)`, no type assertion `err.(*apierr.Error)` (errorlint). |
| Errors stored or sent out | `apierr.Public(err)` only (code + 4xx detail). Driver errors go only to the log, with the record id (SEC-10). |
| Error codes | Standard codes are already in the `apierr` catalog; use `apierr.Register` only for the module's own codes, and never register a standard code again. |
| Log | One style: `log/slog` JSON through `platform/log` (it redacts secrets). Keys in snake_case: `request_id`, `job_id`, `import_id`, `error`. Never log tokens, passwords, email content or files. |
| Handler | Order: decode (`httpx.Decode*`), validate (`apierr.Validation`), authz (`Authz.Check`), tx, audit (inside the tx), respond (`httpx.*`). |
| Transaction | Use `Tx.WithTx` (or the component's `withTx`) to write several tables; audit calls `Audit.InTx(ctx, tx, entry)` in the same tx. No manual `Begin` except where a dedicated lock is needed (with `defer Rollback`). |
| SQL | Static SQL in `queries/*.sql`, generated into `store/` (sqlc). Dynamic SQL is kept in `dynamic.go`, with a comment that gives the reason. |
| File names | `component.go` (module registration, routes), `handlers.go` or `http.go` (HTTP), `service.go` (business logic), `dynamic.go`, `queries/`, `store/`, `*_test.go` next to the code. |
| Input validation | At the HTTP boundary; field errors use `apierr.Field(pointer, code, message)`. Limit sizes through `httpx`. |
| If-Match / ETag | Read with `etag.CheckIfMatch(r, version)` (428 when missing, 412 on mismatch); write with `etag.Set(w, version)`. When a row lock is needed, lock and then compare (`ifMatchTx`). Never compare the strings yourself. |
| Pagination | `platform/pagination` (keyset for large tables, `WriteSlice` for small lists). |
| Web: API calls | Only through `api.GET/POST/...` (a typed client generated from OpenAPI). No direct `fetch`. |
| Web: errors | A failed mutation shows a `danger` toast through `createMutationCache` (one place). Field errors of a form use `applyProblemErrorsToForm`; that mutation sets `onError` or `meta: { silent: true }`. |
| Web: clean code | `npm run knip` must be clean. |

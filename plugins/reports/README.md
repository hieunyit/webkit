# Plugin `reports`

Sample reporting plugin (R2, docs/guides/reporting.md). Saved report definitions (1-4 sources of dataset + query,
chart `table | bar | line`, optional `range_days`) live in schema `reports`; every number is computed at run time
through the core dataset registry (`Deps.Datasets`) **as the viewer**, so the plugin never holds data its viewers
could not compute themselves. `isolation: isolated`, `datasets_read: [core.*, inventory.*]`, no `core_read`.

| Path | What |
|---|---|
| `plugin.yaml` | manifest (isolated, light tier, `datasets_read`) |
| `api/reports.openapi.yaml` | `GET/POST /reports`, `GET /reports/datasets`, `POST /reports:preview`, `GET/PATCH/DELETE /reports/{id}`, `GET /reports/{id}/results` |
| `backend/` | `plugin.go` (module.Plugin), `handlers.go`, `migrations/` (table + the built-in report *Overview: users and resources*), tests |
| `frontend/` | lazy page `pages/ReportsPage.tsx` (list + run), `ReportBuilder.tsx`, `ReportChart.tsx` (SVG bar/line, table view), `i18n/` |

Permissions: `reports:read` (view and run), `reports:write` (save own reports). Neither grants data: each source
needs its dataset's own permission, and a source the viewer may not see answers `permission_denied` while the others
still render. Only the owner edits or deletes a report; built-in reports are read-only.

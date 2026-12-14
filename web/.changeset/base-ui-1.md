---
---

Base UI, round 1: home page with real core figures and recent activity; names instead of UUIDs in role bindings and service accounts; filters on audit (dates, actor), jobs (status, kind) and groups (name); grouped system settings with the session timeout in minutes; the first privacy notice can be published from the UI; `DataTable` column hints (`meta.nowrap`, `meta.defaultHidden`, `meta.hideOnMobile`). `onMaintenance` now fires only for a 503 with `is_maintenance: true`, so a busy or timed-out request no longer replaces the whole app with the maintenance page.

# webkit documentation

**English** · [Tiếng Việt](../vi/README.md)

Overview, features and installation: [README](../../README.md). Contributing: [CONTRIBUTING](../../CONTRIBUTING.md).

## Start here

- [Run webkit for the first time](getting-started.md): first run from a checkout to signing in
- [The daily dev loop](guides/dev-loop.md): run, regenerate, test, gates
- [Troubleshooting during development](guides/troubleshooting.md): common errors and their causes
- [webkit - core architecture](ARCHITECTURE.md): components, contracts, request flow

## Building modules

- [Module or plugin](guides/module-vs-plugin.md): which one to choose
- [Writing a business module](guides/module-authoring.md): the module contract, step by step
- [Bulk actions](guides/bulk-actions.md): batch endpoints and table selection
- [Reporting data: datasets, exported views, event-built tables](guides/reporting.md): datasets for dashboards and reports
- [Coding conventions (Go and web)](CONVENTIONS.md): Go and web coding rules
- [UI glossary (vi/en)](guides/ui-glossary.md): UI terms in both languages

## Building plugins

- [Plugins](guides/plugins.md): manifest, CLI, lifecycle
- [Plugin isolation: database, egress, secrets](guides/plugin-isolation.md): trust model, database roles, egress, secrets
- [Plugin capability profiles](guides/plugin-profiles.md): versioned capability bundles
- [Plugin security rules: inventory, severities, exceptions](guides/plugin-security-rules.md): what the checks report and how to get an exception
- [Plugin sidecars: ffmpeg, PDF with headless Chrome, ClamAV](guides/plugin-sidecars.md): helper processes next to the app
- [core_api directory functions: search and pagination](guides/core-api/directory.md): user and group lookup for plugins
- [Plugin DX verification](guides/plugin-dx-verification.md): known friction points and workarounds

## Reference

- [webkit's public Go API](guides/public-api.md): supported packages and their stability tier
- [Go SDK reference](reference/go/README.md): every public Go package
- [Web SDK reference](reference/web/README.md): every web package
- [Configuration reference](reference/config.md): every configuration key (generated)
- [Compatibility matrix (webkit 1.0.0)](COMPATIBILITY.md): supported versions, upgrade and rollback

## Operating webkit

- [webkit operations runbook](runbook.md): configuration, incidents, backup, alerts
- [Upgrading webkit](guides/upgrading.md): steps for each breaking change
- [Redis](guides/redis.md): what Redis is used for and how it fails
- [Postgres tuning for webkit (operator guide)](guides/postgres-tuning.md): settings for the database server
- [Running webkit behind PgBouncer](guides/pgbouncer.md): pooling and LISTEN
- [Job queue scaling boundary](guides/job-queue-scaling.md): when the job queue needs more
- [Audit hash chain (`audit.tamper_evidence`)](guides/audit-hash-chain.md): turning on protection against edited audit records
- [Forwarding audit to an external log store (`audit.forward`)](guides/audit-forward.md): sending audit events out
- [Sample SIEM rules (spec 9.4)](guides/siem.md): alert rules on audit events
- [Webkit MCP endpoint](guides/mcp.md): the endpoint for AI clients
- [Operations drill record](drills.md): recorded backup and failover drills

## Maintaining this repository

- [Releasing webkit](RELEASING.md): versions, tags, packages
- [Branch protection for `master`](guides/branch-protection.md): required checks of `master`

## Internal records

Decisions, measurements and history of the project. They are kept in one language, shown in the last column. Plans, improvement notes, work logs and the archive may be out of date; do not read them as a description of current behaviour.

| Document | Language |
|---|---|
| [Coding agent guides](../ai/INDEX.md) | Vietnamese |
| [Design decisions, in order](../DECISIONS.md) | Vietnamese |
| [Original specification](../spec.md) | Vietnamese |
| [Performance measurements](../PERF.md) | Vietnamese |
| [Security review findings](../SECURITY-REVIEW.md) | Vietnamese |
| [Compliance reports against the specification (latest; earlier: `COMPLIANCE-v1` to `-v4`)](../COMPLIANCE.md) | Vietnamese |
| [Notes on the UI mockup](../ui-mockup-notes.md) | Vietnamese |
| [UI mockup compared with the build](../ui-mockup-gap.md) | Vietnamese |
| [ADR: API stability tiers](../adr/ADR-api-stability-tiers.md) | English |
| [ADR: evolving public interfaces](../adr/ADR-interface-evolution.md) | English |
| [ADR: Redis](../adr/ADR-redis.md) | English |
| [ADR: release state](../adr/ADR-release-state.md) | English |
| [ADR: pprof on the ops port](../adr/ADR-pprof-ops.md) | Vietnamese |
| [ADR: response compression](../adr/ADR-response-compression.md) | Vietnamese |
| [Human authorization in plugin transactions](../architecture/human-transaction-authorization.md) | English |
| [`core_api` audit](../architecture/core-api-current-state.md) | Vietnamese |
| [Owners of the `core.*` tables](../architecture/core-table-ownership.md) | Vietnamese |
| [Plugin access matrix](../architecture/plugin-access-matrix.md) | Vietnamese |
| [Plugin and `core_api` gaps](../architecture/plugin-gap-analysis.md) | Vietnamese |
| [Open decisions of plan v2](../architecture/v2-open-decisions.md) | Vietnamese |
| [Design plans](../plans/README.md) | Vietnamese and English files |
| [Improvement plan](../improvement/README.md) | Vietnamese |
| [Work log](../internal/progress/README.md) | Vietnamese |
| [External review notes](../internal/review-ext/README.md) | Vietnamese |
| [Archive](../archive/README.md) | Vietnamese |

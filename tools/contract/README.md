# Contract tests

- `schemathesis.sh`: fuzzes `api/core.openapi.yaml` against a running server (needs `TOKEN`; use a throwaway database). The environment variables are listed at the top of the script.
- `prepare-spec.py`, `contract_hooks.py`: adjust the input to the limits of schemathesis; they do not change the spec that is served.
- `rolling-upgrade.sh`: runs servers of the old and the new version on the same throwaway PostgreSQL and Redis (needs Docker and Go). The server it uses is in `testdata/rolling-server`; how the baseline is chosen is in `docs/en/runbook.md`.
- `seed-admin.sql`: an administrator account for test environments.

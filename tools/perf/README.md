# tools/perf

Throwaway-DB perf tooling (see `docs/PERF.md` for results and how to re-run).

Guards (PRF-07), all in `guard.sh`:
- `PERF_DB` must match `^webkit_(perf|bench|soak|g6)[a-z0-9_]*$`. `setup.sh` DROPS and recreates it, so the dev DB `webkit` is refused before any command runs.
- `PERF_DB_HOST` must be `localhost`, `127.0.0.1`, `::1` or a socket directory, unless `--i-know` (or `PERF_I_KNOW=1`).
- `run.sh` (and `soak.sh` through it) waits up to `PERF_LOAD_WAIT` s (120) for the 1 min load average to fall below 25% of the cores, then refuses. `PERF_ALLOW_LOAD=1` overrides.
- `env-capture.sh` writes `env.txt` (setup) and `env-<label>.txt` (every run): commit, Go/k6/Postgres versions and settings, CPU, governor, RAM, load before and after, dataset, and any guard override used.
- A failed `setup.sh` drops the half-built DB (`KEEP=1` keeps it); after success remove it with `PERF_DB=<name> tools/perf/teardown.sh`.

Test the guards (no DB, no docker needed): `tools/perf/guard_test.sh`.

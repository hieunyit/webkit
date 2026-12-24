# tools/perf

Throwaway-DB perf tooling (see `docs/PERF.md` for results and how to re-run).

Guards (PRF-07), all in `guard.sh`:
- `PERF_DB` must match `^webkit_(perf|bench|soak|g6)[a-z0-9_]*$`. `setup.sh` DROPS and recreates it, so the dev DB `webkit` is refused before any command runs. `explain*.sh`, `chain-bench.sh` and `startup.sh` apply the same name guard before their first `psql`; `env-capture.sh` only connects to the `postgres` maintenance DB.
- `PERF_DB_HOST` must be `localhost`, `127.0.0.1`, `::1` or a socket directory, unless `--i-know` (or `PERF_I_KNOW=1`).
- `run.sh` (and `soak.sh` through it) waits up to `PERF_LOAD_WAIT` s (120) for the 1 min load average to fall below 25% of the cores, then refuses. `PERF_ALLOW_LOAD=1` overrides.
- `env-capture.sh` writes `env.txt` (setup) and `env-<label>.txt` (every run): commit, Go/k6/Postgres versions and settings, CPU, governor, RAM, load before and after, dataset, and any guard override used.
- `startup.sh` (PRF-07): N=10 cold starts (exec to `/readyz` 200) plus RSS; needs `setup.sh` and no server already on the ops port.
- From a git worktree set `COMPOSE_PROJECT_NAME=webkit` so `docker compose exec db` finds the running container.
- A failed `setup.sh` drops the half-built DB (`KEEP=1` keeps it); after success remove it with `PERF_DB=<name> tools/perf/teardown.sh`.

Test the guards (no DB, no docker needed): `tools/perf/guard_test.sh`.

Go microbenchmarks against a committed allocation baseline (no DB): `tools/perf/benchcmp.sh`, self-test `tools/perf/benchcmp_test.sh`; see docs/PERF.md "Gate microbench".

Audited-write benchmark (PRF-09, needs Postgres): `BENCH_SET=write tools/perf/benchcmp.sh run|check`, baseline `bench/baseline-write.txt`; see docs/PERF.md "PRF-09".

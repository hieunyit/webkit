#!/usr/bin/env bash
# Tests for tools/perf/guard.sh and the refusal path of setup.sh / teardown.sh. No DB, no docker: a fake `docker`
# on PATH records any call, and the refusal tests fail if it was ever called.   Usage: tools/perf/guard_test.sh
set -uo pipefail
cd "$(dirname "$0")/../.."
. tools/perf/guard.sh
fail=0
ok()  { echo "ok   $1"; }
bad() { echo "FAIL $1"; fail=1; }
expect_pass() { local d=$1; shift; if "$@" 2>/dev/null; then ok "$d"; else bad "$d"; fi; }
expect_fail() { local d=$1; shift; if "$@" 2>/dev/null; then bad "$d"; else ok "$d"; fi; }

for n in webkit_perf webkit_perf_20261223 webkit_g6 webkit_soak_a1 webkit_bench webkit_perfx; do expect_pass "db accepted: $n" perf_guard_db "$n"; done
for n in webkit postgres template1 webkit_test webkit_test_perf webkit_prod Webkit_perf WEBKIT_PERF webkit_perf-1 'webkit_perf;drop' 'webkit_perf x' ' webkit_perf' '' ; do expect_fail "db refused: '$n'" perf_guard_db "$n"; done
for h in localhost 127.0.0.1 ::1 /var/run/postgresql; do expect_pass "host accepted: $h" perf_guard_host "$h"; done
for h in db.example.com 10.0.0.5 localhost.evil.com; do
  expect_fail "host refused: $h" perf_guard_host "$h"
  expect_pass "host allowed with PERF_I_KNOW=1: $h" env PERF_I_KNOW=1 bash -c ". tools/perf/guard.sh; perf_guard_host $h"
done

tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
echo "0.10 0.10 0.10 1/100 1" > "$tmp/low"; echo "3.00 1.00 1.00 1/100 1" > "$tmp/high"
expect_pass "load low (0.10 on 8 cores)" env PERF_LOADAVG_FILE="$tmp/low" PERF_NCPU=8 PERF_LOAD_WAIT=0 bash -c '. tools/perf/guard.sh; perf_check_load'
expect_fail "load high (3.00 on 8 cores)" env PERF_LOADAVG_FILE="$tmp/high" PERF_NCPU=8 PERF_LOAD_WAIT=0 bash -c '. tools/perf/guard.sh; perf_check_load'
expect_pass "load high with PERF_ALLOW_LOAD=1" env PERF_LOADAVG_FILE="$tmp/high" PERF_NCPU=8 PERF_LOAD_WAIT=0 PERF_ALLOW_LOAD=1 bash -c '. tools/perf/guard.sh; perf_check_load'

# Refusal path of the real scripts: must exit non-zero and never reach docker.
mkdir "$tmp/bin"; printf '#!/bin/sh\necho "$@" >> "%s/docker.calls"\nexit 1\n' "$tmp" > "$tmp/bin/docker"; chmod +x "$tmp/bin/docker"
for s in setup teardown; do
  for n in webkit postgres webkit_test_perf; do
    rm -f "$tmp/docker.calls"
    if PATH="$tmp/bin:$PATH" PERF_DB=$n PERF_OUT="$tmp/out" tools/perf/$s.sh >/dev/null 2>&1; then bad "$s.sh PERF_DB=$n should be refused"
    elif [[ -e $tmp/docker.calls ]]; then bad "$s.sh PERF_DB=$n reached docker"
    else ok "$s.sh refuses PERF_DB=$n before docker"; fi
  done
  rm -f "$tmp/docker.calls"
  if PATH="$tmp/bin:$PATH" PERF_DB=webkit_perf_t PERF_DB_HOST=db.example.com PERF_OUT="$tmp/out" tools/perf/$s.sh >/dev/null 2>&1 || [[ -e $tmp/docker.calls ]]; then bad "$s.sh remote host should be refused"; else ok "$s.sh refuses remote host before docker"; fi
done
# The psql-based tools (PRF-07): same refusal, before any docker call.
for s in explain explain-all explain-median chain-bench startup; do
  for n in webkit postgres webkit_test_perf; do
    rm -f "$tmp/docker.calls"
    if PATH="$tmp/bin:$PATH" PERF_DB=$n PERF_OUT="$tmp/out" PERF_LOAD_WAIT=0 VUS_LIST=10 RUNS=1 DUR=1 tools/perf/$s.sh A10 >/dev/null 2>&1; then bad "$s.sh PERF_DB=$n should be refused"
    elif [[ -e $tmp/docker.calls ]]; then bad "$s.sh PERF_DB=$n reached docker"
    else ok "$s.sh refuses PERF_DB=$n before docker"; fi
  done
done
# The plugin load test drops and recreates its DB: same refusal. DB is its variable (PERF_DB is not read).
for s in plugins-lt plugins-run; do
  for n in webkit postgres webkit_test_perf webkit_q2perf; do
    rm -f "$tmp/docker.calls"
    if PATH="$tmp/bin:$PATH" DB=$n T="$tmp/tree" OUT="$tmp/out-lt" tools/perf/$s.sh >/dev/null 2>"$tmp/err"; then bad "$s.sh DB=$n should be refused"
    elif [[ -e $tmp/docker.calls ]] || ! grep -q 'perf guard: refusing DB' "$tmp/err"; then bad "$s.sh DB=$n not refused by the guard"
    else ok "$s.sh refuses DB=$n before docker"; fi
  done
done
# env-capture must never connect to the dev DB: every psql call names the maintenance DB.
rm -f "$tmp/docker.calls"; PATH="$tmp/bin:$PATH" tools/perf/env-capture.sh "$tmp/env.txt" >/dev/null 2>&1
if grep psql "$tmp/docker.calls" | grep -vq -- '-d postgres'; then bad "env-capture.sh psql without -d postgres"; else ok "env-capture.sh connects to -d postgres only"; fi
exit $fail

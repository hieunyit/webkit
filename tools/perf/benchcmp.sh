#!/usr/bin/env bash
# PRF-08: Go microbenchmarks against the committed baseline. Needs no database.
# PRF-09: with BENCH_SET=write, the audited-write benchmark (go/testkit) instead; needs Postgres in WEBKIT_TEST_DB (it
# creates and drops its own webkit_perf_* databases) and has its own baseline, bench/baseline-write.txt.
#   tools/perf/benchcmp.sh run OUT              run every benchmark COUNT times (default 10) into OUT
#   tools/perf/benchcmp.sh check BASELINE NEW   gate NEW against BASELINE
# GATE (exit 1): median allocs/op more than 1% above the baseline (the counts are deterministic: below 100 allocs, one
# extra fails; 10% for BENCH_SET=write, whole server with background work) or B/op or sql/op more than 10% above it, a baseline benchmark that did not run, a new one missing from the
# baseline, or fewer than 10 samples.
# ADVISORY only: ns/op. The report prints its coefficient of variation (CV); no ns/op threshold exists until the CV on
# the CI runner stays below 10%, and the ns/op of a baseline made on another machine is not comparable.
# Update the baseline after an accepted change (with the Go version of CI):
#   tools/perf/benchcmp.sh run tools/perf/bench/baseline.txt
set -euo pipefail

case "${BENCH_SET:-go}" in
go)
  PKGS=(./go/internal/platform/middleware ./go/internal/platform/httpx ./go/platform/pagination ./go/internal/platform/reqvalidate)
  BENCH=(-bench .) ALLOC_PCT=1 ;;
write)
  PKGS=(./go/testkit)
  # a fixed iteration count: allocs/op must not depend on how fast the machine is.
  BENCH=(-bench '^BenchmarkPRF09' -benchtime=200x) ALLOC_PCT=10 ;;
*) echo "benchcmp: unknown BENCH_SET '${BENCH_SET}' (go | write)" >&2; exit 2 ;;
esac

case "${1:-}" in
run)
  : "${2:?usage: benchcmp.sh run OUT}"
  cd "$(dirname "$0")/../.."
  # -p 1: one package at a time, so benchmarks do not compete for CPU.
  go test -p 1 -run '^$' "${BENCH[@]}" -benchmem -count="${COUNT:-10}" -cpu=2 "${PKGS[@]}" >"$2" || { cat "$2" >&2; exit 1; }
  ;;
check)
  : "${2:?usage: benchcmp.sh check BASELINE NEW}" "${3:?usage: benchcmp.sh check BASELINE NEW}"
  [ -s "$2" ] && [ -s "$3" ] || { echo "empty or missing input" >&2; exit 1; }
  awk -v min="${MIN_SAMPLES:-10}" -v apct="$ALLOC_PCT" '
    function median(list,    a, n, i, j, t) {
      n = split(list, a, " ")
      for (i = 2; i <= n; i++) for (j = i; j > 1 && a[j] + 0 < a[j-1] + 0; j--) { t = a[j]; a[j] = a[j-1]; a[j-1] = t }
      return n % 2 ? a[(n+1)/2] + 0 : (a[n/2] + a[n/2+1]) / 2
    }
    function cv(list,    a, n, i, mean, ss) {
      n = split(list, a, " ")
      for (i = 1; i <= n; i++) mean += a[i] / n
      for (i = 1; i <= n; i++) ss += (a[i] - mean) ^ 2
      return n > 1 && mean > 0 ? 100 * sqrt(ss / (n - 1)) / mean : 0
    }
    function fail(msg) { print "FAIL " msg; bad = 1 }
    FNR == 1 { file++ }
    $1 == "pkg:" { pkg = $2; sub(/.*\/webkit\//, "", pkg) }
    /^Benchmark/ {
      name = $1; sub(/-[0-9]+$/, "", name); key = pkg "." name
      if (!(key in seen)) { seen[key] = 1; order[++total] = key }
      for (i = 3; i < NF; i += 2) {
        unit = $(i+1)
        if (unit == "ns/op" || unit == "B/op" || unit == "allocs/op" || unit == "sql/op") v[file, key, unit] = v[file, key, unit] " " $i
      }
      samples[file, key]++
    }
    END {
      if (!total) fail("no benchmark lines")
      printf "%-72s %12s %12s %14s %8s\n", "benchmark", "allocs/op", "B/op", "ns/op (adv.)", "CV ns"
      for (k = 1; k <= total; k++) {
        key = order[k]
        if (!((1, key) in samples)) { fail(key ": not in the baseline, update it"); continue }
        if (!((2, key) in samples)) { fail(key ": in the baseline but did not run"); continue }
        if (samples[2, key] < min) fail(key ": " samples[2, key] " samples, need " min)
        split("allocs/op B/op", units, " ")
        for (u = 1; u <= 2; u++) {
          unit = units[u]
          if (v[1, key, unit] == "" || v[2, key, unit] == "") { fail(key ": no " unit " (run with -benchmem)"); continue }
          old = median(v[1, key, unit]); new = median(v[2, key, unit])
          if (new > (u == 1 ? old + int(old * apct / 100) : old * 1.10)) fail(key ": " unit " " old " -> " new)
        }
        if (v[1, key, "sql/op"] != "") {
          if (v[2, key, "sql/op"] == "") fail(key ": no sql/op")
          else {
            old = median(v[1, key, "sql/op"]); new = median(v[2, key, "sql/op"])
            if (new > old * 1.10) fail(key ": sql/op " old " -> " new)
          }
        }
        spread = cv(v[2, key, "ns/op"])
        printf "%-72s %12.0f %12.0f %14.0f %7.1f%%%s\n", key, median(v[2, key, "allocs/op"]), median(v[2, key, "B/op"]),
          median(v[2, key, "ns/op"]), spread, (spread >= 10 ? " noisy" : "")
      }
      if (!bad) print "ok: allocs/op within " apct "% and B/op (and sql/op) within 10% of the baseline"
      exit bad
    }' "$2" "$3"
  ;;
*)
  echo "usage: benchcmp.sh run OUT | check BASELINE NEW" >&2
  exit 2
  ;;
esac

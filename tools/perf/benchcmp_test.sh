#!/usr/bin/env bash
# PRF-08: self-test of the gate in benchcmp.sh on made-up results. Usage: bash tools/perf/benchcmp_test.sh
set -euo pipefail
d="$(mktemp -d)"
trap 'rm -rf "$d"' EXIT
export MIN_SAMPLES=2
gen() { # <file> <ns> <B> <allocs> [name]
  printf 'pkg: github.com/hieunyit/webkit/go/x\n' >"$d/$1"
  for _ in 1 2; do printf 'Benchmark%s-%s 100 %s ns/op %s B/op %s allocs/op\n' "${5:-A}" 2 "$2" "$3" "$4" >>"$d/$1"; done
}
check() { bash "$(dirname "$0")/benchcmp.sh" check "$d/base" "$d/new" >"$d/out" 2>&1; }
die() { echo "$*" >&2; cat "$d/out" >&2; exit 1; }
gen base 100 1000 10
gen new 100 1000 10; check || die "equal results must pass"
gen new 100 1000 11; if check; then die "one more alloc must fail"; fi
gen new 100 1090 10; check || die "9% more B/op must pass"
gen new 9000 1000 10; check || die "ns/op must be advisory"
gen base 100 1000 214; gen new 100 1000 216; check || die "1% more allocs must pass"
gen new 100 1000 217; if check; then die "more than 1% more allocs must fail"; fi
gen base 100 1000 10
gen new 100 1200 10; if check; then die "20% more B/op must fail"; fi
gen new 100 1000 10 B; if check; then die "renamed benchmark must fail"; fi
gen new 100 1000 10; if MIN_SAMPLES=10 check; then die "too few samples must fail"; fi
printf 'FAIL\n' >"$d/new"; if check; then die "a run without results must fail"; fi
echo ok

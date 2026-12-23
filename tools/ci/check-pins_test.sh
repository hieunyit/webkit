#!/usr/bin/env bash
# Tests check-pins.sh on throwaway trees.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

a=$(printf 'a%.0s' {1..64})
b=$(printf 'b%.0s' {1..64})
kc="ghcr.io/yannh/kubeconform:v1@sha256:$a"
pt="prom/prometheus:v3@sha256:$a"
fails=0

check() { # name, expected exit, ci.yml content, promtool.sh content
  rm -rf "$tmp/r"
  mkdir -p "$tmp/r/.github/workflows" "$tmp/r/deploy/helm"
  printf '%s\n' "$3" >"$tmp/r/.github/workflows/ci.yml"
  printf '%s\n' "$4" >"$tmp/r/deploy/helm/promtool.sh"
  printf 'x:\n' >"$tmp/r/Makefile"
  got=0
  bash "$here/check-pins.sh" "$tmp/r" >/dev/null 2>&1 || got=1
  [ "$got" = "$2" ] || { echo "FAIL $1: exit $got, want $2"; fails=1; }
}

check "pinned" 0 "run: docker run $kc -strict" "img=\"\${PROMTOOL_IMAGE:-$pt}\" # pinned prom/prometheus"
check "same promtool pin twice" 0 "run: $kc
PROMTOOL_IMAGE: $pt" "img=$pt"
check "kubeconform without tag or digest" 1 "run: docker run ghcr.io/yannh/kubeconform -strict" "img=$pt"
check "kubeconform tag only" 1 "run: ghcr.io/yannh/kubeconform:v1" "img=$pt"
check "promtool tag only" 1 "run: $kc" "img=prom/prometheus:v3"
check "short digest" 1 "run: $kc" "img=prom/prometheus:v3@sha256:abc"
check "two promtool digests" 1 "run: $kc
PROMTOOL_IMAGE: prom/prometheus:v3@sha256:$b" "img=$pt"
check "two promtool registries" 1 "run: $kc
PROMTOOL_IMAGE: ghcr.io/prometheus/prometheus:v3@sha256:$b" "img=$pt"
check "no promtool image" 1 "run: $kc" "img=none"
check "no kubeconform image" 1 "run: true" "img=$pt"

[ "$fails" = 0 ] && echo "check-pins tests: ok"
exit "$fails"

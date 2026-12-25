#!/usr/bin/env bash
# Tests tools/ci/gate.sh and that .github/workflows/ci.yml and .github/branch-protection.json agree with it.
set -euo pipefail
cd "$(dirname "$0")/../.."
fail=0
err() { echo "FAIL: $*" >&2; fail=1; }

# expect <exit code> <event> <job=result>...
expect() {
  local want=$1 event=$2 json got=0
  shift 2
  json=$(for p in "$@"; do echo "${p%%=*} ${p#*=}"; done | jq -Rn '[inputs | split(" ") | {(.[0]): {result: .[1]}}] | add // {}')
  NEEDS_JSON=$json EVENT_NAME=$event bash tools/ci/gate.sh >/dev/null 2>&1 || got=$?
  [ "$got" = "$want" ] || err "$event [$*]: exit $got, want $want"
}
expect 0 pull_request lint=success api-breaking=success
expect 0 push lint=success api-breaking=skipped core-api-compat=skipped
expect 0 workflow_dispatch api-breaking=skipped
expect 1 pull_request lint=success api-breaking=skipped
expect 1 pull_request lint=success core-api-compat=skipped
expect 1 pull_request lint=failure test-go=success
expect 1 pull_request lint=cancelled
expect 1 push test-go=failure e2e-real=skipped
expect 1 push e2e-real=skipped
expect 1 push api-breaking=failure
expect 1 pull_request

# Every job of ci.yml is either needed by ci-gate or listed here as deliberately not required.
NOT_REQUIRED="changesets perf-smoke build-image dast ci-gate"
workflow=.github/workflows/ci.yml
jobs=$(awk '/^jobs:/{j=1;next} j && /^  [A-Za-z0-9_-]+:[ \t]*$/{sub(/:.*/,"");sub(/^  /,"");print}' "$workflow")
needs=$(awk '/^  ci-gate:/{g=1;next} g && /^  [A-Za-z0-9_-]+:/{g=0} g && /^    needs:/{sub(/^[^[]*\[/,"");sub(/\].*/,"");gsub(/,/," ");print}' "$workflow")
[ -n "$needs" ] || err "no 'needs: [...]' on one line in job ci-gate"
for job in $jobs; do
  [[ " $needs $NOT_REQUIRED " == *" $job "* ]] || err "job '$job' is neither in ci-gate needs nor in NOT_REQUIRED"
done
for job in $needs; do
  grep -qx -- "$job" <<<"$jobs" || err "ci-gate needs unknown job '$job'"
  [[ " $NOT_REQUIRED " == *" $job "* ]] && err "job '$job' is both needed and in NOT_REQUIRED"
done
# gate.sh's PR-only list is exactly the needed jobs that carry `if: github.event_name == 'pull_request'`.
pr_only=$(awk '/^jobs:/{j=1;next} j && /^  [A-Za-z0-9_-]+:[ \t]*$/{name=$1;sub(/:$/,"",name)} j && /^    if:/{print name, $0}' "$workflow" |
  while read -r job cond; do
    [[ " $needs " == *" $job "* ]] || continue
    [ "$cond" = "if: github.event_name == 'pull_request'" ] || echo "unsupported:$job"
    echo "$job"
  done | sort | tr '\n' ' ')
listed=$(sed -n 's/^PR_ONLY="\(.*\)"$/\1/p' tools/ci/gate.sh | tr ' ' '\n' | sort | tr '\n' ' ')
[ "$pr_only" = "$listed" ] || err "PR_ONLY in gate.sh is '$listed', ci.yml has '$pr_only'"

contexts=$(jq -r '.required_status_checks.contexts[]' .github/branch-protection.json)
[ "$contexts" = ci-gate ] || err "branch-protection.json must require exactly 'ci-gate', has: $contexts"
gate=$(awk '/^  ci-gate:/{g=1;next} g && /^  [A-Za-z0-9_-]+:/{g=0} g' "$workflow")
grep -qx '    name: ci-gate' <<<"$gate" ||
  err "the ci-gate job must be named ci-gate (the required check is matched by name)"

# The OpenAPI gate only blocks with the action's real input "fail-on"; an unknown input is ignored with a warning.
oas=$(awk '/uses: oasdiff\/oasdiff-action\//{s=1;print;next} s && /^      -|^$/{s=0} s' "$workflow")
for line in 'fail-on: ERR' 'review: false' 'config: api/oasdiff.yaml'; do
  grep -qx "          $line" <<<"$oas" || err "the oasdiff step of ci.yml must set '$line'"
done

# The released image reaches the registry only after Trivy passed it: the build step never pushes, "docker push" does.
build=$(awk '/^  build-image:/{g=1;next} g && /^  [A-Za-z0-9_-]+:/{g=0} g' "$workflow")
if grep -qE '^ +push:|--push' <<<"$build"; then err "build-image must not push from the build step"; fi
scan=$(grep -n 'uses: aquasecurity/trivy-action@' <<<"$build" | cut -d: -f1 || true)
push=$(grep -n '^[^#]*docker push' <<<"$build" | head -n 1 | cut -d: -f1 || true)
[ -n "$scan" ] && [ -n "$push" ] && [ "$scan" -lt "$push" ] || err "build-image must run Trivy before 'docker push'"

[ "$fail" = 0 ] && echo "gate_test: ok"
exit "$fail"

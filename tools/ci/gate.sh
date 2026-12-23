#!/usr/bin/env bash
# TST-05: decides the "ci-gate" job, the only required status check of master. Input: NEEDS_JSON = toJSON(needs) of
# that job, EVENT_NAME = github.event_name. Every needed job must have succeeded; "skipped" is accepted only for the
# jobs with `if: github.event_name == 'pull_request'` on other events. Failure, cancellation and any other skip
# (for example a job skipped because a job it needs failed) fail the gate.
set -euo pipefail

PR_ONLY="api-breaking core-api-compat"

: "${NEEDS_JSON:?NEEDS_JSON is required}" "${EVENT_NAME:?EVENT_NAME is required}"
results=$(jq -r 'to_entries[] | "\(.key) \(.value.result)"' <<<"$NEEDS_JSON")
[ -n "$results" ] || { echo "no needed job in NEEDS_JSON" >&2; exit 1; }

bad=0
while read -r job result; do
  ok=0
  if [ "$result" = success ]; then
    ok=1
  elif [ "$result" = skipped ] && [ "$EVENT_NAME" != pull_request ] && [[ " $PR_ONLY " == *" $job "* ]]; then
    ok=1
  fi
  echo "$job: $result$([ "$ok" = 1 ] || echo '  <-- blocks the merge')"
  [ "$ok" = 1 ] || bad=1
done <<<"$results"
exit "$bad"

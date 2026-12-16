#!/usr/bin/env bash
# Contract fuzzing (H3): runs pinned schemathesis against a LIVE server using api/core.openapi.yaml.
# Env: BASE (default http://localhost:28080, WITHOUT /api/v1), TOKEN (admin API token, required),
#      EXAMPLES (per operation, default 50), RATE (default 20/s), OUT (report dir, default .orch/contract),
#      PHASES (default examples,coverage,fuzzing,stateful; the PR job uses examples,fuzzing: the coverage phase
#      enumerates every query-parameter combination, ~30k requests on /audit-events alone), WORKERS (default 1),
#      REPORT (default junit; e.g. junit,vcr to keep every request), EXTRA (extra CLI args). Exit code is schemathesis' own: non-zero on any failure (the PR job is blocking).
# The server should run with a high limits.api_per_minute (e.g. WEBKIT_LIMITS_API_PER_MINUTE=100000) and a throwaway DB.
# /healthz, /readyz, /metrics and /api/docs live OUTSIDE /api/v1 (spec: per-path `servers: /`), schemathesis only knows one --url,
# so they are excluded here (probes are covered by Go tests and curl smoke in CI).
set -euo pipefail
cd "$(dirname "$0")/../.."
: "${TOKEN:?set TOKEN to an admin API token}"
BASE=${BASE:-http://localhost:28080}; EXAMPLES=${EXAMPLES:-50}; RATE=${RATE:-20/s}; OUT=${OUT:-.orch/contract}
PHASES=${PHASES:-examples,coverage,fuzzing,stateful}; WORKERS=${WORKERS:-1}
mkdir -p "$OUT"
IMG=ghcr.io/schemathesis/schemathesis:4.4.1@sha256:18e6fce33567abdcca38bf4e83fd81b4bcf57b07127e58ec739668692fa2a46c
# a named container, removed on exit: killing this script (timeout, Ctrl-C) must not leave the fuzzer running
NAME="schemathesis-$$"; trap 'docker rm -f "$NAME" >/dev/null 2>&1 || true' EXIT
# Copy of the spec adapted to schemathesis 4.4.1 limits (tools/contract/prepare-spec.py), written next to the report.
docker run --rm --user "$(id -u):$(id -g)" -v "$PWD/api":/api:ro -v "$PWD/tools/contract":/c:ro -v "$PWD/$OUT":/out \
  --entrypoint python $IMG /c/prepare-spec.py /api/core.openapi.yaml /out/core.prepared.openapi.yaml
docker run --rm --name "$NAME" --network host --user "$(id -u):$(id -g)" -v "$PWD/$OUT":/out \
  -v "$PWD/tools/contract":/c:ro -e PYTHONPATH=/c -e SCHEMATHESIS_HOOKS=contract_hooks \
  $IMG run /out/core.prepared.openapi.yaml --url "$BASE/api/v1" \
  -H "Authorization: Bearer $TOKEN" \
  --checks not_a_server_error,status_code_conformance,response_schema_conformance,content_type_conformance,response_headers_conformance \
  --exclude-path-regex '^/(healthz|readyz|metrics|api/docs)$' \
  --max-examples "$EXAMPLES" --seed "${SEED:-1}" --rate-limit "$RATE" --phases "$PHASES" --workers "$WORKERS" --request-timeout 15 \
  --suppress-health-check filter_too_much --generation-with-security-parameters false \
  --generation-database none --report "${REPORT:-junit}" --report-dir /out ${EXTRA:-} 2>&1 | tee "$OUT/report.txt"

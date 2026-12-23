#!/usr/bin/env bash
# Drop the throwaway perf DB created by setup.sh (PRF-07). Same name guard as setup.sh: the dev DB `webkit` is refused.
# Usage: PERF_DB=webkit_g6 tools/perf/teardown.sh [--i-know]
set -euo pipefail
cd "$(dirname "$0")/../.."
[[ ${1-} == --i-know ]] && export PERF_I_KNOW=1
. tools/perf/guard.sh
DB=${PERF_DB:-webkit_g6}
perf_guard_db "$DB"; perf_guard_host "${PERF_DB_HOST:-localhost}"
docker compose exec -T db dropdb -U webkit --if-exists --force "$DB"
echo "dropped $DB"

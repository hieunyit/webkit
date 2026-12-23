#!/usr/bin/env bash
# Safety guards for the perf tools (PRF-07). Source this file; do not run it.
#   perf_guard_db <name>     only throwaway DB names: ^webkit_(perf|bench|soak|g6)[a-z0-9_]*$. Never the dev DB `webkit`.
#   perf_guard_host <host>   only localhost / 127.0.0.1 / ::1 / a unix socket dir; anything else needs PERF_I_KNOW=1
#                            (the script's `--i-know` flag sets it). The override is recorded by env-capture.sh.
#   perf_check_load          waits up to PERF_LOAD_WAIT s (default 120) for the 1 min load average to drop below
#                            25% of the cores, then refuses. PERF_ALLOW_LOAD=1 overrides (recorded in env.txt).
# All of them print to stderr and return non-zero; callers run under `set -e`.

PERF_DB_NAME_RE='^webkit_(perf|bench|soak|g6)[a-z0-9_]*$'

perf_guard_db() {
  local name=${1-}
  if [[ -z $name ]]; then
    echo "perf guard: empty database name" >&2; return 1
  fi
  if [[ ! $name =~ $PERF_DB_NAME_RE ]]; then
    echo "perf guard: refusing DB '$name': perf tools only touch throwaway DBs matching $PERF_DB_NAME_RE (never the dev DB 'webkit')" >&2
    return 1
  fi
}

perf_guard_host() {
  local host=${1-localhost}
  case $host in
    localhost|127.0.0.1|::1|/*) return 0 ;;
  esac
  if [[ ${PERF_I_KNOW:-} == 1 ]]; then
    echo "perf guard: WARNING non-local DB host '$host' allowed by --i-know / PERF_I_KNOW=1" >&2
    return 0
  fi
  echo "perf guard: refusing non-local DB host '$host' (pass --i-know or PERF_I_KNOW=1 if you really mean it)" >&2
  return 1
}

perf_check_load() {
  local file=${PERF_LOADAVG_FILE:-/proc/loadavg} ncpu=${PERF_NCPU:-$(nproc)}
  local wait=${PERF_LOAD_WAIT:-120} waited=0 load
  while :; do
    load=$(cut -d' ' -f1 "$file")
    # load < 25% of cores  <=>  load*4 < ncpu
    if awk -v l="$load" -v n="$ncpu" 'BEGIN{exit !(l*4 < n)}'; then return 0; fi
    if (( waited >= wait )); then
      if [[ ${PERF_ALLOW_LOAD:-} == 1 ]]; then
        echo "perf guard: WARNING load $load >= 25% of $ncpu cores, continuing (PERF_ALLOW_LOAD=1)" >&2
        return 0
      fi
      echo "perf guard: refusing to measure: 1 min load $load >= 25% of $ncpu cores after ${waited}s (PERF_ALLOW_LOAD=1 overrides; it is recorded in env.txt)" >&2
      return 1
    fi
    sleep 5; waited=$((waited + 5))
  done
}

#!/usr/bin/env bash
# Record the measurement environment (PRF-07). Usage:
#   tools/perf/env-capture.sh <env.txt>           write the "before" snapshot
#   tools/perf/env-capture.sh --after <env.txt>   append the load average after the run
# Fields: commit, go version, kernel, CPU model + cores, governor, RAM, load 1/5/15 before and after,
# Postgres version and settings, k6 version, dataset sizes, server config flags, guard overrides.
# Best effort: a field that cannot be read is written as "n/a", never fatal.
set -uo pipefail
cd "$(dirname "$0")/../.."

load() { cut -d' ' -f1-3 /proc/loadavg 2>/dev/null || echo n/a; }

if [[ ${1-} == --after ]]; then
  echo "load_after_1_5_15: $(load)" >> "$2"
  exit 0
fi
out=${1:?usage: env-capture.sh [--after] <env.txt>}

psql_q() { docker compose exec -T db psql -U webkit -d postgres -Atc "$1" 2>/dev/null || echo n/a; }
pgset() { psql_q "show $1" | head -n1; }
K6_IMG=${K6_IMG:-grafana/k6:0.54.0}
GO_IMG=${GO_IMG:-golang:1.26}

{
  echo "date_utc: $(date -u +%FT%TZ)"
  echo "commit: $(git rev-parse HEAD 2>/dev/null || echo n/a)$(git diff --quiet 2>/dev/null || echo ' (dirty)')"
  echo "go_version: $(docker run --rm "$GO_IMG" go version 2>/dev/null || echo n/a)"
  echo "kernel: $(uname -sr)"
  echo "cpu_model: $(awk -F': ' '/model name/{print $2; exit}' /proc/cpuinfo 2>/dev/null || echo n/a)"
  echo "cpu_cores: $(nproc)"
  echo "cpu_governor: $(cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_governor 2>/dev/null || echo n/a)"
  echo "ram_total_mib: $(awk '/MemTotal/{printf "%d", $2/1024}' /proc/meminfo 2>/dev/null || echo n/a)"
  echo "load_before_1_5_15: $(load)"
  echo "postgres_version: $(psql_q 'show server_version')"
  for p in shared_buffers max_connections synchronous_commit; do echo "pg_$p: $(pgset $p)"; done
  echo "k6_version: $(docker run --rm "$K6_IMG" version 2>/dev/null | head -n1 || echo n/a)"
  echo "dataset: ${PERF_DATASET:-50k users / 200k audit / 50k jobs / 50k resources (tools/perf/seed.sql)}"
  echo "server_config_flags: ${PERF_SERVER_FLAGS:-unset (set PERF_SERVER_FLAGS='db.max_conns=10 hash_chain=on ...'; the config used is in the run dir webkit.yaml)}"
  echo "redis: $([[ -n ${WEBKIT_REDIS_URL:-} ]] && echo yes || echo no)"
  echo "perf_db: ${PERF_DB:-n/a}"
  echo "guard_override_i_know: ${PERF_I_KNOW:-0}"
  echo "guard_override_allow_load: ${PERF_ALLOW_LOAD:-0}"
} > "$out"

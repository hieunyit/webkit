#!/usr/bin/env bash
# Start the databases of a CI job from the cached images and wait until they accept connections on localhost.
# It replaces `services:`, whose images the runner pulls before any step, so no cache can serve them.
# Run after .github/actions/docker-images with groups "postgres redis".
# Usage: [POSTGRES_DB=webkit] tools/ci/services.sh postgres|redis...
# Env: CI_SERVICES_TIMEOUT (seconds per service, default 60).
set -euo pipefail
cd "$(dirname "$0")/../.."
timeout="${CI_SERVICES_TIMEOUT:-60}"

[ $# -gt 0 ] || { echo "usage: $0 postgres|redis..." >&2; exit 2; }
for name in "$@"; do
  case "$name" in
    postgres)
      args=(-p 5432:5432 -e POSTGRES_USER=webkit -e POSTGRES_PASSWORD=webkit -e "POSTGRES_DB=${POSTGRES_DB:-webkit}")
      # over TCP: while the image initialises the cluster, its temporary server listens on the socket only
      check=(pg_isready -q -h 127.0.0.1 -U webkit) ;;
    redis)
      args=(-p 6379:6379)
      check=(redis-cli ping) ;;
    *) echo "services: unknown service: $name" >&2; exit 2 ;;
  esac
  image=$(awk -v g="$name" '$1 == g { print $2 }' tools/ci/docker-images.txt)
  # --pull never: a missing image is a missing cache step, not a reason to ask the registry
  docker run -d --pull never --name "ci-$name" "${args[@]}" "$image" >/dev/null
  deadline=$((SECONDS + timeout))
  until docker exec "ci-$name" "${check[@]}" >/dev/null 2>&1; do
    if ((SECONDS >= deadline)); then
      echo "::error::$name is not ready after ${timeout}s"
      docker logs "ci-$name" >&2 || true
      exit 1
    fi
    sleep 1
  done
  echo "$name is ready ($image)"
done

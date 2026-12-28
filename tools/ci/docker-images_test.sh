#!/usr/bin/env bash
# Tests docker-images.sh with a fake docker on PATH, and check-images.sh on throwaway trees.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fails=0
fail() { echo "FAIL: $*"; fails=1; }

mkdir "$tmp/bin"
# The fake keeps "local images" in $FAKE/images. A tarball is the list of saved names; load fails on "corrupt".
# Digests survive load only with the containerd store, as in Docker.
cat >"$tmp/bin/docker" <<'SH'
#!/usr/bin/env bash
echo "$*" >>"$FAKE/calls"
store() { [ -e "$FAKE/containerd" ]; }
case "$1" in
  info) if store; then echo '[[driver-type io.containerd.snapshotter.v1]]'; else echo '[[Backing Filesystem extfs]]'; fi ;;
  ps) cat "$FAKE/running" 2>/dev/null || true ;;
  pull)
    if [[ "$3" == public.ecr.aws/* && -e "$FAKE/ecr-down" ]]; then echo 'Data limit exceeded' >&2; exit 1; fi
    n=$(cat "$FAKE/failures" 2>/dev/null || echo 0)
    if [ "$n" -gt 0 ]; then echo $((n - 1)) >"$FAKE/failures"; echo 'Data limit exceeded' >&2; exit 1; fi
    echo "$3" >>"$FAKE/images" ;;
  image) grep -Fxq -- "$3" "$FAKE/images" ;;
  tag)
    echo "$3" >>"$FAKE/images"
    if store && [[ "$2" == *@sha256:* ]]; then echo "$3@${2##*@}" >>"$FAKE/images"; fi
    echo "$2" >>"$FAKE/digests.${3//\//_}" ;;
  save)
    shift 2; out=$1; shift
    for name; do grep -Fxq -- "$name" "$FAKE/images" || exit 1; echo "$name"; cat "$FAKE/digests.${name//\//_}" 2>/dev/null || true; done >"$out" ;;
  load)
    grep -q corrupt "$4" && exit 1
    if store; then cat "$4" >>"$FAKE/images"; else grep -v @sha256: "$4" >>"$FAKE/images" || true; fi ;;
  *) exit 1 ;;
esac
SH
cat >"$tmp/bin/systemctl" <<'SH'
#!/usr/bin/env bash
if grep -q '"containerd-snapshotter": *true' "$CI_IMAGES_DAEMON_JSON" 2>/dev/null && [ ! -e "$FAKE/no-store" ]; then
  touch "$FAKE/containerd"
fi
echo restart >>"$FAKE/calls"
SH
printf '#!/bin/sh\nshift\nexec "$@"\n' >"$tmp/bin/sudo"
chmod +x "$tmp"/bin/*

a=$(printf 'a%.0s' {1..64})
go=reg.example/library/golang:1
db="reg.example/library/postgres:16@sha256:$a"
printf '# comment\ngo %s\ndb %s\n' "$go" "$db" >"$tmp/list"

# job [VAR=value...] <command> <group>...: one CI job on a fresh runner; the tarball persists like a restored cache.
export FAKE="$tmp/fake" CI_IMAGES_DAEMON_JSON="$tmp/fake/daemon.json"
fresh() { rm -rf "$FAKE"; mkdir "$FAKE"; : >"$FAKE/images"; : >"$FAKE/calls"; : >"$tmp/output"; }
job() {
  local env=()
  while [[ $1 == *=* ]]; do env+=("$1"); shift; done
  got=0
  env PATH="$tmp/bin:$PATH" CI_IMAGES_LIST="$tmp/list" CI_IMAGES_TARBALL="$tmp/images.tar" CI_IMAGES_DELAY=0 \
    CI_IMAGES_ENABLE_CONTAINERD=1 CACHE_HIT= EVENT_NAME=push GITHUB_OUTPUT="$tmp/output" "${env[@]}" \
    bash "$here/docker-images.sh" "$@" >"$tmp/log" 2>&1 || got=$?
}
want() { # name, exit, save output, number of pulls
  local save pulls
  save=$(sed -n 's/^save=//p' "$tmp/output" | tail -n1)
  pulls=$(grep -c '^pull ' "$FAKE/calls" || true)
  [ "$got/$save/$pulls" = "$2/$3/$4" ] || { fail "$1: exit/save/pulls $got/$save/$pulls, want $2/$3/$4"; cat "$tmp/log"; }
}

for group in go db; do
  rm -f "$tmp/images.tar"
  fresh; job prepare "$group"; want "$group miss" 0 1 1
  fresh; job CACHE_HIT=true prepare "$group"; want "$group hit" 0 0 0
  rm -f "$tmp/images.tar"
  fresh; echo 2 >"$FAKE/failures"; job prepare "$group"; want "$group fails then succeeds" 0 1 3
  rm -f "$tmp/images.tar"
  fresh; echo 99 >"$FAKE/failures"; job prepare "$group"; want "$group all pulls fail" 1 "" 5
  grep -q '::error::could not pull' "$tmp/log" || fail "$group: no clear error"
  echo corrupt >"$tmp/images.tar"
  fresh; job prepare "$group"; want "$group corrupt tarball" 0 1 1
  grep -q '::warning::cannot load' "$tmp/log" || fail "$group: corrupt tarball not reported"
  echo corrupt >"$tmp/images.tar"
  fresh; job CACHE_HIT=true prepare "$group"; want "$group corrupt tarball under the exact key" 0 0 1
  grep -q '::warning::the cache entry for this key is unusable' "$tmp/log" || fail "$group: unusable cache entry not reported"
done

# moving tag restored from an older week
echo "$go" >"$tmp/images.tar"
fresh; job CACHE_HIT=false prepare go; want "old week: refreshed" 0 1 1
fresh; echo "$go" >"$tmp/images.tar"; echo 99 >"$FAKE/failures"; job CACHE_HIT=false prepare go
want "old week, registry down: cached copy used" 0 0 2
fresh; echo "$go" >"$tmp/images.tar"; job CACHE_HIT=false EVENT_NAME=pull_request prepare go
want "old week, pull request: used as is" 0 0 0
# a pinned ref is never refreshed
rm -f "$tmp/images.tar"; fresh; job prepare db; fresh; job CACHE_HIT=false prepare db; want "pinned ref not refreshed" 0 0 0

# the daemon is left alone for a moving tag, while containers run, and when the store does not come up
rm -f "$tmp/images.tar"
fresh; job prepare go; grep -q restart "$FAKE/calls" && fail "go group restarted Docker"
rm -f "$tmp/images.tar"
fresh; echo abc >"$FAKE/running"; job prepare db; want "running containers: pull, no save" 0 0 1
grep -q restart "$FAKE/calls" && fail "restarted Docker under running containers"
fresh; touch "$FAKE/no-store"; echo '{"x":1}' >"$CI_IMAGES_DAEMON_JSON"; job prepare db; want "store unavailable: pull, no save" 0 0 1
[ "$(cat "$CI_IMAGES_DAEMON_JSON")" = '{"x":1}' ] || fail "daemon.json not restored"
fresh; echo '{"x":1}' >"$CI_IMAGES_DAEMON_JSON"; job prepare db; want "store enabled" 0 1 1
[ "$(jq -c '[.x, .features["containerd-snapshotter"]]' "$CI_IMAGES_DAEMON_JSON")" = '[1,true]' ] || fail "daemon.json not merged"

# keys: stable for pins, weekly with a restore prefix for moving tags, an unknown group fails
fresh; job key db; grep -qx "restore_key=" "$tmp/output" || fail "pinned group has a restore prefix"
grep -qE '^cache_key=ci-images-v1-db-[0-9a-f]{16}$' "$tmp/output" || fail "pinned key: $(cat "$tmp/output")"
fresh; job key go; grep -qE '^cache_key=ci-images-v1-go-[0-9a-f]{16}-[0-9]{4}-W[0-9]{2}$' "$tmp/output" || fail "moving key"
grep -qE '^restore_key=ci-images-v1-go-[0-9a-f]{16}-$' "$tmp/output" || fail "moving restore prefix"
job key nope; [ "$got" = 1 ] || fail "unknown group accepted"

# Group "dockerfile": the base images of the Dockerfile, without its own stages.
printf 'FROM %s AS build\nRUN true\nFROM build AS again\nFROM reg.example/base:1@sha256:%s\n' "$db" "$a" >"$tmp/Dockerfile"
rm -f "$tmp/images.tar"
fresh; job CI_IMAGES_DOCKERFILE="$tmp/Dockerfile" prepare dockerfile; want "dockerfile miss" 0 1 2
fresh; job CI_IMAGES_DOCKERFILE="$tmp/Dockerfile" CACHE_HIT=true prepare dockerfile; want "dockerfile hit" 0 0 0
echo 'FROM scratch' >"$tmp/Dockerfile"
fresh; job CI_IMAGES_DOCKERFILE="$tmp/Dockerfile" key dockerfile; [ "$got" = 1 ] || fail "Dockerfile without a base image accepted"
rm -f "$tmp/images.tar"

# Mirror: a pinned official image comes from mirror.gcr.io when public.ecr.aws refuses it; a moving tag does not, and
# neither does a pinned one without the containerd store, where its digest would be lost.
printf 'pin public.ecr.aws/docker/library/pg:1@sha256:%s\nmove public.ecr.aws/docker/library/go:1\n' "$a" >>"$tmp/list"
fresh; touch "$FAKE/ecr-down"; job prepare pin; want "mirror" 0 1 2
grep -Fxq "pull --quiet mirror.gcr.io/library/pg:1@sha256:$a" "$FAKE/calls" || fail "mirror ref: $(cat "$FAKE/calls")"
rm -f "$tmp/images.tar"
fresh; touch "$FAKE/ecr-down"; job prepare move; want "no mirror for a moving tag" 1 "" 5
fresh; touch "$FAKE/ecr-down" "$FAKE/no-store"; job prepare pin; want "no mirror without the containerd store" 1 "" 5
rm -f "$tmp/images.tar"

# check-images.sh
ecr=public.ecr.aws/docker/library
pg="$ecr/postgres:16@sha256:$a"
other="$ecr/postgres:16@sha256:$(printf 'b%.0s' {1..64})"
check() { # name, expected exit, list, GO_IMG, service image, rolling-upgrade image
  rm -rf "$tmp/r"
  mkdir -p "$tmp/r/.github/workflows" "$tmp/r/tools/ci" "$tmp/r/tools/contract"
  printf '%s\n' "$3" >"$tmp/r/tools/ci/docker-images.txt"
  printf 'env:\n  GO_IMG: %s\n  WEBKIT_GO_IMAGE: %s\n        image: %s\n' "$4" "$4" "$5" >"$tmp/r/.github/workflows/ci.yml"
  printf 'docker run %s\n' "$6" >"$tmp/r/tools/contract/rolling-upgrade.sh"
  got=0
  bash "$here/check-images.sh" "$tmp/r" >/dev/null 2>&1 || got=1
  [ "$got" = "$2" ] || fail "check-images $1: exit $got, want $2"
}
ok="go $ecr/golang:1
postgres $pg"
check "in sync" 0 "$ok" "$ecr/golang:1" "$pg" "$pg"
check "go bumped" 1 "$ok" "$ecr/golang:2" "$pg" "$pg"
check "service digest bumped" 1 "$ok" "$ecr/golang:1" "$other" "$pg"
check "script digest bumped" 1 "$ok" "$ecr/golang:1" "$pg" "$other"
check "stale list entry" 1 "$ok
redis $ecr/redis:7" "$ecr/golang:1" "$pg" "$pg"
bash "$here/check-images.sh" >/dev/null || fail "check-images on this repository"

[ "$fails" = 0 ] && echo "docker-images tests: ok"
exit "$fails"

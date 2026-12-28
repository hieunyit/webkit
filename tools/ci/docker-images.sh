#!/usr/bin/env bash
# CI image cache behind .github/actions/docker-images: public.ecr.aws limits anonymous pulls ("Data limit exceeded"),
# so the images of tools/ci/docker-images.txt are kept in an Actions cache `docker save` tarball.
#
#   docker-images.sh key <group>...      write cache_key, restore_key and tarball to $GITHUB_OUTPUT
#   docker-images.sh prepare <group>...  load the restored tarball, pull what is missing; save=1 asks to save it
#
# Digest pins: the classic Docker image store drops the manifest digest on `docker load`, so `docker run
# repo:tag@sha256:...` would pull again. The containerd image store keeps it, so a group with a pinned ref switches the
# runner's daemon to that store first. That restarts Docker, so it is skipped while containers run (services:); then,
# or when the switch fails, the pinned images are simply pulled and nothing is saved.
#
# Group "dockerfile" is not in the list: it is the base images of deploy/Dockerfile, read from its FROM lines, so a digest
# bump there needs no second edit. `docker build` then finds them in the containerd store and pulls nothing.
#
# Mirror: public.ecr.aws/docker/library is a copy of Docker's official images. When it refuses a pinned ref, the same
# digest is pulled from mirror.gcr.io and tagged with the ref's own name; the digest makes the content identical. A moving
# tag has no such proof and is not taken from the mirror.
#
# Moving tags: the key carries the ISO week and restore_key matches an older week. The first run of a week outside a
# pull request pulls the tag again and saves it; if the registry refuses, the old copy is used. Pull requests use what
# is cached and save only when there was nothing, so they do not fill the repository's cache with copies.
#
# Environment: CACHE_HIT (restore's cache-hit), EVENT_NAME, CI_IMAGES_ATTEMPTS (per ref, default 5), CI_IMAGES_MAX_WAIT
# (seconds, no retry starts after it, default 300), CI_IMAGES_DELAY (first backoff, default 5), CI_IMAGES_LIST,
# CI_IMAGES_DOCKERFILE, CI_IMAGES_TARBALL, CI_IMAGES_ENABLE_CONTAINERD (default 1 on GitHub Actions), CI_IMAGES_DAEMON_JSON.
set -euo pipefail

list="${CI_IMAGES_LIST:-$(dirname "${BASH_SOURCE[0]}")/docker-images.txt}"
dockerfile="${CI_IMAGES_DOCKERFILE:-$(dirname "${BASH_SOURCE[0]}")/../../deploy/Dockerfile}"
attempts="${CI_IMAGES_ATTEMPTS:-5}"
max_wait="${CI_IMAGES_MAX_WAIT:-300}"
first_delay="${CI_IMAGES_DELAY:-5}"
enable_containerd="${CI_IMAGES_ENABLE_CONTAINERD:-${GITHUB_ACTIONS:+1}}"
daemon_json="${CI_IMAGES_DAEMON_JSON:-/etc/docker/daemon.json}"

warn() { echo "::warning::$*"; }
die() { echo "::error::$*" >&2; exit 1; }
out() { echo "$1=$2"; if [[ -n "${GITHUB_OUTPUT:-}" ]]; then echo "$1=$2" >>"$GITHUB_OUTPUT"; fi; }

# load_refs <group>...: fills refs, tarball, pinned (some ref has a digest) and moving (some ref has none).
load_refs() {
  local g found
  [[ $# -gt 0 ]] || die "no image group given"
  refs=()
  for g in "$@"; do
    if [[ "$g" == dockerfile ]]; then
      found=$(awk '$1 == "FROM" && $2 ~ /\// { print $2 }' "$dockerfile" | sort -u)
      [[ -n "$found" ]] || die "no base image in $dockerfile"
    else
      found=$(awk -v g="$g" '$1 == g { print $2 }' "$list")
      [[ -n "$found" ]] || die "no image group '$g' in $list"
    fi
    mapfile -t -O "${#refs[@]}" refs <<<"$found"
  done
  local IFS=+
  group_id="$*"
  tarball="${CI_IMAGES_TARBALL:-${RUNNER_TEMP:-/tmp}/ci-images-$group_id.tar}"
  pinned=0 moving=0
  for g in "${refs[@]}"; do
    if [[ "$g" == *@sha256:* ]]; then pinned=1; else moving=1; fi
  done
}

cmd_key() {
  load_refs "$@"
  local key
  key="ci-images-v1-$group_id-$(printf '%s\n' "${refs[@]}" | sha256sum | cut -c1-16)"
  if [[ "$moving" == 1 ]]; then
    out restore_key "$key-"
    key="$key-$(date -u +%G-W%V)"
  else
    out restore_key ""
  fi
  out cache_key "$key"
  out tarball "$tarball"
}

sudo_cmd() { if [[ "$(id -u)" == 0 ]]; then "$@"; else sudo -n "$@"; fi; }

store_is_containerd() {
  [[ "$(docker info --format '{{ .DriverStatus }}' 2>/dev/null)" == *io.containerd.snapshotter* ]]
}

restart_docker() {
  sudo_cmd systemctl restart docker || return 1
  local _
  for _ in {1..60}; do
    if docker info >/dev/null 2>&1; then return 0; fi
    sleep 1
  done
  return 1
}

# Best effort: returns non-zero and leaves the daemon as it was when the containerd store cannot be enabled.
ensure_containerd_store() {
  store_is_containerd && return 0
  [[ "$enable_containerd" == 1 ]] || return 1
  if [[ -n "$(docker ps -q 2>/dev/null)" ]]; then
    warn "containers are running: not restarting Docker"
    return 1
  fi
  local new old had=0
  new=$(mktemp) old=$(mktemp)
  if sudo_cmd test -s "$daemon_json"; then
    had=1
    sudo_cmd cat "$daemon_json" >"$old" || return 1
    jq '.features = ((.features // {}) + {"containerd-snapshotter": true})' "$old" >"$new" || return 1
  else
    echo '{"features":{"containerd-snapshotter":true}}' >"$new"
  fi
  [[ -s "$new" ]] || return 1
  echo "enabling the containerd image store"
  sudo_cmd install -D -m 0644 "$new" "$daemon_json" || return 1
  if restart_docker && store_is_containerd; then return 0; fi
  warn "the containerd image store did not come up: restoring $daemon_json"
  if [[ "$had" == 1 ]]; then sudo_cmd install -m 0644 "$old" "$daemon_json"; else sudo_cmd rm -f "$daemon_json"; fi
  restart_docker || warn "Docker did not restart"
  return 1
}

# pull_mirror <ref>: succeeds only when <ref> itself resolves afterwards (needs the containerd store).
pull_mirror() {
  local ref=$1 mirror
  [[ "$ref" == public.ecr.aws/docker/library/*@sha256:* ]] && store_is_containerd || return 1
  mirror="mirror.gcr.io/library/${ref#public.ecr.aws/docker/library/}"
  echo "trying the mirror: docker pull $mirror"
  docker pull --quiet "$mirror" && docker tag "$mirror" "${ref%@*}" && docker image inspect "$ref" >/dev/null 2>&1
}

# pull <ref> <attempts>: with exponential backoff.
pull() {
  local ref=$1 max=$2 n delay=$first_delay
  for ((n = 1; n <= max; n++)); do
    echo "docker pull $ref (attempt $n/$max)"
    if docker pull --quiet "$ref" || pull_mirror "$ref"; then return 0; fi
    if ((n == max || SECONDS + delay > max_wait)); then break; fi
    echo "pull failed; retrying in ${delay}s"
    sleep "$delay"
    delay=$((delay * 2 > 60 ? 60 : delay * 2))
  done
  return 1
}

cmd_prepare() {
  load_refs "$@"
  local ref containerd=1 pulled=0 stale=0 save=0
  if [[ "$pinned" == 1 ]] && ! ensure_containerd_store; then
    containerd=0
    warn "no containerd image store: digest-pinned images cannot be cached, pulling them"
  fi

  if [[ -s "$tarball" ]]; then
    if ! docker load --quiet --input "$tarball"; then warn "cannot load $tarball: pulling instead"; fi
  else
    echo "no cached images"
  fi

  for ref in "${refs[@]}"; do
    if ! docker image inspect "$ref" >/dev/null 2>&1; then
      pull "$ref" "$attempts" ||
        die "could not pull $ref (up to $attempts attempts, ${SECONDS}s) and no cached copy: the registry is limiting or unavailable; rerun the failed job later"
      pulled=1
    elif [[ "$ref" != *@sha256:* && "${CACHE_HIT:-}" != true && "${EVENT_NAME:-}" != pull_request ]]; then
      # a copy from an older week
      if pull "$ref" 2; then pulled=1; else
        stale=1
        warn "could not refresh $ref: using the cached copy"
      fi
    fi
    # `docker save` needs a name; a pull by digest leaves none
    if [[ "$ref" == *@sha256:* ]]; then docker tag "$ref" "${ref%@*}" || warn "cannot tag $ref"; fi
  done

  if [[ "$pulled" == 1 && "$containerd" == 1 && "${CACHE_HIT:-}" == true ]]; then
    warn "the cache entry for this key is unusable, so every run pulls: delete the ci-images cache of groups: $*"
  fi
  if [[ "$pulled" == 1 && "$stale" == 0 && "$containerd" == 1 && "${CACHE_HIT:-}" != true ]]; then
    rm -f "$tarball"
    if docker save --output "$tarball" "${refs[@]%@*}"; then
      save=1
    else
      warn "docker save failed: nothing to cache"
      rm -f "$tarball"
    fi
  fi
  out save "$save"
}

case "${1:-}" in
  key) shift; cmd_key "$@" ;;
  prepare) shift; cmd_prepare "$@" ;;
  *) echo "usage: $0 key|prepare <group>..." >&2; exit 2 ;;
esac

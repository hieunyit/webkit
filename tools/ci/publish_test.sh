#!/usr/bin/env bash
# Exercise the workflow's actual shell with a fake registry and signing identity.
set -euo pipefail
cd "$(dirname "$0")/../.."
workflow=.github/workflows/ci.yml
job() {
  awk -v job="$1:" '/^  [a-zA-Z0-9_-]+:/ {show=($1==job)} show' "$workflow"
}
build=$(job build-image)
dast=$(job dast)
publish=$(job publish)
require() { grep -Fq -- "$1" <<<"$2" || { echo "missing $1" >&2; exit 1; }; }
# Match the whole expression so a trailing bypass cannot escape the gate.
condition=$(sed -n '/^    if: >-$/,/^    runs-on:/p' <<<"$publish")
[[ "$condition" == "    if: >-
      !cancelled() && needs.ci-gate.result == 'success' && needs.build-image.result == 'success' &&
      github.event_name == 'push' && startsWith(github.ref, 'refs/tags/v') && !github.event.deleted
    runs-on: ubuntu-latest" ]]
require 'needs: [ci-gate, build-image]' "$publish"
require 'needs: [build-image]' "$dast"
require 'check-release-state.mjs --tag "$GITHUB_REF_NAME"' "$build"
require 'git merge-base --is-ancestor "$GITHUB_SHA" origin/master' "$build"
require 'uses: aquasecurity/trivy-action@' "$build"
require 'image-ref: webkit:ci' "$build"
require 'docker save -o image.tar webkit:ci' "$build"
require 'docker run -d --name app "${args[@]}" "$SCANNED_IMAGE"' "$dast"
for consumer in "$dast" "$publish"; do
  require 'artifact-ids: ${{ needs.build-image.outputs.artifact-id }}' "$consumer"
  require 'IMAGE_ID: ${{ needs.build-image.outputs.image-id }}' "$consumer"
  require 'CHECKSUMS: ${{ needs.build-image.outputs.checksums }}' "$consumer"
done
if grep -Eq 'packages: write|id-token: write|docker/login-action|docker push|--push|^ +push:' <<<"$build$dast"; then
  echo 'pre-gate job may publish' >&2; exit 1
fi
if grep -Eq 'docker build|docker/build-push-action' <<<"$dast$publish"; then
  echo 'image rebuilt after scan' >&2; exit 1
fi

# Extract one named run block, stopping at the next workflow step.
script() {
  awk -v name="$1" 'index($0, "- name: " name) {step=1}
    step && /^        run: \|/ {body=1; next}
    body && NF && !/^          / {exit}
    body {print substr($0,11)}' <<<"$2"
}
load=$(script 'Verify and load' "$publish")
dast_load=$(script 'Verify and load' "$dast")
# DAST may load into either Docker image store, so only its id check differs from publish: the checksum checks and
# the load itself must be the same lines, in the same order.
[[ -n "$load" && "$(head -n 4 <<<"$load")" == "$(head -n 4 <<<"$dast_load")" ]]
release=$(script 'Push candidate' "$publish")
[[ -n "$release" ]]
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"

# The DAST load accepts the config digest (classic store) or the index digest (containerd store), read from the
# verified tarball, and nothing else.
cfg="$(printf '%064d' 7)" top="sha256:$(printf '%064d' 8)"
mkdir dast && (cd dast
  echo "[{\"Config\":\"blobs/sha256/$cfg\"}]" > manifest.json
  echo "{\"manifests\":[{\"digest\":\"$top\"}]}" > index.json
  tar -cf image.tar manifest.json index.json
  sha256sum image.tar > SHA256SUMS)
dast_run() {
  (cd dast && : > env && CHECKSUMS=$(sha256sum SHA256SUMS | cut -d' ' -f1) IMAGE_ID=$1 LOADED=$2 GITHUB_ENV=env \
    bash -euo pipefail -c 'docker() { case "$1" in load) test "$3" = image.tar ;; image) echo "$LOADED" ;; *) exit 2 ;; esac; }
'"$dast_load" && grep -Fxq "SCANNED_IMAGE=$2" env)
}
dast_run "sha256:$cfg" "sha256:$cfg"
dast_run "$top" "$top"
dast_run "sha256:$cfg" "$top"
if dast_run "sha256:$(printf '%064d' 9)" "sha256:$cfg" 2>/dev/null; then echo 'dast accepted a foreign image id' >&2; exit 1; fi
if dast_run "sha256:$cfg" "sha256:$(printf '%064d' 9)" 2>/dev/null; then echo 'dast accepted a foreign loaded image' >&2; exit 1; fi
export GITHUB_RUN_ID=123 GITHUB_RUN_ATTEMPT=1 GITHUB_STEP_SUMMARY="$tmp/summary"
export GITHUB_SERVER_URL=https://github.com GITHUB_WORKFLOW_REF=org/repo/.github/workflows/ci.yml@refs/tags/v1.2.3
export REGISTRY=registry.invalid IMAGE_NAME=Org/Repo GITHUB_SHA=abc
export IMAGE_ID="sha256:$(printf '%064d' 1)" DIGEST="sha256:$(printf '%064d' 2)"
printf 'image' > image.tar
echo '{"name":"demo"}' > sbom.spdx.json
sha256sum image.tar sbom.spdx.json > SHA256SUMS
CHECKSUMS=$(sha256sum SHA256SUMS | cut -d' ' -f1)
export CHECKSUMS

docker() {
  case "$1" in
    load) test "$3" = image.tar ;;
    image) echo "${LOADED_ID:-$IMAGE_ID}" ;;
    tag) test "$2" = "$IMAGE_ID" ;;
    push) echo "$2" >> pushes; echo "${2##*:}: digest: $DIGEST size: 123" ;;
    manifest) test "$3" = "registry.invalid/org/repo@$DIGEST"
      jq -n --arg id "${REMOTE_ID:-$IMAGE_ID}" '{config:{digest:$id}}' ;;
    *) exit 2 ;;
  esac
}
cosign() {
  test "${!#}" = "registry.invalid/org/repo@$DIGEST"
  if [[ "$1" == "${FAIL_STEP:-}" ]]; then return 1; fi
  if [[ "$1" == verify* ]]; then
    [[ "$*" == *"--certificate-identity $GITHUB_SERVER_URL/$GITHUB_WORKFLOW_REF "* ]]
    [[ "$*" == *"--certificate-oidc-issuer https://token.actions.githubusercontent.com "* ]]
  fi
  if [[ "$1" == verify-attestation ]]; then
    jq -n --arg name "${PREDICATE:-demo}" '{payload:({predicate:{name:$name}} | @base64)}'
  fi
}
export -f docker cosign
run_release() {
  : > pushes
  GITHUB_REF_NAME=$1 bash -euo pipefail -c "$load
$release" > output 2>&1
}
blocked() {
  if run_release "$1"; then echo "unexpected success for $1" >&2; exit 1; fi
  [[ $(wc -l < pushes) -eq $2 ]]
  if [[ $2 == 1 ]]; then grep -Fxq 'registry.invalid/org/repo:candidate-123-1' pushes; fi
}
blocked vbad 0
LOADED_ID=$DIGEST blocked v1.2.3 0
echo changed >> image.tar
blocked v1.2.3 0
printf 'image' > image.tar
REMOTE_ID=$DIGEST blocked v1.2.3 1
for step in sign attest verify verify-attestation; do FAIL_STEP=$step blocked v1.2.3 1; done
PREDICATE=changed blocked v1.2.3 1
run_release v1.2.3-rc.1
[[ $(wc -l < pushes) -eq 3 ]]
grep -Fxq 'registry.invalid/org/repo:1.2.3-rc.1' pushes
run_release v1.2.3
[[ $(wc -l < pushes) -eq 4 ]]
grep -Fxq 'registry.invalid/org/repo:1.2.3' pushes
grep -Fxq 'registry.invalid/org/repo:latest' pushes
grep -Fq "Image $IMAGE_ID uploaded as registry.invalid/org/repo@$DIGEST" summary
echo 'publish_test: ok'

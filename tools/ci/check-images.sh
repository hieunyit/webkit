#!/usr/bin/env bash
# tools/ci/docker-images.txt (the CI image cache) must name exactly the golang, postgres and redis images of
# public.ecr.aws that the workflows and rolling-upgrade.sh use. Usage: tools/ci/check-images.sh [repo root]
set -euo pipefail
cd "${1:-$(dirname "$0")/../..}"

files=(.github/workflows/*.yml tools/contract/rolling-upgrade.sh)
bad=0
err() { echo "check-images: $*" >&2; bad=1; }

listed=$(awk '$1 !~ /^#/ && NF >= 2 { print $2 }' tools/ci/docker-images.txt)
used=$(grep -hoE 'public\.ecr\.aws/docker/library/(golang|postgres|redis)[:@][A-Za-z0-9_.:@-]+' "${files[@]}" | sort -u || true)

while read -r ref; do
  [ -z "$ref" ] || grep -Fxq -- "$ref" <<<"$listed" || err "used but not in docker-images.txt: $ref"
done <<<"$used"
while read -r ref; do
  [ -z "$ref" ] || grep -Fxq -- "$ref" <<<"$used" || err "in docker-images.txt but not used: $ref"
done <<<"$listed"

go=$(awk '$1 == "go" { print $2 }' tools/ci/docker-images.txt)
for var in GO_IMG WEBKIT_GO_IMAGE; do
  value=$(sed -n "s/^  $var:[[:space:]]*//p" .github/workflows/ci.yml)
  [ "$value" = "$go" ] || err "$var of ci.yml is '$value', docker-images.txt has '$go'"
done

# The make targets run Go with `docker run`: a job of ci.yml that calls make needs the image cache before it.
while read -r job; do
  [ -z "$job" ] || err "job $job of ci.yml runs make without ./.github/actions/docker-images before it"
done < <(awk '
  /^  [A-Za-z0-9_-]+:/ { job = $1; sub(/:.*/, "", job); cached = 0 }
  /uses: \.\/\.github\/actions\/docker-images/ { cached = 1 }
  /^ +(- )?(run: )?make / && !cached { print job }' .github/workflows/ci.yml | sort -u)
# The runner pulls `services:` images before any step, so the cache cannot serve them: use tools/ci/services.sh.
if grep -nE '^    services:' .github/workflows/ci.yml >&2; then err "ci.yml uses services:"; fi
exit "$bad"

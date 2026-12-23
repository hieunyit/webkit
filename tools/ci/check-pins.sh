#!/usr/bin/env bash
# TST-09: the container images CI runs as tools (kubeconform, promtool) are pinned as tag@sha256, and every place
# naming the promtool image uses the same pin. Usage: tools/ci/check-pins.sh [repo root]
set -euo pipefail
cd "${1:-$(dirname "$0")/../..}"

files=(.github/workflows/*.yml deploy/helm/*.sh Makefile)
bad=0

for name in yannh/kubeconform prometheus/prometheus prom/prometheus; do
  refs=$(grep -HnoE "([a-z0-9.-]+/)?$name(:[A-Za-z0-9_.-]+)?(@sha256:[0-9a-f]+)?" "${files[@]}" || true)
  # "prom/prometheus" without a tag is prose (comments, messages), not an image reference
  [ "$name" = prom/prometheus ] && refs=$(grep -E "${name}[:@]" <<<"$refs" || true)
  unpinned=$(grep -vE ':[A-Za-z0-9_.-]+@sha256:[0-9a-f]{64}$' <<<"$refs" || true)
  if [ -n "$unpinned" ]; then
    echo "check-pins: not pinned as tag@sha256:" >&2
    echo "$unpinned" >&2
    bad=1
  fi
done

promtool=$(grep -hoE '(prom|prometheus)/prometheus[:@][A-Za-z0-9_.:@-]+' "${files[@]}" | sort -u || true)
if [ "$(grep -c . <<<"$promtool")" != 1 ]; then
  echo "check-pins: want exactly one promtool image, found:" >&2
  echo "${promtool:-none}" >&2
  bad=1
fi
grep -qE 'yannh/kubeconform:' "${files[@]}" || { echo "check-pins: no kubeconform image found" >&2; bad=1; }
exit "$bad"

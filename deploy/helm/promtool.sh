#!/usr/bin/env bash
# PrometheusRule checks: render templates/prometheusrule.yaml, unwrap the CRD's spec into a plain rule file, then
# `promtool check rules` + `promtool test rules webkit/tests/prometheusrule.test.yaml`.
# Usage: deploy/helm/promtool.sh   (helm on PATH; promtool from PATH, else the pinned prom/prometheus image via docker)
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
img="${PROMTOOL_IMAGE:-prom/prometheus:v3.16.0@sha256:e04987641b57704f408e31f6373ba4138ecf27cb4a165d24aabb6c38fddd0f06}"
helm="${HELM:-helm}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
# shellcheck disable=SC2086 # HELM may be a docker run prefix
$helm template w "$here/webkit" --set secrets.existingSecret=s --set pluginDB.existingSecret=p --set metrics.prometheusRule.enabled=true \
  --set monitoring.certManagerAlerts.enabled=true -s templates/prometheusrule.yaml |
  sed -n '/^spec:/,$p' | sed '1d; s/^  //' >"$work/rules.rendered.yaml"
grep -q '^groups:' "$work/rules.rendered.yaml" || { echo "promtool.sh: no rule groups rendered" >&2; exit 1; }
cp "$here/webkit/tests/prometheusrule.test.yaml" "$work/"
chmod -R a+rX "$work"
if command -v promtool >/dev/null 2>&1; then
  (cd "$work" && promtool check rules rules.rendered.yaml && promtool test rules prometheusrule.test.yaml)
else
  docker run --rm -v "$work:/t:ro" -w /t --entrypoint promtool "$img" check rules rules.rendered.yaml
  docker run --rm -v "$work:/t:ro" -w /t --entrypoint promtool "$img" test rules prometheusrule.test.yaml
fi

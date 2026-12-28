#!/usr/bin/env bash
# SECREV-H1 / SECREV-M7 chart checks. Usage: deploy/helm/check-secrev.sh  (needs `helm` on PATH)
set -euo pipefail
c="$(dirname "$0")/webkit"
t() { helm template w "$c" --set pluginDB.existingSecret=p "$@"; }
dep="$(t --set secrets.existingSecret=s -s templates/deployment.yaml)"
# TestSECREV_H1: the app Deployment has no envFrom and never sees the migrate URL or Secret.
! grep -q -E 'WEBKIT_DB_MIGRATE_URL|envFrom|webkit-migrate-secrets' <<<"$dep" || { echo "H1: app pod exposes migrate secret"; exit 1; }
# TestSECREV_H1: migrate Job and partitions CronJob read it from the dedicated Secret.
for t in job-migrate cronjob-partitions; do
  t -s "templates/$t.yaml" | grep -q 'name: webkit-migrate-secrets' || { echo "H1: $t must use migrate secret"; exit 1; }
done
# TestSECREV_H1: the audit-verify CronJob runs as the app: it never sees the migrate URL or Secret.
ver="$(t --set auditVerify.enabled=true -s templates/cronjob-audit-verify.yaml)"
! grep -q -E 'WEBKIT_DB_MIGRATE_URL|envFrom|webkit-migrate-secrets' <<<"$ver" || { echo "H1: audit-verify exposes migrate secret"; exit 1; }
# TestSECREV_M7: ingress with empty trusted_proxies is refused; default is non-empty.
! t --set ingress.enabled=true --set 'config.server.trusted_proxies=null' >/dev/null 2>&1 || { echo "M7: empty trusted_proxies accepted"; exit 1; }
t -s templates/configmap.yaml | grep -q '10.0.0.0/8' || { echo "M7: default trusted_proxies missing"; exit 1; }
echo ok

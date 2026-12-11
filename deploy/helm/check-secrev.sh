#!/usr/bin/env bash
# SECREV-H1 / SECREV-M7 chart checks. Usage: deploy/helm/check-secrev.sh  (needs `helm` on PATH)
set -euo pipefail
c="$(dirname "$0")/webkit"
dep="$(helm template w "$c" --set secrets.existingSecret=s -s templates/deployment.yaml)"
# TestSECREV_H1: the app Deployment has no envFrom and never sees the migrate URL or Secret.
! grep -q -E 'WEBKIT_DB_MIGRATE_URL|envFrom|webkit-migrate-secrets' <<<"$dep" || { echo "H1: app pod exposes migrate secret"; exit 1; }
# TestSECREV_H1: migrate Job and partitions CronJob read it from the dedicated Secret.
for t in job-migrate cronjob-partitions; do
  helm template w "$c" -s "templates/$t.yaml" | grep -q 'name: webkit-migrate-secrets' || { echo "H1: $t must use migrate secret"; exit 1; }
done
# TestSECREV_M7: ingress with empty trusted_proxies is refused; default is non-empty.
! helm template w "$c" --set ingress.enabled=true --set 'config.server.trusted_proxies=null' >/dev/null 2>&1 || { echo "M7: empty trusted_proxies accepted"; exit 1; }
helm template w "$c" -s templates/configmap.yaml | grep -q '10.0.0.0/8' || { echo "M7: default trusted_proxies missing"; exit 1; }
echo ok

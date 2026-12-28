#!/usr/bin/env bash
# Chart checks of EXTERNAL-7 4.3: migrate hook ordering, plugin DB passwords without a cluster, shutdown budget, /tmp.
# Usage: deploy/helm/check-chart.sh  (needs `helm` on PATH). What needs a live cluster (lookup: the passwords survive an
# upgrade) is described in docs/internal/review-ext/EXTERNAL-7-T2.md.
set -euo pipefail
c="$(dirname "$0")/webkit"
t() { helm template w "$c" --set pluginDB.existingSecret=p "$@"; }
die() { echo "$*" >&2; exit 1; }
has() { grep -qF -- "$2" <<<"$1" || die "$3"; }
hasnt() { if grep -qF -- "$2" <<<"$1"; then die "$3"; fi; }
refused() { # <message part> <helm args...>
  local want="$1" out; shift
  if out="$(helm template w "$c" "$@" 2>&1)"; then die "accepted: $*"; fi
  has "$out" "$want" "refused for another reason: $* -> $out"
}
# doc <yaml> <kind> <name>: the one document with this kind and metadata.name
doc() {
  awk -v k="kind: $2" -v n="  name: $3" 'function f() { if (a && b) printf "%s", d; d=""; a=b=0 }
    /^---/ { f(); next } { d=d $0 "\n" } $0==k { a=1 } $0==n { b=1 } END { f() }' <<<"$1"
}

out="$(t)"
# The migrate Job runs before the release resources: every ConfigMap it mounts must be a hook that comes earlier.
job="$(doc "$out" Job w-webkit-migrate-1)"; has "$job" 'name: w-webkit-config' "the migrate Job does not mount the hook ConfigMap"
hook="$(doc "$out" ConfigMap w-webkit-config)"; has "$hook" '"helm.sh/hook": pre-install,pre-upgrade' "the migrate Job's ConfigMap does not exist at hook time"
has "$hook" '"helm.sh/hook-weight": "-10"' "the migrate Job's ConfigMap must come before the Job"
# The app pods and the CronJob mount the normal one, which no upgrade deletes.
app="$(doc "$out" ConfigMap w-webkit-app-config)"; has "$app" 'webkit.yaml' "no app ConfigMap"
hasnt "$app" 'helm.sh/hook' "the app ConfigMap is a hook: an upgrade deletes it under running pods"
dep="$(doc "$out" Deployment w-webkit)"; cron="$(doc "$out" CronJob w-webkit-partitions)"
has "$dep" 'name: w-webkit-app-config' "the Deployment mounts another ConfigMap"
has "$cron" 'name: w-webkit-app-config' "the CronJob mounts another ConfigMap"
[ "$(sed -n '/webkit.yaml/,$p' <<<"$app")" = "$(sed -n '/webkit.yaml/,$p' <<<"$hook")" ] || die "the two ConfigMaps differ"
off="$(t --set migrate.enabled=false)"; hasnt "$off" 'name: w-webkit-config' "hook ConfigMap without a migrate Job"

# migrate.enabled can be switched on a running release: the ServiceAccount is adopted and never deleted as a left-over.
for v in "$out" "$off"; do
  sa="$(doc "$v" ServiceAccount w-webkit)"; has "$sa" 'meta.helm.sh/release-name: w' "the ServiceAccount cannot be adopted"
  has "$sa" '"helm.sh/resource-policy": keep' "the ServiceAccount can be deleted by an upgrade"
done

# Plugin DB passwords: never generated when the cluster cannot be read; no Secret when one is given or none is needed.
refused 'set pluginDB.existingSecret'
hasnt "$out" 'kind: Secret' "a Secret is rendered although pluginDB.existingSecret is set"
hasnt "$(helm template w "$c" --set 'pluginDB.ids=null')" 'kind: Secret' "a Secret without plugins"

# Shutdown: the delay reaches the app; the grace period holds the whole budget.
has "$dep" 'value: "5s"' "WEBKIT_SERVER_SHUTDOWN_DELAY missing"
has "$dep" 'terminationGracePeriodSeconds: 60' "grace period"
hasnt "$dep" 'preStop' "preStop.sleep needs Kubernetes 1.30; Chart.yaml allows 1.26"
refused 'terminationGracePeriodSeconds must be >=' --set pluginDB.existingSecret=p --set shutdownDelaySeconds=20

# Redis is a standard component: its URL reaches the app, its endpoint is open by default, the counters use it.
has "$dep" 'WEBKIT_REDIS_URL' "the app does not get WEBKIT_REDIS_URL"
has "$(doc "$out" NetworkPolicy w-webkit)" 'port: 6379' "no egress to Redis"
has "$app" 'rate_limit_store: redis' "the rate limit counters are not in Redis"

# A private Postgres CA (extraVolumes) reaches every pod that opens a database connection.
ca="$(t --set 'extraVolumes[0].name=db-ca' --set 'extraVolumes[0].secret.secretName=pg-ca' \
  --set 'extraVolumeMounts[0].name=db-ca' --set 'extraVolumeMounts[0].mountPath=/etc/webkit-db-ca')"
for w in "Deployment w-webkit" "Job w-webkit-migrate-1" "CronJob w-webkit-partitions"; do
  # shellcheck disable=SC2086
  d="$(doc "$ca" $w)"; has "$d" 'secretName: pg-ca' "$w has no extraVolumes"; has "$d" 'mountPath: /etc/webkit-db-ca' "$w has no extraVolumeMounts"
done

# app.deploy_env is an enum (B1): the app rejects unknown values, so the chart does too, before anything is rendered.
for v in production prod staging dev; do t --set "config.app.deploy_env=$v" >/dev/null || die "deploy_env=$v refused"; done
for v in Production prd uat ""; do refused 'deploy_env' --set pluginDB.existingSecret=p --set "config.app.deploy_env=$v"; done

# pprof only when the ops port stays inside the cluster behind the NetworkPolicy (PRF-01).
on=(--set pluginDB.existingSecret=p --set config.observability.pprof=true)
t "${on[@]}" >/dev/null || die "pprof with the default service and NetworkPolicy refused"
t --set networkPolicy.enabled=false >/dev/null || die "networkPolicy.enabled=false refused without pprof"
refused 'observability.pprof needs' "${on[@]}" --set networkPolicy.enabled=false
refused 'observability.pprof needs' "${on[@]}" --set service.type=LoadBalancer
refused 'observability.pprof needs' --set pluginDB.existingSecret=p --set service.type=NodePort \
  --set 'extraEnv[0].name=WEBKIT_OBSERVABILITY_PPROF' --set-string 'extraEnv[0].value=true'

# observability.tracing.{enabled,endpoint} reach the app as the keys it reads.
trc="$(doc "$(t --set config.observability.tracing.enabled=true --set config.observability.tracing.endpoint=http://otel:4318)" ConfigMap w-webkit-app-config)"
has "$trc" 'tracing: true' "observability.tracing.enabled does not reach the app"
has "$trc" 'otlp_endpoint: http://otel:4318' "observability.tracing.endpoint does not reach the app"
has "$app" 'tracing: false' "tracing is not off by default"
hasnt "$app" 'otlp_endpoint' "an empty tracing endpoint is written"

# Audit hash chain: not chosen leaves the key out of webkit.yaml (the app warns in production); a chosen value is written
# as before, in the app and in the migrate ConfigMap; NOTES says when the chain is off.
for d in "$app" "$hook"; do hasnt "$d" 'tamper_evidence' "an unchosen tamper_evidence is written"; done
for v in none hash_chain; do
  chosen="$(t --set "config.audit.tamper_evidence=$v")"
  for n in w-webkit-app-config w-webkit-config; do
    has "$(doc "$chosen" ConfigMap "$n")" "tamper_evidence: $v" "tamper_evidence=$v does not reach $n"
  done
done
hasnt "$(t --set config.audit.tamper_evidence=null)" 'tamper_evidence' "a null tamper_evidence is written"
refused 'tamper_evidence' --set pluginDB.existingSecret=p --set config.audit.tamper_evidence=object_lock
# `helm template` leaves NOTES out and `helm install --dry-run` needs a cluster: a copy of the chart renders them.
tmpc="$(mktemp -d)"; trap 'rm -rf "$tmpc"' EXIT
cp -R "$c/." "$tmpc/"; cp "$c/templates/NOTES.txt" "$tmpc/files/check-notes.tpl"
printf 'notes: |\n  {{- tpl (.Files.Get "files/check-notes.tpl") . | nindent 2 }}\n' >"$tmpc/templates/check-notes.yaml"
notes() { helm template w "$tmpc" -s templates/check-notes.yaml --set pluginDB.existingSecret=p "$@"; }
has "$(notes)" 'WARNING: the audit hash chain is NOT enabled' "NOTES is silent about an unchosen tamper_evidence"
has "$(notes --set config.audit.tamper_evidence=none)" 'NOT enabled (tamper_evidence is none)' "NOTES with none"
has "$(notes --set config.audit.tamper_evidence=hash_chain)" 'Audit hash chain: enabled.' "NOTES with hash_chain"
env=(--set 'extraEnv[0].name=WEBKIT_AUDIT_TAMPER_EVIDENCE')
has "$(notes "${env[@]}" --set 'extraEnv[0].value=hash_chain')" 'Audit hash chain: enabled.' "NOTES ignores extraEnv"
has "$(notes "${env[@]}" --set 'extraEnv[0].valueFrom.configMapKeyRef.name=x' --set 'extraEnv[0].valueFrom.configMapKeyRef.key=y')" \
  'cannot tell whether it is on' "NOTES with a referenced value"
# An empty value in extraEnv (no value, or "") is refused by the app: NOTES says so instead of "not enabled".
for extra in "" 'extraEnv[0].value='; do
  empty="$(notes "${env[@]}" ${extra:+--set "$extra"} --set config.audit.tamper_evidence=hash_chain)"
  has "$empty" 'the app refuses to start with it' "NOTES with an empty extraEnv value"
  hasnt "$empty" 'NOT enabled' "NOTES calls an empty extraEnv value not enabled"
  hasnt "$empty" 'Audit hash chain: enabled.' "NOTES calls an empty extraEnv value enabled"
done

# audit-verify: off by default; runs as the app (never the DDL Secret), under the app's NetworkPolicy.
hasnt "$out" 'audit-verify' "audit-verify is on by default"
ver="$(t --set auditVerify.enabled=true --set 'extraEnv[0].name=WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS' --set 'extraEnv[0].value=x')"
job="$(doc "$ver" CronJob w-webkit-audit-verify)"
has "$job" '- audit-verify' "the CronJob does not run audit-verify"
has "$job" 'schedule: "47 3 * * *"' "schedule"
has "$job" 'name: w-webkit-app-config' "audit-verify mounts another ConfigMap"
has "$job" 'name: webkit-secrets' "audit-verify does not read the app Secret"
for k in WEBKIT_KEYS_AUDIT_HMAC WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS WEBKIT_DB_URL; do has "$job" "name: $k" "audit-verify lacks $k"; done
hasnt "$job" 'webkit-migrate-secrets' "audit-verify reads the migrate Secret"
hasnt "$job" 'MIGRATE' "audit-verify gets a migrate setting"
# the NetworkPolicy of the release selects these labels, so the pod has the egress of the app
has "$job" 'app.kubernetes.io/name: webkit' "audit-verify is outside the NetworkPolicy"
has "$job" 'app.kubernetes.io/instance: w' "audit-verify is outside the NetworkPolicy"
hasnt "$job" 'component: web' "audit-verify pods would be Service endpoints"
# exit status 3 fails the Job at once, anything else is retried twice (podFailurePolicy needs restartPolicy Never)
has "$job" 'backoffLimit: 2' "audit-verify does not retry a transient failure"
has "$job" 'restartPolicy: Never' "podFailurePolicy needs restartPolicy Never"
has "$job" 'action: FailJob' "an invalid chain is retried"
has "$job" 'values: [3]' "FailJob is not on exit status 3"
flags="$(doc "$(t --set auditVerify.enabled=true --set-string 'auditVerify.args={audit-verify,--json,--first-seq,42,--accept-gap,7:9}')" CronJob w-webkit-audit-verify)"
for a in --first-seq '"42"' --accept-gap '7:9|"7:9"'; do grep -q -E -- "- ($a)\$" <<<"$flags" || { echo "check-chart: audit-verify args lack $a"; exit 1; }; done
long="$(t --set auditVerify.enabled=true --set fullnameOverride=a-very-long-release-name-that-goes-on-and-on-and-on)"
has "$long" 'name: a-very-long-release-name-that-goes-on-a-audit-verify' "CronJob name over 52 characters"
refused 'auditVerify' --set pluginDB.existingSecret=p --set auditVerify.enabld=true
rules="$(t --set metrics.prometheusRule.enabled=true)"; hasnt "$rules" 'WebkitAuditVerify' "alert without the CronJob"
hasnt "$rules" 'WebkitAuditChainInvalid' "alert without the CronJob"
has "$(notes --set config.audit.tamper_evidence=hash_chain)" 'nothing verifies the chain' "NOTES silent about the check"
has "$(notes --set auditVerify.enabled=true --set config.audit.tamper_evidence=hash_chain)" 'runs audit-verify' "NOTES with auditVerify"
has "$(notes --set auditVerify.enabled=true)" 'Set auditVerify.enabled=false' "NOTES do not say to disable the check with the chain off"
has "$(notes --set auditVerify.enabled=true)" 'the check fails on every run' "NOTES with auditVerify and no chain"

# /tmp follows the config.
tmp() { doc "$(t "$@")" Deployment w-webkit | sed -n 's/.*sizeLimit: //p'; }
eq() { [ "$1" = "$2" ] || die "/tmp is $1, want $2"; }
eq "$(tmp)" 192Mi                                                                       # 16 + 16 x 11
eq "$(tmp --set config.limits.upload_max_mb=50 --set tmp.concurrentUploads=4)" 220Mi      # 16 + 4 x 51
eq "$(tmp --set config.storage.backend=s3 --set config.storage.max_object_mb=50)" 568Mi   # 16 + 2 x 176 + 4 x 50
eq "$(tmp --set tmp.sizeLimit=1Gi)" 1Gi
# GOMEMLIMIT follows the memory limit (PRF-02).
mem() { doc "$(t "$@")" Deployment w-webkit | grep -A1 'name: GOMEMLIMIT' | sed -n 's/.*value: //p'; }
eqm() { [ "$1" = "$2" ] || die "GOMEMLIMIT is $1, want $2"; }
eqm "$(mem)" '"409MiB"' # 80% of 512Mi
eqm "$(mem --set resources.limits.memory=2Gi)" '"1638MiB"'
eqm "$(mem --set resources.limits.memory=1.5Gi)" '"1228MiB"'
eqm "$(mem --set resources.limits.memory=1G)" '"762MiB"'
eqm "$(mem --set resources.limits.memory=536870912)" '"409MiB"'
eqm "$(mem --set runtime.goMemLimit=300MiB)" '"300MiB"'
eqm "$(mem --set runtime.goMemLimit=off)" ''
eqm "$(mem --set resources.limits.memory=null)" ''
eqm "$(mem --set 'extraEnv[0].name=GOMEMLIMIT' --set-string 'extraEnv[0].value=1GiB')" '1GiB' # extraEnv wins
[ "$(t --set 'extraEnv[0].name=GOMEMLIMIT' --set 'extraEnv[0].value=1GiB' | grep -c 'name: GOMEMLIMIT')" = 1 ] || die "duplicate GOMEMLIMIT"
refused 'must be below resources.limits.memory' --set pluginDB.existingSecret=p --set runtime.goMemLimit=512MiB
refused 'goMemLimit' --set pluginDB.existingSecret=p --set runtime.goMemLimit=400Mi
refused 'cannot derive GOMEMLIMIT' --set pluginDB.existingSecret=p --set-string resources.limits.memory=1e9
echo ok

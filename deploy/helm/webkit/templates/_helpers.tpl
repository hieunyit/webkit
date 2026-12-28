{{- define "webkit.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "webkit.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "webkit.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "webkit.labels" -}}
helm.sh/chart: {{ include "webkit.chart" . }}
{{ include "webkit.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "webkit.selectorLabels" -}}
app.kubernetes.io/name: {{ include "webkit.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "webkit.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "webkit.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{- define "webkit.image" -}}
{{- $tag := default .Chart.AppVersion .Values.image.tag -}}
{{- if .Values.image.digest -}}
{{- printf "%s@%s" .Values.image.repository .Values.image.digest -}}
{{- else -}}
{{- printf "%s:%s" .Values.image.repository $tag -}}
{{- end -}}
{{- end -}}

{{/* A CronJob name may have at most 52 characters. */}}
{{- define "webkit.auditVerifyName" -}}
{{- printf "%s-audit-verify" (include "webkit.fullname" . | trunc 39 | trimSuffix "-") -}}
{{- end -}}

{{- define "webkit.webSelectorLabels" -}}
{{ include "webkit.selectorLabels" . }}
app.kubernetes.io/component: web
{{- end -}}

{{/* P2: Secret holding WEBKIT_PLUGIN_<ID>_DB_PASSWORD of every plugin. */}}
{{- define "webkit.pluginDbSecret" -}}
{{- default (printf "%s-plugin-db" (include "webkit.fullname" .)) .Values.pluginDB.existingSecret -}}
{{- end -}}

{{/*
PRF-02: a memory quantity as a number of bytes. Kubernetes suffixes (Ki, Mi, Gi, Ti, K/k, M, G, T) and Go's (KiB, MiB,
GiB, TiB, B); anything else (exponents, milli-units) returns "".
*/}}
{{- define "webkit.bytes" -}}
{{- if kindIs "string" . -}}
{{- if regexMatch "^[0-9]+(\\.[0-9]+)?((Ki|Mi|Gi|Ti)B?|[kKMGTB])?$" . -}}
{{- $units := dict "" 1 "B" 1 "k" 1000 "K" 1000 "M" 1000000 "G" 1000000000 "T" 1000000000000 "Ki" 1024 "Mi" 1048576 "Gi" 1073741824 "Ti" 1099511627776 -}}
{{- $unit := regexFind "[A-Za-z]+$" . | toString -}}
{{- if ne $unit "B" }}{{ $unit = trimSuffix "B" $unit }}{{ end -}}
{{- mulf (float64 (regexFind "^[0-9.]+" .)) (float64 (get $units $unit)) | int64 -}}
{{- end -}}
{{- else -}}
{{- . | int64 -}}
{{- end -}}
{{- end }}

{{/* PRF-02: value of GOMEMLIMIT for the app pods; empty = do not set it. */}}
{{- define "webkit.goMemLimit" -}}
{{- $set := (.Values.runtime | default dict).goMemLimit | default "" -}}
{{- $own := false -}}
{{- range .Values.extraEnv }}{{ if eq .name "GOMEMLIMIT" }}{{ $own = true }}{{ end }}{{ end -}}
{{- $limit := ((.Values.resources | default dict).limits | default dict).memory -}}
{{- if and (not $own) (ne $set "off") -}}
{{- $bytes := 0 -}}
{{- if $limit -}}
{{- $bytes = include "webkit.bytes" $limit | int64 -}}
{{- end -}}
{{- if $set -}}
{{- if and (gt $bytes 0) (ge (include "webkit.bytes" $set | int64) $bytes) -}}
{{- fail (printf "runtime.goMemLimit (%s) must be below resources.limits.memory (%v)" $set $limit) -}}
{{- end -}}
{{- $set -}}
{{- else if $limit -}}
{{- if lt $bytes 2097152 -}}
{{- fail (printf "cannot derive GOMEMLIMIT from resources.limits.memory %v: set runtime.goMemLimit (or \"off\")" $limit) -}}
{{- end -}}
{{- printf "%dMiB" (divf (mulf $bytes 0.8) 1048576 | floor | int64) -}}
{{- end -}}
{{- end -}}
{{- end }}

{{/* P2: env of the plugin DB passwords (app pods and the migrate Job). Indent with nindent. */}}
{{- define "webkit.pluginDbEnv" -}}
{{- $secret := include "webkit.pluginDbSecret" . -}}
{{- range .Values.pluginDB.ids }}
- name: WEBKIT_PLUGIN_{{ upper . }}_DB_PASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ $secret }}
      key: WEBKIT_PLUGIN_{{ upper . }}_DB_PASSWORD
{{- end }}
{{- end -}}

{{/* Grace period: the delay plus the app's own shutdown budget (go/webkit/app.go: requests 15s, workers 15s, bulk-read
flush 5s, DB pool 5s, trace exporter 5s = 45s). Shorter = SIGKILL in the middle of it. */}}
{{- define "webkit.terminationGracePeriodSeconds" -}}
{{- $min := add (int .Values.shutdownDelaySeconds) 45 -}}
{{- if lt (int .Values.terminationGracePeriodSeconds) (int $min) -}}
{{- fail (printf "terminationGracePeriodSeconds must be >= shutdownDelaySeconds + 45 = %d (the app's shutdown budget)" $min) -}}
{{- end -}}
{{- int .Values.terminationGracePeriodSeconds -}}
{{- end -}}

{{/* /tmp of the app pods (values: tmp). Spools: an upload with an Idempotency-Key is one file of upload_max_mb; with the
s3 backend every object being stored is one more: the upload itself, and what a running job writes (max_object_mb). */}}
{{- define "webkit.tmpSizeLimit" -}}
{{- if .Values.tmp.sizeLimit -}}
{{- .Values.tmp.sizeLimit -}}
{{- else -}}
{{- $l := .Values.config.limits | default dict -}}
{{- $st := .Values.config.storage | default dict -}}
{{- $upload := add (int ($l.upload_max_mb | default (max 10 (int ($l.import_max_mb | default 10))))) 1 -}}
{{- $mb := add 16 (mul (int .Values.tmp.concurrentUploads) $upload) -}}
{{- if eq ($st.backend | default "db") "s3" -}}
{{- $jobs := (.Values.config.jobs | default dict).concurrency | default 4 -}}
{{- $mb = add $mb (mul (int .Values.tmp.concurrentUploads) $upload) (mul (int $jobs) (int ($st.max_object_mb | default 100))) -}}
{{- end -}}
{{- printf "%dMi" $mb -}}
{{- end -}}
{{- end -}}

{{/*
PRF-01: profiles are served on the ops port, so the chart refuses to switch them on unless that port stays inside the
cluster (ClusterIP) behind the NetworkPolicy.
*/}}
{{- define "webkit.pprofGuard" -}}
{{- $on := eq (toString ((.Values.config.observability | default dict).pprof | default false)) "true" -}}
{{- range .Values.extraEnv }}{{ if and (eq .name "WEBKIT_OBSERVABILITY_PPROF") (ne (lower (toString .value)) "false") }}{{ $on = true }}{{ end }}{{ end -}}
{{- if and $on (or (ne .Values.service.type "ClusterIP") (not .Values.networkPolicy.enabled)) -}}
{{- fail "observability.pprof needs service.type=ClusterIP and networkPolicy.enabled=true: otherwise the profiles on the ops port are reachable from outside the intended scrapers" -}}
{{- end -}}
{{- end }}

{{/*
webkit.yaml of the pods: .Values.config, except that observability.tracing.{enabled,endpoint} are written as the keys the
app reads, observability.tracing (bool) and observability.otlp_endpoint. An empty audit.tamper_evidence is left out, so
that the app can tell "not chosen" (it warns in production) from an explicit none.
*/}}
{{- define "webkit.appConfig" -}}
{{- $c := deepCopy .Values.config -}}
{{- $o := $c.observability | default dict -}}
{{- if kindIs "map" $o.tracing -}}
{{- $t := $o.tracing -}}
{{- $_ := set $o "tracing" (eq (toString ($t.enabled | default false)) "true") -}}
{{- with $t.endpoint -}}
{{- $_ := set $o "otlp_endpoint" . -}}
{{- end -}}
{{- end -}}
{{- $a := $c.audit | default dict -}}
{{- if not $a.tamper_evidence -}}
{{- $_ := unset $a "tamper_evidence" -}}
{{- end -}}
{{- toYaml $c -}}
{{- end -}}

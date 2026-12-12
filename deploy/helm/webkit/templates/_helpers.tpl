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

{{- define "webkit.webSelectorLabels" -}}
{{ include "webkit.selectorLabels" . }}
app.kubernetes.io/component: web
{{- end -}}

{{/* P2: Secret holding WEBKIT_PLUGIN_<ID>_DB_PASSWORD of every plugin. */}}
{{- define "webkit.pluginDbSecret" -}}
{{- default (printf "%s-plugin-db" (include "webkit.fullname" .)) .Values.pluginDB.existingSecret -}}
{{- end -}}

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

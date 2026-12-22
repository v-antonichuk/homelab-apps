{{/* Effective values: library defaults deep-merged with the app's values. */}}
{{- define "common.values" -}}
{{- $defaults := fromYaml (include "common.defaults" .) -}}
{{- toYaml (mergeOverwrite $defaults (deepCopy .Values)) -}}
{{- end -}}

{{- define "common.name" -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "common.selectorLabels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "common.labels" -}}
{{ include "common.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end -}}

{{/* Ingress host: explicit host, else <release>.<global.domain>. */}}
{{- define "common.host" -}}
{{- $v := .v -}}
{{- if $v.ingress.host -}}
{{- $v.ingress.host -}}
{{- else if $v.global.domain -}}
{{- printf "%s.%s" .ctx.Release.Name $v.global.domain -}}
{{- else -}}
{{- fail "set ingress.host or global.domain when ingress.enabled=true" -}}
{{- end -}}
{{- end -}}

{{/* Persistence entry merged with its defaults. Args: dict v, name, ctx */}}
{{- define "common.volume" -}}
{{- $d := fromYaml (include "common.persistenceDefaults" .ctx) -}}
{{- toYaml (mergeOverwrite $d (deepCopy (get .v.persistence .name))) -}}
{{- end -}}

{{- define "common.claimName" -}}
{{- if eq .vol.type "existingClaim" -}}
{{- required (printf "persistence.%s.existingClaim is required" .name) .vol.existingClaim -}}
{{- else -}}
{{- printf "%s-%s" (include "common.name" .ctx) .name -}}
{{- end -}}
{{- end -}}

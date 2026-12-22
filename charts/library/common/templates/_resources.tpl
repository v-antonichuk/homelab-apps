{{- define "common.service" -}}
{{- $v := fromYaml (include "common.values" .) -}}
{{- if $v.service.ports }}
apiVersion: v1
kind: Service
metadata:
  name: {{ include "common.name" . }}
  labels: {{- include "common.labels" . | nindent 4 }}
  {{- with $v.service.annotations }}
  annotations: {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  type: {{ $v.service.type }}
  selector: {{- include "common.selectorLabels" . | nindent 4 }}
  ports:
    {{- range $name, $p := $v.service.ports }}
    - name: {{ $name }}
      port: {{ $p.port }}
      targetPort: {{ $name }}
      protocol: {{ $p.protocol | default "TCP" }}
    {{- end }}
{{- end }}
{{- end -}}

{{- define "common.ingress" -}}
{{- $v := fromYaml (include "common.values" .) -}}
{{- if $v.ingress.enabled }}
{{- $host := include "common.host" (dict "v" $v "ctx" .) }}
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: {{ include "common.name" . }}
  labels: {{- include "common.labels" . | nindent 4 }}
  {{- with $v.ingress.annotations }}
  annotations: {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  {{- with $v.ingress.className }}
  ingressClassName: {{ . }}
  {{- end }}
  # No secretName: the ingress controller's default (wildcard) cert is used.
  tls:
    - hosts: [{{ $host | quote }}]
  rules:
    - host: {{ $host | quote }}
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: {{ include "common.name" . }}
                port:
                  name: {{ $v.ingress.port }}
{{- end }}
{{- end -}}

{{- define "common.pvcs" -}}
{{- $v := fromYaml (include "common.values" .) -}}
{{- $ctx := . -}}
{{- range $name, $_ := $v.persistence }}
{{- $vol := fromYaml (include "common.volume" (dict "v" $v "name" $name "ctx" $ctx)) }}
{{- if and $vol.enabled (eq $vol.type "pvc") }}
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: {{ include "common.claimName" (dict "vol" $vol "name" $name "ctx" $ctx) }}
  labels: {{- include "common.labels" $ctx | nindent 4 }}
  {{- if $vol.retain }}
  annotations:
    helm.sh/resource-policy: keep
  {{- end }}
spec:
  accessModes: [{{ $vol.accessMode }}]
  {{- with ($vol.storageClass | default $v.global.storageClass) }}
  storageClassName: {{ . }}
  {{- end }}
  resources:
    requests:
      storage: {{ $vol.size }}
{{- end }}
{{- end }}
{{- end -}}

{{/* Entry point for app charts: {{ include "common.all" . }} */}}
{{- define "common.all" -}}
{{ include "common.pvcs" . }}
---
{{ include "common.deployment" . }}
---
{{ include "common.service" . }}
---
{{ include "common.ingress" . }}
{{- end -}}

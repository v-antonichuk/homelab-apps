{{- define "common.deployment" -}}
{{- $v := fromYaml (include "common.values" .) -}}
{{- $ctx := . -}}
{{- /* Empty volumes/volumeMounts are omitted: an empty key in a server-side apply means "remove the field". */ -}}
{{- $hasVolumes := false -}}
{{- range $name, $_ := $v.persistence -}}
{{- if (fromYaml (include "common.volume" (dict "v" $v "name" $name "ctx" $ctx))).enabled -}}
{{- $hasVolumes = true -}}
{{- end -}}
{{- end -}}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "common.name" . }}
  labels: {{- include "common.labels" . | nindent 4 }}
spec:
  replicas: 1
  # Single-writer apps (SQLite, RWO volumes): stop the old pod first.
  strategy:
    type: Recreate
  selector:
    matchLabels: {{- include "common.selectorLabels" . | nindent 6 }}
  template:
    metadata:
      labels: {{- include "common.selectorLabels" . | nindent 8 }}
      annotations:
        checksum/values: {{ toYaml .Values | sha256sum | trunc 16 | quote }}
    spec:
      enableServiceLinks: false
      {{- with $v.podSecurityContext }}
      securityContext: {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $v.nodeSelector }}
      nodeSelector: {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $v.tolerations }}
      tolerations: {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $v.initContainers }}
      initContainers: {{- tpl (toYaml .) $ctx | nindent 8 }}
      {{- end }}
      containers:
        - name: {{ .Chart.Name }}
          image: {{ printf "%s:%s" (required "image.repository is required" $v.image.repository) (required "image.tag is required" (toString $v.image.tag)) }}
          imagePullPolicy: {{ $v.image.pullPolicy }}
          {{- with $v.command }}
          command: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with $v.args }}
          args: {{- toYaml . | nindent 12 }}
          {{- end }}
          env:
            - name: TZ
              value: {{ $v.global.timezone | quote }}
            {{- if $v.linuxserver }}
            - name: PUID
              value: {{ $v.global.puid | quote }}
            - name: PGID
              value: {{ $v.global.pgid | quote }}
            {{- end }}
            {{- range $k, $val := $v.env }}
            - name: {{ $k }}
              value: {{ tpl (toString $val) $ctx | quote }}
            {{- end }}
          {{- with $v.service.ports }}
          ports:
            {{- range $name, $p := . }}
            - name: {{ $name }}
              containerPort: {{ $p.targetPort | default $p.port }}
              protocol: {{ $p.protocol | default "TCP" }}
            {{- end }}
          {{- end }}
          {{- if $v.probes.enabled }}
          {{- $probe := include "common.probe" $v.probes }}
          startupProbe:
            {{- $probe | nindent 12 }}
            periodSeconds: 5
            failureThreshold: {{ $v.probes.startupFailureThreshold }}
          readinessProbe:
            {{- $probe | nindent 12 }}
            periodSeconds: {{ $v.probes.periodSeconds }}
            failureThreshold: 3
          livenessProbe:
            {{- $probe | nindent 12 }}
            periodSeconds: {{ $v.probes.periodSeconds }}
            failureThreshold: {{ $v.probes.failureThreshold }}
          {{- end }}
          {{- with $v.securityContext }}
          securityContext: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with $v.resources }}
          resources: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- if $hasVolumes }}
          volumeMounts:
            {{- range $name, $_ := $v.persistence }}
            {{- $vol := fromYaml (include "common.volume" (dict "v" $v "name" $name "ctx" $ctx)) }}
            {{- if $vol.enabled }}
            - name: {{ $name }}
              mountPath: {{ required (printf "persistence.%s.mountPath is required" $name) $vol.mountPath }}
              {{- with $vol.subPath }}
              subPath: {{ . }}
              {{- end }}
              readOnly: {{ $vol.readOnly }}
            {{- end }}
            {{- end }}
          {{- end }}
      {{- if $hasVolumes }}
      volumes:
        {{- range $name, $_ := $v.persistence }}
        {{- $vol := fromYaml (include "common.volume" (dict "v" $v "name" $name "ctx" $ctx)) }}
        {{- if $vol.enabled }}
        - name: {{ $name }}
          {{- if or (eq $vol.type "pvc") (eq $vol.type "existingClaim") }}
          persistentVolumeClaim:
            claimName: {{ include "common.claimName" (dict "vol" $vol "name" $name "ctx" $ctx) }}
          {{- else if eq $vol.type "hostPath" }}
          hostPath:
            path: {{ required (printf "persistence.%s.hostPath is required" $name) $vol.hostPath }}
            type: {{ $vol.hostPathType }}
          {{- else if eq $vol.type "emptyDir" }}
          emptyDir: {}
          {{- else }}
          {{- fail (printf "persistence.%s.type %q is not supported" $name $vol.type) }}
          {{- end }}
        {{- end }}
        {{- end }}
      {{- end }}
{{- end -}}

{{- define "common.probe" -}}
{{- if eq .type "http" -}}
httpGet:
  path: {{ .path }}
  port: {{ .port }}
{{- else -}}
tcpSocket:
  port: {{ .port }}
{{- end }}
timeoutSeconds: {{ .timeoutSeconds }}
{{- end -}}

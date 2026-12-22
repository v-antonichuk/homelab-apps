{{/*
Library defaults. App charts override any of these in their values.yaml;
"common.values" deep-merges app values over this document.
*/}}
{{- define "common.defaults" -}}
global:
  # <release>.<domain> becomes the ingress host when ingress.host is empty.
  domain: ""
  timezone: Etc/UTC
  puid: 1000
  pgid: 1000
  storageClass: ""
image:
  repository: ""
  tag: ""
  pullPolicy: IfNotPresent
# Inject PUID/PGID/TZ (LinuxServer.io convention). Otherwise only TZ.
linuxserver: false
env: {}
# Replaces the image ENTRYPOINT; args replaces CMD.
command: []
args: []
service:
  type: ClusterIP
  annotations: {}
  # name -> {port, targetPort, protocol}; the first ingress uses ingress.port.
  ports: {}
ingress:
  enabled: false
  className: ""
  host: ""
  port: http
  annotations: {}
# name -> volume. type: pvc | existingClaim | hostPath | emptyDir
persistence: {}
probes:
  enabled: true
  # tcp | http
  type: tcp
  port: http
  path: /
  initialDelaySeconds: 10
  periodSeconds: 15
  timeoutSeconds: 5
  failureThreshold: 6
  # Covers slow first start (DB migrations) before liveness kicks in.
  startupFailureThreshold: 60
resources: {}
# Hardening defaults; apps add to these (deep merge).
podSecurityContext:
  seccompProfile:
    type: RuntimeDefault
securityContext:
  allowPrivilegeEscalation: false
initContainers: []
nodeSelector: {}
tolerations: []
{{- end -}}

{{/* Defaults for one entry under persistence. */}}
{{- define "common.persistenceDefaults" -}}
enabled: true
type: pvc
mountPath: ""
subPath: ""
readOnly: false
size: 1Gi
storageClass: ""
accessMode: ReadWriteOnce
existingClaim: ""
hostPath: ""
hostPathType: DirectoryOrCreate
# Keep the PVC (app settings) when the release is uninstalled.
retain: true
{{- end -}}

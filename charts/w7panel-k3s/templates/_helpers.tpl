{{- define "w7panel-k3s.name" -}}
{{- default (printf "%s-k3s" .Release.Name) .Values.fullnameOverride | trunc 50 | trimSuffix "-" -}}
{{- end -}}
{{- define "w7panel-k3s.selector" -}}
app.kubernetes.io/name: {{ default .Chart.Name .Values.selectorNameOverride | quote }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
{{- define "w7panel-k3s.labels" -}}
{{ include "w7panel-k3s.selector" . }}
w7.cc/group-name: {{ .Release.Name | quote }}
w7panel.com/group-name: {{ .Release.Name | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | quote }}
{{- end -}}
{{- define "w7panel-k3s.claim" -}}
{{- default (include "w7panel-k3s.name" .) .Values.persistence.existingClaim -}}
{{- end -}}
{{- define "w7panel-k3s.token" -}}
{{- default (printf "%s-token" (include "w7panel-k3s.name" .)) .Values.token.existingSecret -}}
{{- end -}}

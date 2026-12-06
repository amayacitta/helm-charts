{{- define "docusaurus.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- define "docusaurus.fullname" -}}
{{- if .Values.fullnameOverride }}{{ .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}{{ $n := default .Chart.Name .Values.nameOverride }}
{{- if contains $n .Release.Name }}{{ .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}{{ printf "%s-%s" .Release.Name $n | trunc 63 | trimSuffix "-" }}{{ end }}
{{- end }}
{{- end }}
{{- define "docusaurus.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "docusaurus.selectorLabels" . }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- with .Values.global.labels }}
{{ toYaml . }}
{{- end }}
{{- end }}
{{- define "docusaurus.selectorLabels" -}}
app.kubernetes.io/name: {{ include "docusaurus.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}
{{- define "docusaurus.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}{{ default (include "docusaurus.fullname" .) .Values.serviceAccount.name }}
{{- else }}{{ default "default" .Values.serviceAccount.name }}{{ end }}
{{- end }}
{{- define "docusaurus.image" -}}
{{- if .Values.build.enabled -}}
{{ printf "image-registry.openshift-image-registry.svc:5000/%s/%s:latest" .Release.Namespace (include "docusaurus.fullname" .) }}
{{- else -}}
{{ printf "%s:%s" .Values.image.repository .Values.image.tag }}
{{- end -}}
{{- end }}
{{- /* usage: include "docusaurus.annotations" (list . .Values.x.annotations "waveKey") ; global annotations merged under local ones */ -}}
{{- define "docusaurus.annotations" -}}
{{- $ctx := index . 0 -}}
{{- $local := default (dict) (index . 1) -}}
{{- $m := merge (deepCopy $local) (deepCopy (default (dict) $ctx.Values.global.annotations)) -}}
{{- if and $ctx.Values.argocd.enabled (gt (len .) 2) -}}
{{- $_ := set $m "argocd.argoproj.io/sync-wave" (toString (index $ctx.Values.argocd.syncWaves (index . 2))) -}}
{{- end -}}
{{- if $m }}{{ toYaml $m }}{{ end -}}
{{- end }}

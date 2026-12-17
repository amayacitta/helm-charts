{{- define "mcp-go.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- define "mcp-go.fullname" -}}
{{- if .Values.fullnameOverride }}{{ .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}{{ $n := default .Chart.Name .Values.nameOverride }}
{{- if contains $n .Release.Name }}{{ .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}{{ printf "%s-%s" .Release.Name $n | trunc 63 | trimSuffix "-" }}{{ end }}
{{- end }}
{{- end }}
{{- define "mcp-go.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "mcp-go.selectorLabels" . }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- with .Values.global.labels }}
{{ toYaml . }}
{{- end }}
{{- end }}
{{- define "mcp-go.selectorLabels" -}}
app.kubernetes.io/name: {{ include "mcp-go.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}
{{- define "mcp-go.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}{{ default (include "mcp-go.fullname" .) .Values.serviceAccount.name }}
{{- else }}{{ default "default" .Values.serviceAccount.name }}{{ end }}
{{- end }}
{{- define "mcp-go.image" -}}
{{ printf "%s:%s" .Values.image.repository .Values.image.tag }}
{{- end }}
{{- /* usage: include "mcp-go.annotations" (list . .Values.x.annotations "waveKey") ; global annotations merged under local ones */ -}}
{{- define "mcp-go.annotations" -}}
{{- $ctx := index . 0 -}}
{{- $local := default (dict) (index . 1) -}}
{{- $m := merge (deepCopy $local) (deepCopy (default (dict) $ctx.Values.global.annotations)) -}}
{{- if and $ctx.Values.argocd.enabled (gt (len .) 2) -}}
{{- $_ := set $m "argocd.argoproj.io/sync-wave" (toString (index $ctx.Values.argocd.syncWaves (index . 2))) -}}
{{- end -}}
{{- if $m }}{{ toYaml $m }}{{ end -}}
{{- end }}
{{- define "mcp-go.authSecretName" -}}
{{- default (include "mcp-go.fullname" .) .Values.auth.existingSecret }}
{{- end }}
{{- define "mcp-go.gitSecretName" -}}
{{- default (printf "%s-git" (include "mcp-go.fullname" .)) .Values.git.existingSecret }}
{{- end }}

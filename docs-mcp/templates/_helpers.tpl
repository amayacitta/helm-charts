{{- define "docs-mcp.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- define "docs-mcp.fullname" -}}
{{- if .Values.fullnameOverride }}{{ .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}{{ $n := default .Chart.Name .Values.nameOverride }}
{{- if contains $n .Release.Name }}{{ .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}{{ printf "%s-%s" .Release.Name $n | trunc 63 | trimSuffix "-" }}{{ end }}
{{- end }}
{{- end }}
{{- define "docs-mcp.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "docs-mcp.selectorLabels" . }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- with .Values.global.labels }}
{{ toYaml . }}
{{- end }}
{{- end }}
{{- define "docs-mcp.selectorLabels" -}}
app.kubernetes.io/name: {{ include "docs-mcp.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}
{{- define "docs-mcp.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}{{ default (include "docs-mcp.fullname" .) .Values.serviceAccount.name }}
{{- else }}{{ default "default" .Values.serviceAccount.name }}{{ end }}
{{- end }}
{{- define "docs-mcp.image" -}}
{{ printf "%s:%s" .Values.image.repository .Values.image.tag }}
{{- end }}
{{- /* usage: include "docs-mcp.annotations" (list . .Values.x.annotations "waveKey") ; global annotations merged under local ones */ -}}
{{- define "docs-mcp.annotations" -}}
{{- $ctx := index . 0 -}}
{{- $local := default (dict) (index . 1) -}}
{{- $m := merge (deepCopy $local) (deepCopy (default (dict) $ctx.Values.global.annotations)) -}}
{{- if and $ctx.Values.argocd.enabled (gt (len .) 2) -}}
{{- $_ := set $m "argocd.argoproj.io/sync-wave" (toString (index $ctx.Values.argocd.syncWaves (index . 2))) -}}
{{- end -}}
{{- if $m }}{{ toYaml $m }}{{ end -}}
{{- end }}
{{- define "docs-mcp.authSecretName" -}}
{{- default (include "docs-mcp.fullname" .) .Values.auth.existingSecret }}
{{- end }}
{{- define "docs-mcp.gitSecretName" -}}
{{- default (printf "%s-git" (include "docs-mcp.fullname" .)) .Values.git.existingSecret }}
{{- end }}
{{- define "docs-mcp.certSecretName" -}}
{{- default (printf "%s-tls" (include "docs-mcp.fullname" .)) .Values.certManager.secretName }}
{{- end }}
{{- define "docs-mcp.certIssuerName" -}}
{{- if .Values.certManager.issuer.create }}{{ default (printf "%s-issuer" (include "docs-mcp.fullname" .)) .Values.certManager.issuerRef.name }}
{{- else }}{{ required "certManager.issuerRef.name is required when certManager.issuer.create is false" .Values.certManager.issuerRef.name }}{{ end }}
{{- end }}
{{- /* true (non-empty) when cert-manager is enabled and the route host is not an OpenShift-owned *.apps.* domain */ -}}
{{- define "docs-mcp.certEnabled" -}}
{{- if and .Values.certManager.enabled (not (regexMatch "^[^.]+\\.apps\\..+" (default "" .Values.route.host))) }}true{{ end -}}
{{- end }}

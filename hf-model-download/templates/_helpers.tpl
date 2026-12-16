{{/*
Selector labels (stable name and instance only)
*/}}
{{- define "chart.selectorLabels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Metadata labels: standard + user supplied (never used in selectors)
*/}}
{{- define "chart.metadataLabels" -}}
app.kubernetes.io/version: {{ .Values.image.tag | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "chart.selectorLabels" . }}
{{- with .Values.labels }}
{{ toYaml (omit . "app.kubernetes.io/name" "app.kubernetes.io/instance") }}
{{- end }}
{{- end }}

{{- define "chart.serviceAccountName" -}}
{{-   if .Values.serviceAccount.create }}
{{-     default .Release.Name .Values.serviceAccount.name }}
{{-   else }}
{{-     default "default" .Values.serviceAccount.name }}
{{-   end }}
{{- end }}

{{- define "chart.pvcName" -}}
{{- default (printf "%s-storage-claim" .Release.Name) .Values.persistence.existingClaim -}}
{{- end }}

{{/*
Downloader environment: all inputs are passed as env vars to image/download.sh
*/}}
{{/*
Model directory relative to /data; defaults to model.id.
*/}}
{{- define "chart.localDir" -}}
{{- trimPrefix "/" (default .Values.model.id .Values.model.localDir) -}}
{{- end }}

{{- define "chart.env" -}}
- name: MODEL_ID
  value: {{ required "Value 'model.id' must be defined !" .Values.model.id | quote }}
- name: REPO_TYPE
  value: {{ .Values.model.repoType | quote }}
{{- with .Values.model.revision }}
- name: REVISION
  value: {{ . | quote }}
{{- end }}
{{- with .Values.model.include }}
- name: INCLUDE
  value: {{ join "," . | quote }}
{{- end }}
{{- with .Values.model.exclude }}
- name: EXCLUDE
  value: {{ join "," . | quote }}
{{- end }}
- name: LOCAL_DIR
  value: {{ printf "/data/%s" (include "chart.localDir" .) | quote }}
- name: HF_XET_HIGH_PERFORMANCE
  value: {{ ternary "1" "0" .Values.model.fastTransfer | quote }}
- name: HOME
  value: /data/.cache
- name: HF_HOME
  value: /data
- name: XDG_CACHE_HOME
  value: /data/.cache
{{- if .Values.huggingface.enabled }}
- name: HF_TOKEN
  valueFrom:
    secretKeyRef:
      name: {{ .Values.huggingface.secretName | quote }}
      key: {{ .Values.huggingface.secretKey | quote }}
{{- end }}
{{- if .Values.s3.enabled }}
{{- $secret := required "Value 's3.secretName' must be defined !" .Values.s3.secretName }}
- name: S3_ENDPOINT_URL
  value: {{ required "Value 's3.endpointUrl' must be defined !" .Values.s3.endpointUrl | quote }}
- name: S3_BUCKET_NAME
  value: {{ required "Value 's3.bucketName' must be defined !" .Values.s3.bucketName | quote }}
{{- range $var, $key := dict "AWS_ACCESS_KEY_ID" "S3_ACCESS_KEY" "AWS_SECRET_ACCESS_KEY" "S3_SECRET_KEY" }}
- name: {{ $var }}
  valueFrom:
    secretKeyRef:
      name: {{ $secret | quote }}
      key: {{ $key }}
{{- end }}
- name: S3_PATH
  value: {{ .Values.s3.path | quote }}
- name: S3_DELETE
  value: {{ .Values.s3.delete | toString | quote }}
- name: S3_APPEND_MODEL_ID
  value: {{ .Values.s3.appendModelId | toString | quote }}
- name: AWS_EC2_METADATA_DISABLED
  value: {{ .Values.s3.disableEc2Metadata | toString | quote }}
- name: AWS_REQUEST_CHECKSUM_CALCULATION
  value: {{ .Values.s3.requestChecksumCalculation | quote }}
- name: AWS_RESPONSE_CHECKSUM_VALIDATION
  value: {{ .Values.s3.responseChecksumValidation | quote }}
{{- if include "chart.s3CaEnabled" . }}
- name: AWS_CA_BUNDLE
  value: {{ printf "/etc/s3-ca/%s" (.Values.s3.tls.caBundle.key | default "ca.crt") | quote }}
{{- end }}
{{- if .Values.s3.tls.insecureSkipVerify }}
- name: S3_CLI_ARGS
  value: "--no-verify-ssl"
{{- end }}
{{- end }}
{{- with .Values.model.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end }}

{{/*
S3 custom CA helpers. Source precedence: existingSecret, existingConfigMap, inline cert.
*/}}
{{- define "chart.s3CaEnabled" -}}
{{- $ca := .Values.s3.tls.caBundle | default dict -}}
{{- if and .Values.s3.enabled (or $ca.cert $ca.existingConfigMap $ca.existingSecret) -}}true{{- end -}}
{{- end }}

{{- define "chart.s3CaConfigMapName" -}}
{{- printf "%s-s3-ca" .Release.Name -}}
{{- end }}

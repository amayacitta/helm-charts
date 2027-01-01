{{/*
Define ports for the pods
*/}}
{{- define "chart.container-port" -}}
{{-  default "8000" .Values.containerPort }}
{{- end }}

{{/*
Define service name
*/}}
{{- define "chart.service-name" -}}
{{-  if .Values.serviceName }}
{{-    .Values.serviceName | lower | trim }}
{{-  else }}
{{-    printf "%s-service" .Release.Name }}
{{-  end }}
{{- end }}

{{/*
Define service port
*/}}
{{- define "chart.service-port" -}}
{{-  if .Values.servicePort }}
{{-    .Values.servicePort }}
{{-  else }}
{{-    include "chart.container-port" . }}
{{-  end }}
{{- end }}

{{/*
Define service port name
*/}}
{{- define "chart.service-port-name" -}}
service-port
{{- end }}

{{/*
Define container port name
*/}}
{{- define "chart.container-port-name" -}}
container-port
{{- end }}

{{/*
Define deployment strategy. Defaults to Recreate for GPU or ReadWriteOnce-backed pods, since a
surged pod could not get the GPUs or mount the volume while the old pod is still running.
*/}}
{{- define "chart.strategy" -}}
strategy:
{{-   if .Values.deploymentStrategy }}
{{      toYaml .Values.deploymentStrategy | indent 2 }}
{{-   else if or (include "chart.gpuEnabled" .) (and .Values.persistence.enabled (has "ReadWriteOnce" .Values.persistence.accessModes)) }}
  type: Recreate
{{-   else }}
  type: RollingUpdate
  rollingUpdate:
    maxSurge: 100%
    maxUnavailable: 0
{{-   end }}
{{- end }}

{{/*
Define additional ports
*/}}
{{- define "chart.extraPorts" }}
{{-   with .Values.extraPorts }}
{{      toYaml . }}
{{-   end }}
{{- end }}

{{/*
Define chart external ConfigMaps and Secrets
*/}}
{{- define "chart.externalConfigs" -}}
{{-   with .Values.externalConfigs -}}
{{      toYaml . }}
{{-   end }}
{{- end }}


{{/*
Define probes
*/}}
{{- define "chart.probes" -}}
{{- $port := include "chart.container-port" . | int }}
{{- range $name := list "startupProbe" "readinessProbe" "livenessProbe" }}
{{-   with (index $.Values $name) }}
{{-     $probe := deepCopy . }}
{{-     if and (hasKey $probe "httpGet") (not (dig "httpGet" "port" "" $probe)) }}
{{-       $_ := set $probe.httpGet "port" $port }}
{{-     end }}
{{ $name }}:
{{ toYaml $probe | indent 2 }}
{{-   end }}
{{- end }}
{{- end }}

{{/*
Define whether GPU resources, runtime class and node affinity are applied
*/}}
{{- define "chart.gpuEnabled" -}}
{{- $res := .Values.resources | default dict -}}
{{- $req := $res.requests | default dict -}}
{{- $lim := $res.limits | default dict -}}
{{- if and .Values.enableGPU (gt (int (index $req "nvidia.com/gpu")) 0) (gt (int (index $lim "nvidia.com/gpu")) 0) -}}true{{- end -}}
{{- end }}

{{/*
Define resources
*/}}
{{- define "chart.resources" -}}
{{- $res := .Values.resources | default dict -}}
{{- $req := $res.requests | default dict -}}
{{- $lim := $res.limits | default dict -}}
{{- $gpu := include "chart.gpuEnabled" . -}}
requests:
  memory: {{ required "Value 'resources.requests.memory' must be defined !" (index $req "memory") | quote }}
  cpu: {{ required "Value 'resources.requests.cpu' must be defined !" (index $req "cpu") | quote }}
  {{- if $gpu }}
  nvidia.com/gpu: {{ index $req "nvidia.com/gpu" | quote }}
  {{- end }}
limits:
  memory: {{ required "Value 'resources.limits.memory' must be defined !" (index $lim "memory") | quote }}
  cpu: {{ required "Value 'resources.limits.cpu' must be defined !" (index $lim "cpu") | quote }}
  {{- if $gpu }}
  nvidia.com/gpu: {{ index $lim "nvidia.com/gpu" | quote }}
  {{- end }}
{{- end }}


{{/*
Define User used for the main container
*/}}
{{- define "chart.user" -}}
{{-   with .Values.image.runAsUser -}}
runAsUser: {{ . }}
{{-   end }}
{{- end }}


{{- define "chart.extraInitEnv" -}}
{{- $secret := required "Value 'extraInit.modelDownload.secretName' must be defined !" .Values.extraInit.modelDownload.secretName }}
- name: S3_ENDPOINT_URL
  value: {{ required "Value 'extraInit.modelDownload.endpointUrl' must be defined !" .Values.extraInit.modelDownload.endpointUrl | quote }}
- name: S3_BUCKET_NAME
  value: {{ required "Value 'extraInit.modelDownload.bucketName' must be defined !" .Values.extraInit.modelDownload.bucketName | quote }}
- name: AWS_ACCESS_KEY_ID
  valueFrom:
    secretKeyRef:
      name: {{ $secret | quote }}
      key: S3_ACCESS_KEY
- name: AWS_SECRET_ACCESS_KEY
  valueFrom:
    secretKeyRef:
      name: {{ $secret | quote }}
      key: S3_SECRET_KEY
- name: S3_PATH
  value: {{ include "chart.s3ModelPath" . | quote }}
- name: MODEL_DIR
  value: {{ printf "/data/%s" (include "chart.modelId" .) | quote }}
{{- if hasKey .Values.extraInit "awsEc2MetadataDisabled" }}
- name: AWS_EC2_METADATA_DISABLED
  value: {{ .Values.extraInit.awsEc2MetadataDisabled | toString | quote }}
{{- end }}
{{- end }}

{{/*
S3 TLS helpers: custom CA bundle (AWS_CA_BUNDLE) and/or skipping certificate verification.
Source precedence for the CA: existingSecret, existingConfigMap, inline cert (chart-created ConfigMap).
*/}}
{{- define "chart.s3CaEnabled" -}}
{{- $tls := .Values.extraInit.modelDownload.tls | default dict -}}
{{- $ca := $tls.caBundle | default dict -}}
{{- if or $ca.cert $ca.existingConfigMap $ca.existingSecret -}}true{{- end -}}
{{- end }}

{{- define "chart.s3CaConfigMapName" -}}
{{- printf "%s-s3-ca" .Release.Name -}}
{{- end }}

{{- define "chart.s3TlsEnv" -}}
{{- $tls := .Values.extraInit.modelDownload.tls | default dict }}
{{- $ca := $tls.caBundle | default dict }}
{{- if include "chart.s3CaEnabled" . }}
- name: AWS_CA_BUNDLE
  value: {{ printf "/etc/s3-ca/%s" ($ca.key | default "ca.crt") | quote }}
{{- end }}
{{- if $tls.insecureSkipVerify }}
- name: S3_CLI_ARGS
  value: "--no-verify-ssl"
{{- end }}
{{- end }}

{{- define "chart.s3TlsVolumeMount" -}}
{{- if include "chart.s3CaEnabled" . }}
- name: s3-ca
  mountPath: /etc/s3-ca
  readOnly: true
{{- end }}
{{- end }}

{{- define "chart.s3TlsVolume" -}}
{{- $tls := .Values.extraInit.modelDownload.tls | default dict }}
{{- $ca := $tls.caBundle | default dict }}
{{- if include "chart.s3CaEnabled" . }}
- name: s3-ca
{{- if $ca.existingSecret }}
  secret:
    secretName: {{ $ca.existingSecret | quote }}
{{- else if $ca.existingConfigMap }}
  configMap:
    name: {{ $ca.existingConfigMap | quote }}
{{- else }}
  configMap:
    name: {{ include "chart.s3CaConfigMapName" . | quote }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Define HF_TOKEN env var from the shared Hugging Face token Secret (when huggingface.enabled)
*/}}
{{- define "chart.hfTokenEnv" -}}
{{- if .Values.huggingface.enabled }}
- name: HF_TOKEN
  valueFrom:
    secretKeyRef:
      name: {{ .Values.huggingface.secretName | quote }}
      key: {{ .Values.huggingface.secretKey | quote }}
{{- end }}
{{- end }}

{{/*
  Define global labels: .Values.labels plus app.kubernetes.io/name and instance (user values win).
  Applied to all resources and pods.
*/}}
{{- define "chart.labels" -}}
{{-   $defaults := dict "app.kubernetes.io/name" .Chart.Name "app.kubernetes.io/instance" .Release.Name }}
{{-   toYaml (merge (deepCopy (.Values.labels | default dict)) $defaults) }}
{{- end }}

{{/*
  Define selector labels (immutable once deployed, so only the stable name and instance)
*/}}
{{- define "chart.selectorLabels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}


{{/*
Define model storage volume (PVC, or emptyDir when persistence is disabled)
*/}}
{{- define "chart.storageVolume" -}}
- name: {{ .Release.Name }}-storage
{{- if .Values.persistence.enabled }}
  persistentVolumeClaim:
    claimName: {{ default (printf "%s-storage-claim" .Release.Name) .Values.persistence.existingClaim | quote }}
{{- else }}
  emptyDir: {}
{{- end }}
{{- end }}

{{/*
Define deployment name
*/}}
{{- define "chart.deployment-name" -}}
{{- .Release.Name -}}
{{- end }}

{{/*
Define service account name
*/}}
{{- define "chart.serviceAccountName" -}}
{{-   if .Values.serviceAccount.create }}
{{-     default .Release.Name .Values.serviceAccount.name }}
{{-   else }}
{{-     default "default" .Values.serviceAccount.name }}
{{-   end }}
{{- end }}

{{/*
Define recommended Kubernetes labels (metadata only, never used in selectors)
*/}}
{{- define "chart.standardLabels" -}}
app.kubernetes.io/version: {{ .Values.image.tag | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Define all metadata labels (standard + user supplied)
*/}}
{{- define "chart.metadataLabels" -}}
{{ include "chart.standardLabels" . }}
{{- with (include "chart.labels" .) }}
{{ . }}
{{- end }}
{{- end }}

{{/*
vllm container securityContext (shared by the Deployment and the InferenceService)
*/}}
{{- define "chart.containerSecurityContext" }}
          securityContext:
            {{- if .Values.image.securityContext }}
            {{- toYaml .Values.image.securityContext | nindent 12 }}
            {{- else }}
            allowPrivilegeEscalation: false
            capabilities:
              drop:
                - ALL
            seccompProfile:
              type: RuntimeDefault
            {{- with (include "chart.user" .) }}
            {{- . | nindent 12 }}
            {{- end }}
            {{- end }}
{{- end }}

{{/*
vllm container env and envFrom
*/}}
{{- define "chart.containerEnv" }}
          {{- if or .Values.image.env .Values.huggingface.enabled }}
          env:
            {{- with .Values.image.env }}
            {{- toYaml . | nindent 12 }}
            {{- end }}
            {{- include "chart.hfTokenEnv" . | nindent 12 }}
          {{- else }}
          env: []
          {{- end }}
          {{- if or .Values.externalConfigs .Values.configs }}
          envFrom:
            {{- if .Values.configs }}
            - configMapRef:
                name: "{{ .Release.Name }}-configs"
            {{- end }}
            {{- include "chart.externalConfigs" . | nindent 12 }}
          {{- end }}
{{- end }}

{{/*
Model download wait container and custom init containers
*/}}
{{- define "chart.initContainers" }}
      {{- if and .Values.extraInit (or .Values.extraInit.modelDownload.enabled .Values.extraInit.initContainers) }}
      initContainers:
      {{- if .Values.extraInit.modelDownload.enabled }}
      - name: wait-download-model
        image: {{ .Values.extraInit.modelDownload.image.repository }}:{{ .Values.extraInit.modelDownload.image.tag }}
        imagePullPolicy: {{ .Values.extraInit.modelDownload.image.pullPolicy }}
        command: {{ .Values.extraInit.modelDownload.waitContainer.command | toJson }}
        args:
        {{- toYaml .Values.extraInit.modelDownload.waitContainer.args | nindent 10 }}
        env:
        {{- if .Values.extraInit.modelDownload.waitContainer.env }}
        {{- toYaml .Values.extraInit.modelDownload.waitContainer.env | nindent 10 }}
        {{- else }}
        {{- include "chart.extraInitEnv" . | nindent 10 }}
        {{- end }}
        {{- include "chart.hfTokenEnv" . | nindent 10 }}
        {{- include "chart.s3TlsEnv" . | nindent 10 }}
        securityContext:
          allowPrivilegeEscalation: false
          capabilities:
            drop:
              - ALL
          seccompProfile:
            type: RuntimeDefault
        resources:
          requests:
            cpu: 200m
            memory: 1Gi
          limits:
            cpu: 500m
            memory: 2Gi
        volumeMounts:
        - name: dshm
          mountPath: /dev/shm
        - name: {{ .Release.Name }}-storage
          mountPath: /data
        {{- include "chart.s3TlsVolumeMount" . | nindent 8 }}
      {{- end }}
      {{- with .Values.extraInit.initContainers }}
      {{- toYaml . | nindent 6 }}
      {{- end }}
      {{- end }}
{{- end }}

{{/*
Pod volumes
*/}}
{{- define "chart.volumes" }}
        - name: dshm
          emptyDir:
            medium: Memory
            sizeLimit: {{ .Values.shmSize }}
        {{- include "chart.storageVolume" . | nindent 8 }}
        {{- if .Values.extraInit.modelDownload.enabled }}
        {{- include "chart.s3TlsVolume" . | nindent 8 }}
        {{- end }}
{{- end }}

{{/*
Model settings. When model.id is set it drives the S3 path, the local folder and the vLLM command.
Otherwise extraInit.s3modelpath, extraInit.modelDownload.modelId and image.command are used.
*/}}
{{- define "chart.modelId" -}}
{{- if .Values.model.id -}}
{{-   trimAll "/" .Values.model.id -}}
{{- else -}}
{{-   required "Value 'model.id' or 'extraInit.modelDownload.modelId' must be defined !" .Values.extraInit.modelDownload.modelId -}}
{{- end -}}
{{- end }}

{{- define "chart.s3ModelPath" -}}
{{- if .Values.model.id -}}
{{-   with trimAll "/" (.Values.model.s3Prefix | default "") }}{{ . }}/{{ end }}{{ include "chart.modelId" . }}/
{{- else -}}
{{-   required "Value 'model.id' or 'extraInit.s3modelpath' must be defined !" .Values.extraInit.s3modelpath -}}
{{- end -}}
{{- end }}

{{- define "chart.command" -}}
{{- if .Values.model.id -}}
{{- $id := include "chart.modelId" . -}}
{{- $path := ternary (printf "/data/%s" $id) $id .Values.extraInit.modelDownload.enabled -}}
{{- $name := .Values.model.servedName | default (base $id) -}}
{{- $args := list "vllm" "serve" $path "--served-model-name" $name -}}
{{- $listen := list "--host" "0.0.0.0" "--port" (include "chart.container-port" .) -}}
{{- toYaml (concat $args (.Values.model.extraArgs | default list) $listen) -}}
{{- else -}}
{{- with .Values.image.command }}{{ toYaml . }}{{ end -}}
{{- end -}}
{{- end }}

{{/*
With model.id the Job name carries a hash of the model paths: a Job's pod template is immutable,
so a new model needs a new Job
*/}}
{{- define "chart.downloadJobName" -}}
{{- if .Values.model.id -}}
{{- $hash := printf "%s %s" (include "chart.s3ModelPath" .) (include "chart.modelId" .) | sha256sum | trunc 8 -}}
{{- printf "%s-%s" (printf "%s-init-vllm" .Release.Name | trunc 54 | trimSuffix "-") $hash -}}
{{- else -}}
{{- printf "%s-init-vllm" .Release.Name -}}
{{- end -}}
{{- end }}

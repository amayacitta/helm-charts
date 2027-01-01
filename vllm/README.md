# vLLM Helm chart

Deploys an OpenAI-compatible [vLLM](https://docs.vllm.ai) inference server on Kubernetes or OpenShift, on NVIDIA GPUs or CPU.

- Runs as a Deployment, or as a KServe `InferenceService` that scales to zero when idle
- Gets the model from Hugging Face, S3 or a pre-populated volume
- Can be exposed with an OpenShift Route or an Istio VirtualService

## Prerequisites

- Kubernetes 1.25 or later
- A StorageClass that can provide a volume large enough for the model
- For GPUs: the NVIDIA GPU Operator (the Deployment uses `runtimeClassName: nvidia`)
- Only if you use them: the OpenShift Route API, Istio, or KServe with Knative

## Quick start

Create a values file with the model you want. Only include what you change; defaults are in [`values.yaml`](values.yaml).

```yaml
# my-values.yaml
model:
  id: Qwen/Qwen2.5-1.5B-Instruct
```

```bash
helm upgrade --install <release> oci://ghcr.io/amayacitta/helm-charts/vllm \
  --namespace <namespace> --create-namespace --values my-values.yaml
```

The model is downloaded from Hugging Face on first start, which can take a while. Follow it, then try the API:

```bash
kubectl -n <namespace> logs deploy/<release> -f
kubectl -n <namespace> port-forward svc/<release>-service 8000:80
curl http://localhost:8000/v1/models
```

## Choosing the model

### With `model.id` (recommended)

Set `model.id` and the chart builds the `vllm serve` command and the download paths from it.

```yaml
model:
  id: RedHatAI/Qwen3-Coder-Next-NVFP4
  servedName: Qwen3-Coder-Next    # optional
  extraArgs:                      # optional "vllm serve" flags
    - --enable-auto-tool-choice
    - --tool-call-parser
    - qwen3_coder
```

| Setting | Value used |
|---|---|
| Model name in the API | `model.servedName`, or the part of the ID after the `/` |
| Model vLLM loads | `/data/<id>` with S3 download on, otherwise `<id>` from Hugging Face |
| S3 folder | `<model.s3Prefix>/<id>/` (`s3Prefix` defaults to `models`) |
| Listener | `--host 0.0.0.0 --port <containerPort>` |

While `model.id` is set, `image.command`, `extraInit.modelDownload.modelId` and `extraInit.s3modelpath` are ignored.

### With your own command

Leave `model.id` empty to control the whole command through `image.command`. Lists are replaced, not merged, so include every argument:

```yaml
image:
  command:
    - vllm
    - serve
    - /data/Qwen/Qwen2.5-1.5B-Instruct    # path under /data, or a Hugging Face ID
    - --served-model-name
    - qwen2.5-1.5b-instruct
    - --host
    - "0.0.0.0"
    - --port
    - "8000"                              # must match containerPort
```

With S3 download, also set these so that all three point at the same model:

```yaml
extraInit:
  s3modelpath: models/Qwen/Qwen2.5-1.5B-Instruct/    # folder in the bucket
  modelDownload:
    modelId: Qwen/Qwen2.5-1.5B-Instruct              # synced into /data/<modelId>
```

## Resources and scheduling

The default is one GPU. For more, set both request and limit, and tell vLLM to use them:

```yaml
resources:
  requests:
    nvidia.com/gpu: 2
  limits:
    nvidia.com/gpu: 2
model:
  extraArgs:
    - --tensor-parallel-size
    - "2"
gpuModels:                     # optional: only these GPU types
  - NVIDIA-A100-SXM4-80GB      # label nvidia.com/gpu.product on the node
```

For CPU, set `enableGPU: false` and use the CPU image (`image.repository: vllm/vllm-openai-cpu`).

If the cluster pins CPUs by container name (for example the NRI balloons policy), `containerName` changes it from the default `vllm`.

## Storage

The model volume is mounted at `/data`. The default size is 50Gi, so raise `persistence.size` for larger models. The volume is kept on `helm uninstall` unless `persistence.keepOnUninstall` is `false`.

To use a volume that already holds the model, set `persistence.existingClaim`, put the files in `/data/<id>`, leave `model.id` empty and point [your own command](#with-your-own-command) at that folder. (`model.id` without S3 download would fetch from Hugging Face.)

## Download from S3

A Job copies the model from S3 to the volume, and an init container holds vLLM back until the copy is complete. The model must already be in the bucket, in the layout the [`hf-model-download`](../hf-model-download) chart uploads. An empty folder copies nothing and vLLM fails to start.

Create the credentials Secret:

```bash
kubectl -n <namespace> create secret generic s3-secret \
  --from-literal=S3_ACCESS_KEY="<access-key-id>" \
  --from-literal=S3_SECRET_KEY="<secret-access-key>"
```

```yaml
extraInit:
  modelDownload:
    enabled: true
    endpointUrl: https://s3.example.com
    bucketName: ai-model-cache
```

Watch the copy with `kubectl -n <namespace> get jobs`, then `kubectl -n <namespace> logs job/<job-name> -f`. The name starts `<release>-init-vllm`, with a hash added when `model.id` is set, so that changing the model creates a new Job.

### Faster downloads

The copy is usually limited by CPU, and the default limit is half a core. Raise it for large models:

```yaml
extraInit:
  modelDownload:
    downloadJob:
      resources:
        limits:
          cpu: 4
```

A Job can't be edited once created, so delete an existing download Job when you change this.

### Namespaces with Istio injection

A sidecar keeps running after the copy ends, so the Job never completes. Leave it out of the Job:

```yaml
extraInit:
  modelDownload:
    downloadJob:
      podAnnotations:
        sidecar.istio.io/inject: "false"
```

A Job can't be edited once created, so delete an existing download Job when you change this.

### Private or self-signed CA

Give the chart the CA certificate in one of these ways:

```yaml
extraInit:
  modelDownload:
    tls:
      caBundle:
        cert: |                      # inline PEM, or --set-file ...caBundle.cert=ca.pem
          -----BEGIN CERTIFICATE-----
          ...
        # existingConfigMap: my-ca   # or an existing ConfigMap
        # existingSecret: my-ca      # or an existing Secret
        key: ca.crt                  # file name within the ConfigMap or Secret
```

`tls.insecureSkipVerify: true` turns verification off instead. If you override the download or wait arguments, keep `${S3_CLI_ARGS:-}` in your `aws` commands.

## Authentication and secrets

The chart does not create Secrets by default. Create them with your usual tool (External Secrets, CI and so on). `values.secrets` can create them for you, but puts them in plain text in your values file, so don't commit it.

### API key

Without one, the API is open to anyone who can reach it.

```bash
kubectl -n <namespace> create secret generic vllm-api-keys \
  --from-literal=api-key="$(openssl rand -hex 32)"
```

`image.env` is a list, so keep the default entries when you add the key:

```yaml
image:
  env:
    - name: HOME
      value: /data/.cache
    - name: HF_HOME
      value: /data/.cache/huggingface
    - name: XDG_CACHE_HOME
      value: /data/.cache
    - name: VLLM_API_KEY
      valueFrom:
        secretKeyRef:
          name: vllm-api-keys
          key: api-key
```

Clients then send `Authorization: Bearer <key>`.

### Hugging Face token

Needed for gated models.

```bash
kubectl -n <namespace> create secret generic huggingface-token \
  --from-literal=HF_TOKEN="<token>"
```

```yaml
huggingface:
  enabled: true
```

### Private image registry

```yaml
imagePullSecrets:
  - name: registry-creds    # a docker-registry Secret in the same namespace
```

## Exposing the API

Inside the cluster the API is at `http://<release>-service.<namespace>.svc`. For access from outside, enable one of:

```yaml
route:
  enabled: true
  host: ""                   # OpenShift generates one when empty
```

```yaml
istio:
  enabled: true
  host: llm.apps.example.com
  gateways: ["istio-system/<gateway>"]
```

The VirtualService matches every path by default. Set `istio.pathPrefix` to serve under `/<prefix>/` instead; the prefix is removed before the request reaches vLLM. Leave `istio.removeAuthorizationHeader` off when vLLM checks the API key.

## KServe and scale to zero

With KServe enabled, the chart creates an `InferenceService` (Serverless mode) instead of a Deployment. With `minReplicas: 0`, the pod is removed when idle, freeing its GPU, and the next request starts it again.

```yaml
kserve:
  enabled: true
  minReplicas: 0                 # 1 keeps it always running
  maxReplicas: 1
  scaleToZeroRetention: "30m"    # minimum time the pod is kept after traffic stops
```

### Requirements

- KServe with Knative Serving
- Knative feature flags in `config-features`: `kubernetes.podspec-init-containers`, `kubernetes.podspec-persistent-volume-claim` and `kubernetes.podspec-persistent-volume-write`, plus `kubernetes.podspec-nodeselector`, `-tolerations` or `-priorityclassname` if you use those settings
- Any labels your platform needs on the pods, set in `kserve.labels`

### Differences from a Deployment

| Area | Behaviour |
|---|---|
| Ignored settings | `route`, `istio`, `autoscaling`, `replicaCount`, `servicePort`, `serviceName`, `deploymentStrategy`, `extraPorts` |
| URL | Assigned by KServe: `kubectl -n <namespace> get inferenceservice` |
| GPU scheduling | `gpuModels` is ignored, use `nodeSelector`. `runtimeClassName` is only set through `kserve.runtimeClassName` |
| Updates | The new version starts before the old one stops, so changing a running model needs spare GPUs |
| First request | Waits for the model to load. Allow for this in client timeouts, and raise `kserve.timeout` if needed |

Keep `persistence.enabled: true`, or the model is downloaded again after every scale to zero. With S3 download on a multi-node cluster, prefer shared storage such as NFS: a `ReadWriteOnce` block volume can fail to attach if the Job and pod land on different nodes.

### Custom hostname

To serve the model on your own hostname as well as the KServe URL:

```yaml
kserve:
  enabled: true
  customDomain: llm.apps.example.com
```

This creates a Knative `DomainMapping` and a `ClusterDomainClaim`. The claim is cluster-scoped, so whoever installs the chart (for example Argo CD) needs permission to create it. The hostname must resolve to the Knative ingress, and TLS for it is left to the cluster.

## Troubleshooting

| Symptom | Check |
|---|---|
| Pod stays `Pending` | Free GPUs, `gpuModels` or `nodeSelector`, and that the volume is bound |
| Pod waits in `wait-download-model` | The download Job's logs, the S3 Secret and the endpoint |
| vLLM can't find the model | The S3 folder isn't empty, and the paths match if you use your own command |
| Restarts while loading | Loading takes longer than the startup probe allows (30 minutes by default) |
| `401` from the API | The `Authorization` header is missing, wrong or stripped by the mesh |

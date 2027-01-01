# vLLM Helm chart

Deploys a vLLM OpenAI-compatible inference server (NVIDIA GPU or CPU) on Kubernetes / OpenShift.

## Prerequisites

- Kubernetes >= 1.25
- For GPU use: the NVIDIA GPU Operator (the pod uses `runtimeClassName: nvidia`)
- A StorageClass that can provision a PVC large enough to hold the model (`persistence.size`)
- Optional: the OpenShift Route API (`route.enabled`), Istio CRDs (`istio.enabled`) or KServe with Knative (`kserve.enabled`, see below)

## Configuration

Defaults live in `values.yaml`. Put your settings in your own file and pass it with `--values`; only include what you change.

```yaml
# my-values.yaml
gpuModels:                 # optional: restrict to GPU product labels, see
  - NVIDIA-A100-SXM4-80GB  #   oc get node -o yaml | grep "nvidia.com/gpu.product:"
resources:
  requests:
    nvidia.com/gpu: 2
  limits:
    nvidia.com/gpu: 2
image:
  command:                 # lists are replaced, not merged, so repeat the whole command
    - vllm
    - serve
    - /data/Qwen/Qwen2.5-1.5B-Instruct          # model path or ID, see "Model source" below
    - --tensor-parallel-size
    - "2"
    - --host
    - "0.0.0.0"
    - --port
    - "8000"
```

### Just the model name

Set `model.id` and the chart works out everything else about the model:

```yaml
model:
  id: RedHatAI/Qwen3-Coder-Next-NVFP4
  servedName: Qwen3-Coder-Next    # optional, defaults to Qwen3-Coder-Next-NVFP4
  extraArgs:                      # optional tuning flags for "vllm serve"
    - --tool-call-parser
    - qwen3_coder
    - --enable-auto-tool-choice
extraInit:
  modelDownload:
    enabled: true
    endpointUrl: https://s3.example.com
    bucketName: ai-model-cache
```

| Derived from `model.id` | Value |
|---|---|
| S3 folder | `<model.s3Prefix>/<id>/` (prefix default `models`) |
| Local folder | `/data/<id>` |
| vLLM model | `/data/<id>` with S3 download on, otherwise `<id>` from Hugging Face |
| API model name | `model.servedName`, or the part after the `/` |
| Listener | `--host 0.0.0.0 --port <containerPort>` |

- `image.command`, `extraInit.modelDownload.modelId` and `extraInit.s3modelpath` are ignored while `model.id` is set.
- The download Job is named `<release>-init-vllm-<hash>`, so changing the model creates a new Job instead of failing on the old one.
- The model must already be in the bucket. If the S3 folder is empty the download copies nothing and vLLM fails to start.

### Model source

The settings below apply when `model.id` is empty.

The model volume is mounted at `/data`, which is also the container's working directory. `image.command` takes the model location (default `/data/Qwen/Qwen2.5-1.5B-Instruct`), which is `/data/<model ID>` for the S3 and pre-populated volume sources. Use a plain Hugging Face model ID (e.g. `Qwen/Qwen2.5-1.5B-Instruct`) to have vLLM download it into `HF_HOME` (`/data/.cache/huggingface`) at startup:

- **S3 (recommended):** enable `extraInit.modelDownload` (see below). The S3 path is synced into `/data/<modelId>`.
- **Pre-populated volume:** put the model files in `/data/<model ID>` on the PVC (`persistence.existingClaim`).
- **Hugging Face:** set `image.command` to the model ID instead of a `/data/...` path; set `huggingface.enabled` for gated models.

With S3, `extraInit.modelDownload.modelId` and the `/data/<model ID>` path in `image.command` must match, otherwise vLLM won't find the synced model.

Notes:
- `containerPort` and the `--port` argument in `image.command` must match. The probes use `containerPort` by default.
- `image.env` is also a list. To add `VLLM_API_KEY`, repeat the default entries (`HOME`, `HF_HOME`, `XDG_CACHE_HOME`) and add the new one.
- With a GPU or a `ReadWriteOnce` volume, the Deployment strategy defaults to `Recreate`. Override it with `deploymentStrategy`.

## KServe and scale to zero

Set `kserve.enabled=true` to deploy a KServe `InferenceService` (Serverless mode) in place of the Deployment. With `minReplicas: 0` the pod is removed when idle, which frees its GPU, and the next request starts it again.

```yaml
kserve:
  enabled: true
  minReplicas: 0                 # 1 keeps it always running
  maxReplicas: 1
  scaleToZeroRetention: "30m"    # minimum time the pod is kept after traffic stops
```

Requirements:

- KServe with Knative Serving.
- These Knative feature flags (`config-features` in `knative-serving`): `kubernetes.podspec-init-containers`, `kubernetes.podspec-persistent-volume-claim` and `kubernetes.podspec-persistent-volume-write`. Also `kubernetes.podspec-nodeselector`, `-tolerations` or `-priorityclassname` if you use them.
- Any labels your platform needs on the pods, in `kserve.labels`.

What changes in this mode:

| Area | Behaviour |
|---|---|
| Resources not created | Deployment, Service, HPA, PodDisruptionBudget, Route and VirtualService. The `route`, `istio`, `autoscaling`, `replicaCount`, `servicePort`, `serviceName` and `deploymentStrategy` values are ignored. |
| URL | Assigned by KServe: `oc get inferenceservice <release>`. Update any clients that used the Route or VirtualService host. |
| GPU scheduling | `gpuModels` is ignored, use `nodeSelector`. `runtimeClassName` is only set if `kserve.runtimeClassName` is (Knative rejects it by default). |
| Ports | Only `containerPort` is exposed, `extraPorts` is ignored. |
| Updates | Knative starts the new revision before removing the old one, so changing a running model needs spare GPUs. |
| First request | Waits for the pod to start and the model to load. Make sure client timeouts allow for it, and set `kserve.timeout` if the cluster default is too short. |

Keep `persistence.enabled=true`, otherwise the model is downloaded again after every scale to zero. With S3 download on, the Job only prefers the vLLM pod's node (there may be no pod), so on a multi-node cluster a `ReadWriteOnce` block volume can fail to attach. Shared storage such as NFS avoids this.

## Secrets

Inject your secrets using your preferred method (ESO, CI, etc.). There is also a lazy route using `values.secrets`; if you use it, do not commit your values file.

### VLLM API key and Hugging Face token

```bash
export VLLM_API_KEY=$(openssl rand -hex 32)
export NAMESPACE=<namespace>
export HF_TOKEN=<your-token>

kubectl create namespace $NAMESPACE
kubectl -n $NAMESPACE create secret generic vllm-api-keys --from-literal=api-key="$VLLM_API_KEY"
kubectl -n $NAMESPACE create secret generic huggingface-token --from-literal=HF_TOKEN="$HF_TOKEN"
```

Enable them in your values file (both are off by default):

```yaml
huggingface:
  enabled: true            # injects HF_TOKEN into vLLM and the model download containers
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

### Optional S3 secret for model download

The secret name is set by `extraInit.modelDownload.secretName` (default `s3-secret`).
The secret holds only the credentials. Set the endpoint, bucket and path with `extraInit.modelDownload.endpointUrl`, `extraInit.modelDownload.bucketName` and `extraInit.s3modelpath`.

```bash
kubectl -n $NAMESPACE create secret generic s3-secret \
  --from-literal=S3_ACCESS_KEY="<access-key-id>" \
  --from-literal=S3_SECRET_KEY="<secret-access-key>"
```

### Private image registry (optional)

```bash
oc -n $NAMESPACE create secret docker-registry registry-creds \
  --docker-server=<registry> \
  --docker-username=<user> \
  --docker-password=<password>
```

Then reference it in your values file:

```yaml
imagePullSecrets:
  - name: registry-creds
```

## Install

```bash
helm upgrade --install --namespace=$NAMESPACE <release> . --values my-values.yaml
```

The namespace must already exist, or add `--create-namespace`.

### With S3 model download

A Job syncs the contents of `s3://<bucket>/<path>` into `/data/<modelId>` (for the default, `/data/Qwen/Qwen2.5-1.5B-Instruct`; set via `extraInit.modelDownload.modelId`) and an init container in the vLLM pod waits until the sync has finished. The default `image.command` path points at that folder. Use a path pointing at the single model folder with a trailing slash, otherwise everything under the prefix is downloaded. The Job is scheduled onto the same node as the vLLM pod when the volume is `ReadWriteOnce`.

```bash
helm upgrade --install --namespace=$NAMESPACE <release> . \
  --values my-values.yaml \
  --set extraInit.modelDownload.enabled=true
```

Set `extraInit.modelDownload.modelId` (default `Qwen/Qwen2.5-1.5B-Instruct`) to choose the local folder `/data/<modelId>` the files are synced into; keep it in line with the `/data/<model ID>` path in `image.command`.

Set `extraInit.s3modelpath=<path/in/bucket/>` (default `models/Qwen/Qwen2.5-1.5B-Instruct/`) to choose the model folder in the bucket. It is the downloader chart's `<s3.path>/<model.id>/` (see the `hf-model-download` chart, which uploads in this layout).

#### Self-signed / private CA for S3

Trust a custom CA (mounted at `/etc/s3-ca`, exposed as `AWS_CA_BUNDLE` in both the init container and the Job):

```bash
# Inline PEM (chart creates a ConfigMap)
--set-file extraInit.modelDownload.tls.caBundle.cert=ca.pem

# Or reference an existing ConfigMap / Secret
--set extraInit.modelDownload.tls.caBundle.existingConfigMap=my-ca --set extraInit.modelDownload.tls.caBundle.key=ca.crt
--set extraInit.modelDownload.tls.caBundle.existingSecret=my-ca
```

Or skip certificate verification entirely (insecure; takes precedence over the CA):

```bash
--set extraInit.modelDownload.tls.insecureSkipVerify=true
```

This sets `S3_CLI_ARGS=--no-verify-ssl`. If you override `waitContainer.args` or `downloadJob.args`, keep `${S3_CLI_ARGS:-}` in your `aws` commands.

## Verify

```bash
oc -n $NAMESPACE get pods
oc -n $NAMESPACE logs deploy/<release> -f

# Through the Route or VirtualService host
curl -H "Authorization: Bearer $VLLM_API_KEY" https://<host>/v1/models
```

The model may take a while to download. For a Hugging Face download, monitor it with:

```bash
while true; do
  date '+%H:%M:%S'
  kubectl exec -n $NAMESPACE deploy/<release> -- du -sh /data
  sleep 10
done
```

For an S3 download, watch the Job instead: `kubectl -n $NAMESPACE logs job/<release>-init-vllm -f` (with `model.id` the name ends in a hash, see `kubectl get jobs`).
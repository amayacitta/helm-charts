# hf-model-download

One-shot Job: downloads a model from Hugging Face to a PVC, then uploads it to S3 (same layout the `vllm` chart's S3 sync expects). The PVC is scratch space and is removed with the release unless `persistence.keepOnUninstall=true`.

## How it works

1. An optional root **init container** (`fix-permissions`) creates `/data/<localDir>` (default `model.id`) and chowns `/data` to the downloader user (UID/GID 1001).
2. `hf download` writes the model to `/data/<localDir>` on the PVC. The log shows the expected size and a coloured progress bar.
3. When the download succeeds and S3 is enabled, `aws s3 sync` uploads the model to the bucket. Nothing streams straight to S3, so the PVC must hold the whole model.

## Secrets (create before install)

Only credentials live in Secrets. The S3 endpoint, bucket and path are chart values (`s3.endpointUrl`, `s3.bucketName`, `s3.path`).

```bash
kubectl -n <ns> create secret generic huggingface-token --from-literal=HF_TOKEN=hf_xxx

kubectl -n <ns> create secret generic s3-secret \
  --from-literal=S3_ACCESS_KEY=... \
  --from-literal=S3_SECRET_KEY=...
```

## Install

```bash
helm install hf-model-download . \
  --set image.repository=ghcr.io/<owner>/hf-model-downloader \
  --set model.id=Qwen/Qwen2.5-1.5B-Instruct \
  --set huggingface.enabled=true \
  --set s3.endpointUrl=https://s3.example.com \
  --set s3.bucketName=ai-model-cache \
  --set persistence.size=20Gi
helm uninstall hf-model-download   # removes the PVC
```

The chart is also published as an OCI artifact: `oci://ghcr.io/<owner>/helm-charts/hf-model-download`.
A Job's pod template is immutable: after `helm upgrade`, delete the old Job (`kubectl delete job <release>-download`) so it is recreated.

With Argo CD, set `job.argocdHook.enabled=true`: the Job becomes a `Sync` hook (`BeforeHookCreation`), so it is not reported as OutOfSync once `ttlSecondsAfterFinished` deletes it, and it is recreated cleanly on every sync.

## S3 upload

- **Layout:** files land in `s3://<bucket>/<s3.path>/<model.id>/`, e.g. `models/Qwen/Qwen2.5-1.5B-Instruct/`, so several models can share a prefix (and `s3.delete` only affects that model). Set `s3.appendModelId=false` for the flat `<s3.path>/` layout.
- **TLS:** private CA with `--set-file s3.tls.caBundle.cert=ca.pem` (or `existingConfigMap` / `existingSecret`); `s3.tls.insecureSkipVerify=true` skips verification.
- **S3-compatible stores:** `s3.requestChecksumCalculation` and `s3.responseChecksumValidation` default to `when_required`, which avoids `x-amz-content-sha256 must be UNSIGNED-PAYLOAD...` errors on Ceph/MinIO-style endpoints. Use `when_supported` for AWS S3.
- `s3.enabled=false` for download only.

## Using with the `vllm` chart

Both charts use the same layout, `/data/<vendor>/<model>` on disk and `<s3.path>/<vendor>/<model>/` in the bucket. After uploading `Qwen/Qwen2.5-1.5B-Instruct` with `s3.path=models`, configure `vllm` with:

```yaml
extraInit:
  s3modelpath: models/Qwen/Qwen2.5-1.5B-Instruct/
  modelDownload:
    enabled: true
    endpointUrl: https://s3.example.com
    bucketName: ai-model-cache
image:
  command: [vllm, serve, Qwen/Qwen2.5-1.5B-Instruct]   # plus your other args
```

Using the model's own folder in `s3modelpath` avoids syncing every model under the prefix.

## Permissions

| Value | Default | Purpose |
|-------|---------|---------|
| `podSecurityContext` | `runAsNonRoot: true`, `fsGroup: 1001` | Pod-level security context |
| `volumePermissions.enabled` | `true` | Root init container that chowns `/data`. Needed when the storage class ignores `fsGroup` (e.g. `nfs-csi`). |
| `volumePermissions.uid` / `gid` | `1001` | Owner applied to `/data` |

On OpenShift's restricted SCC root is not allowed: set `volumePermissions.enabled=false` and use an `fsGroup` within the namespace range (or remove it so the SCC assigns one). With NFS `root_squash` the chown can fail; set `mountPermissions` on the StorageClass instead.

## Progress logging

The log prints the expected download size, then a bar every 30 seconds:

```
Expected download size: 15.27 GB
[█████████████████░░░░░░░░░░░░░]  56.2%  8.58 / 15.27 GB
```

Red below 34%, yellow below 67%, green above. Override through `model.extraEnv`:

| Env var | Default | Purpose |
|---------|---------|---------|
| `PROGRESS_INTERVAL` | `30` | Seconds between progress lines |
| `PROGRESS_COLOR` | `true` | Set `false` to disable ANSI colours |

If the size lookup fails the log falls back to `Progress: X.XX GB downloaded`. `model.fastTransfer` sets `HF_XET_HIGH_PERFORMANCE`.

## Image

Built from `image/` by `.github/workflows/build-hf-downloader.yaml` and pushed to `ghcr.io/<owner>/hf-model-downloader` (tags `latest` and `sha-<commit>`). The workflow only runs for changes under `hf-model-download/image/**` (or manually). `image.pullPolicy` is `Always` so `latest` is re-pulled; pin `image.tag=sha-<commit>` for reproducible runs.

## Releasing

`.github/workflows/release-charts.yaml` lints and publishes every chart on push to `main`. Versions are immutable: bump `version` in `Chart.yaml` for every chart change or the publish step skips it.

# hf-model-download

One-shot Job: downloads a model from Hugging Face to a PVC, then uploads it to S3 (same layout the `vllm` chart's S3 sync expects). The PVC is scratch space and is removed with the release.

## Secrets (create before install)

```
kubectl -n <ns> create secret generic huggingface-token --from-literal=HF_TOKEN=hf_xxx

kubectl -n <ns> create secret generic s3-secret \
  --from-literal=S3_ENDPOINT_URL=https://s3.example.com \
  --from-literal=S3_BUCKET_NAME=models \
  --from-literal=S3_ACCESS_KEY=... \
  --from-literal=S3_SECRET_KEY=... \
  --from-literal=S3_PATH=qwen2.5-1.5b-instruct   # optional, or use --set s3.path=
```

## Install

```
helm install qwen ./hf-model-download \
  --set model.id=Qwen/Qwen2.5-1.5B-Instruct \
  --set huggingface.enabled=true \
  --set persistence.size=20Gi
helm uninstall qwen   # removes the PVC
```

Private CA on the S3 endpoint: `--set-file s3.tls.caBundle.cert=ca.pem` (or `s3.tls.insecureSkipVerify=true`).
Set `s3.enabled=false` for download only.

## Image

Built from `image/` by `.github/workflows/build-hf-downloader.yaml` and pushed to `ghcr.io/<owner>/hf-model-downloader`.
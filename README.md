# helm-charts
Collection of helm charts

## Charts

| Chart | Description |
|---|---|
| amko | Avi Kubernetes Operator (customised) |
| docs-mcp | MCP server for editing and building a Docusaurus docs site (git, GitLab, npm, filesystem, NetBox to React Flow tools), run as a StatefulSet with persistent storage ([README](docs-mcp/README.md)) |
| docusaurus | Docusaurus static site on OpenShift |
| hf-model-download | One-shot Job that pulls a model from Hugging Face into a PVC |
| nginx-lab | Test nginx chart |
| ocp-bootstrap | OCP bootstrap ApplicationSets |
| okd-bootstrap | OKD bootstrap ApplicationSets |
| openshift-mcp-server | Kubernetes/OpenShift MCP server |
| vks-mgmt-bootstrap | VKS management cluster bootstrap |
| vllm | vllm runtime for ai models |

## Installing from OCI

Charts are published to GHCR on merge to `main` (only when a chart's `version` is new):

```sh
helm install <release> oci://ghcr.io/amayacitta/helm-charts/<chart> --version <version>
```

## Contributing a chart change

Bump `version` in the chart's `Chart.yaml` (patch bump for fixes) for every change you want published, and run `helm lint` and `helm template` before committing. Commit messages follow `type(scope): summary`, e.g. `fix(docs-mcp): ...`.

## CI

| Workflow | Runs when | What it does |
|---|---|---|
| `release-charts` | A `*/Chart.yaml` changes (PR, push to `main`, or manual) | Finds charts whose `version` was bumped (manual runs take every chart), lints and renders them with `ci/*.yaml` values, scans them, and on `main` publishes to GHCR. A change without a version bump is **not** validated or published. |
| `build-docs-mcp` | Changes under `docs-mcp/` | Scans the source and chart, builds the image locally, scans it, then pushes `ghcr.io/<owner>/docs-mcp`. Re-scans the published image weekly (Mondays). |
| `build-hf-downloader` | Changes under `hf-model-download/image/` | Same scan, build, scan, push flow for `ghcr.io/<owner>/hf-model-downloader`. Re-scans weekly (Tuesdays). |

Pull requests run everything except the push.

### Security scanning

Scans use [Trivy](https://trivy.dev) (plus `govulncheck` for the Go server).

- **Secrets in charts:** blocking.
- **Rendered chart manifests (misconfigurations):** report only for now, because several older charts have existing HIGH findings. Change `exit-code` to `"1"` in `release-charts.yaml` to make it a gate once they are fixed.
- **Images (`docs-mcp`, `hf-model-downloader`):** blocking on HIGH and CRITICAL findings that have a fix available. Nothing is pushed if the scan fails.
- **Accepted risks:** `docs-mcp/image/.trivyignore.yaml` lists a scoped, expiring exception for the `tar` library bundled inside npm. It expires on 2027-01-31 and must be revisited then.

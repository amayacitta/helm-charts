# helm-charts
Collection of helm charts


## Charts

| Chart | Description |
|---|---|
| amko | Avi Kubernetes Operator (customised) |
| docusaurus | Docusaurus static site on OpenShift |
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

Bump `version` in a chart's `Chart.yaml` for every change you want published.

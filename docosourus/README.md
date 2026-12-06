# Docusaurus on OpenShift

Helm chart that serves a [Docusaurus](https://docusaurus.io) static site from unprivileged nginx on OpenShift. The image is built by CI from the site repo; this chart only deploys it.

- TLS from cert-manager (`cluster-issuer`), terminated in-pod, exposed via a **passthrough Route**
- Argo CD sync waves (steps of 5), global labels/annotations, PDB, HPA, NetworkPolicy
- Runs under the `restricted-v2` SCC, stateless (no PVC or database)

## Prerequisites

| Requirement | Notes |
|---|---|
| OpenShift 4.x + `oc` logged in | |
| Helm 3 | |
| cert-manager with a ClusterIssuer | default: `cluster-issuer` (override with `certManager.issuerRef.name`) |
| A built Docusaurus image | nginx serving the `build/` output (see the site repo's `docker/Dockerfile`) |
| Pull secret (private registry only) | `kubernetes.io/dockerconfigjson` in the release namespace, referenced by `imagePullSecrets` |

## Install or upgrade

```bash
helm upgrade -i docusaurus oci://ghcr.io/amayacitta/helm-charts/docusaurus --version <chart-version> -n ac --create-namespace \
  --set route.host=docs.apps.example.com \
  --set image.repository=ghcr.io/<github-user>/docusaurus \
  --set image.tag=<tag> \
  --set 'imagePullSecrets[0].name=ghcr-pull'
```

Preview without changing anything:

```bash
helm template docusaurus oci://ghcr.io/amayacitta/helm-charts/docusaurus --version <chart-version> -n ac --set route.host=docs.apps.example.com | oc apply -n ac --dry-run=server -f -
```

## Verify

```bash
oc get certificate,route,pods -n ac
echo "https://$(oc get route docusaurus -n ac -o jsonpath='{.spec.host}')"
```

The certificate is signed by the cluster's internal CA, so browsers warn unless that CA is trusted.

## How updates reach the cluster

1. A push to the site repo triggers CI, which builds the image and pushes `sha-<commit>` (and `latest`).
2. Argo CD Image Updater detects the new tag and writes it to `image.tag` (Git write-back).
3. Argo CD syncs and the Deployment rolls.

## Key values

| Value | Default | Purpose |
|---|---|---|
| `route.host` | `""` | **Required** when cert-manager is enabled (goes in the certificate SANs) |
| `image.repository` / `image.tag` | `ghcr.io/amayacitta/docusaurus` / `latest` | Image to deploy |
| `imagePullSecrets` | `[]` | Pull secret for a private registry |
| `certManager.enabled` | `true` | Issue a certificate and serve HTTPS in-pod; `false` reverts to an edge Route |
| `certManager.issuerRef.name` | `cluster-issuer` | Issuer to use |
| `global.labels` / `global.annotations` | `{}` | Applied to every resource |
| `argocd.enabled` / `argocd.syncWaves` | `true` / see `values.yaml` | Sync-wave annotations |
| `replicaCount`, `autoscaling.*`, `pdb.*`, `resources` | | Scaling and availability |

See `values.yaml` for everything.

## Argo CD

The sync waves are applied automatically. Order: ServiceAccount, ConfigMap, NetworkPolicy (-10), Certificate (-5), Service and Deployment (5), Route, Ingress, PDB, HPA (10). Disable with `--set argocd.enabled=false`.

## Uninstall

```bash
helm uninstall docusaurus -n ac
oc delete secret docusaurus-tls -n ac --ignore-not-found
```

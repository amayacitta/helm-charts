# Docusaurus on OpenShift

Helm chart that serves a [Docusaurus](https://docusaurus.io) static site from unprivileged nginx on OpenShift.

- TLS from cert-manager (`cluster-issuer`), terminated in-pod, exposed via a **passthrough Route**
- Optional in-cluster build (Git -> multi-stage Dockerfile -> ImageStream) with an **outbound** Git poller and scheduled base-image imports, so no inbound webhook is needed
- Argo CD sync waves (steps of 5), global labels/annotations, PDB, HPA, NetworkPolicy
- Runs under the `restricted-v2` SCC, stateless (no PVC or database)

## Prerequisites

| Requirement | Notes |
|---|---|
| OpenShift 4.x + `oc` logged in | |
| Helm 3 | |
| cert-manager with a ClusterIssuer | default: `cluster-issuer` (override with `certManager.issuerRef.name`) |
| A Docusaurus site repo | needs `package.json` and a working `npm run build` (only for the in-cluster build) |

## 1. (Private site repo only) create a Git credential secret

Create a GitHub personal access token with read access to the site repo, then:

```bash
oc new-project ac   # skip if it already exists

oc create secret generic docusaurus-git -n ac \
  --type=kubernetes.io/basic-auth \
  --from-literal=username=<github-user> \
  --from-literal=password=<personal-access-token>
```

The chart does not create this secret, so credentials never go in Git.

## 2. Install or upgrade

The chart is published to GHCR as an OCI artifact. `helm upgrade -i` installs on first run and upgrades afterwards.

**In-cluster build from Git (recommended)**

```bash
helm upgrade -i docusaurus oci://ghcr.io/amayacitta/helm-charts/docusaurus --version <chart-version> -n ac --create-namespace \
  --set route.host=docs.apps.example.com \
  --set build.enabled=true \
  --set build.git.uri=https://github.com/<github-user>/<site-repo>.git \
  --set build.git.ref=main \
  --set build.git.private=true \
  --set build.git.credentialsSecret=docusaurus-git
```

For a public site repo, omit the two `private`/`credentialsSecret` flags (`build.git.private` defaults to `false`, and no credentials are referenced). With `private=true` the install fails unless `credentialsSecret` is set.

**Pre-built image (no in-cluster build)**

```bash
helm upgrade -i docusaurus oci://ghcr.io/amayacitta/helm-charts/docusaurus --version <chart-version> -n ac --create-namespace \
  --set route.host=docs.apps.example.com \
  --set image.repository=<registry>/<image> \
  --set image.tag=<tag>
```

Preview without changing anything:

```bash
helm template docusaurus oci://ghcr.io/amayacitta/helm-charts/docusaurus --version <chart-version> -n ac --set route.host=docs.apps.example.com | oc apply -n ac --dry-run=server -f -
```

## 3. Verify

```bash
oc get certificate,route,pods -n ac
oc get builds,cronjob -n ac          # when build.enabled=true
echo "https://$(oc get route docusaurus -n ac -o jsonpath='{.spec.host}')"
```

The certificate is signed by the cluster's internal CA, so browsers warn unless that CA is trusted.

## How updates reach the cluster

1. A CronJob (`build.poll.schedule`, default every 5 minutes) runs `git ls-remote` against the site repo. When the commit changes it starts a build. The cluster calls out, so no webhook is needed.
2. The ImageStream re-imports the Node and nginx base images on a schedule and rebuilds when they change.
3. When a build pushes `:latest`, the Deployment rolls automatically.

Start a build manually with `oc start-build docusaurus -n ac --follow`.

## Key values

| Value | Default | Purpose |
|---|---|---|
| `route.host` | `""` | **Required** when cert-manager is enabled (goes in the certificate SANs) |
| `certManager.enabled` | `true` | Issue a certificate and serve HTTPS in-pod; `false` reverts to an edge Route |
| `certManager.issuerRef.name` | `cluster-issuer` | Issuer to use |
| `build.enabled` | `false` | In-cluster Git build |
| `build.git.uri` / `ref` | placeholder / `main` | Site repository |
| `build.git.private` | `false` | `true` for a private repo; requires `credentialsSecret` |
| `build.git.credentialsSecret` | `""` | Basic-auth secret used by the build and the poller when `private=true` |
| `build.git.sealedSecret.enabled` | `false` | Render a SealedSecret named `credentialsSecret` (requires `private=true`) |
| `build.git.sealedSecret.spec` | `{}` | Full SealedSecret `spec` (paste from `kubeseal` output; needs `encryptedData.username`/`password`). Name is forced to `credentialsSecret`, type defaults to `kubernetes.io/basic-auth` |
| `build.poll.enabled` / `schedule` | `true` / `*/5 * * * *` | Outbound Git poller |
| `global.labels` / `global.annotations` | `{}` | Applied to every resource |
| `argocd.enabled` / `argocd.syncWaves` | `true` / see `values.yaml` | Sync-wave annotations |
| `replicaCount`, `autoscaling.*`, `pdb.*`, `resources` | | Scaling and availability |

See `helm/values.yaml` for everything.

## Argo CD

The sync waves are applied automatically. Order: ServiceAccount, ConfigMap, NetworkPolicy (-10), Certificate (-5), build resources (0), Service and Deployment (5), Route, Ingress, PDB, HPA (10). Disable with `--set argocd.enabled=false`.

## Uninstall

```bash
helm uninstall docusaurus -n ac
oc delete secret docusaurus-tls docusaurus-git -n ac --ignore-not-found
```

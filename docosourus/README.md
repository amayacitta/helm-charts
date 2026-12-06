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

## 1. (Private site repo only) provide a Git credential secret

Create a GitHub personal access token with read access to the site repo. The build (`sourceSecret`) and the poller both read one basic-auth secret named by `build.git.credentialsSecret`, with keys `username` and `password` (the token). Set `build.git.private=true` and choose **one** of the paths below.

| Path | Who creates the secret | Good for |
|---|---|---|
| A. Manual with `oc` | You, out of band | Quick installs, `helm` CLI |
| B. Chart-rendered SealedSecret | Chart, from a `kubeseal` spec you supply | Argo CD / GitOps, no secret in Git in plain text |
| C. Standalone SealedSecret / external secret | Your own manifest or operator (e.g. External Secrets) | Secret lifecycle managed outside the chart |

### A. Manual secret with `oc`

```bash
oc create secret generic docusaurus-git -n ac \
  --type=kubernetes.io/basic-auth \
  --from-literal=username=<github-user> \
  --from-literal=password=<personal-access-token>
```

Leave `build.git.sealedSecret.enabled=false` (the default); the chart only references the secret.

### B. SealedSecret rendered by the chart (works with Argo CD)

Seal the credentials with `kubeseal`. The secret name and namespace must match `credentialsSecret` and the target namespace, because SealedSecrets use strict scope by default.

```bash
oc create secret generic docusaurus-git -n ac \
  --type=kubernetes.io/basic-auth \
  --from-literal=username=<github-user> \
  --from-literal=password=<personal-access-token> \
  --dry-run=client -o yaml \
| kubeseal --controller-namespace sealed-secrets --controller-name sealed-secrets \
    -n ac --format yaml > docusaurus-git-sealed.yaml
```

Adjust the controller flags to your install (or use `--cert <pem>` offline). Copy the `spec` from the output into your values, for example an Argo CD `valuesObject`:

```yaml
build:
  enabled: true
  git:
    private: true
    credentialsSecret: docusaurus-git
    sealedSecret:
      enabled: true
      spec:
        encryptedData:
          username: AgB...
          password: AgC...
```

The chart forces `template.metadata.name` to `credentialsSecret` and defaults `template.type` to `kubernetes.io/basic-auth`, so a pasted spec cannot drift from the name the build uses. The ciphertext is safe to commit to Git. With plain `helm`, pass the same values with `-f values.yaml`.

The chart doesn't render scope annotations, so use the default strict scope (or option C for namespace-wide/cluster-wide sealing).

### C. Standalone SealedSecret or external secret

Apply your own `SealedSecret`, `ExternalSecret` or similar so that a basic-auth secret named `docusaurus-git` (keys `username`, `password`) exists in the release namespace, and keep `build.git.sealedSecret.enabled=false`. Sync it before the chart, e.g. with a lower Argo sync wave.

### Verify

```bash
oc get sealedsecret,secret docusaurus-git -n ac
oc describe sealedsecret docusaurus-git -n ac   # look for a Synced condition
```

If the controller reports a decrypt error, the sealed name or namespace doesn't match.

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

For a public site repo, omit the `private`/`credentialsSecret` flags (`build.git.private` defaults to `false`, and no credentials are referenced). With `private=true` the install fails unless `credentialsSecret` is set.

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

The chart-rendered SealedSecret (path B in section 1) is a build resource and is synced at wave 0, alongside the BuildConfig. Because Argo cannot take `--set` flags, supply the sealed `spec` via the Application's `helm.valuesObject` (or a values file in the repo). Argo CD needs the SealedSecret CRD to be installed, otherwise the sync fails; add `SkipDryRunOnMissingResource=true` if the CRD arrives in the same sync.

## Uninstall

```bash
helm uninstall docusaurus -n ac
oc delete secret docusaurus-tls docusaurus-git -n ac --ignore-not-found
```

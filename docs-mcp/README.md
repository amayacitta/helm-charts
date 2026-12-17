# docs-mcp: docs MCP server for OpenShift

A Go [MCP](https://modelcontextprotocol.io) server (streamable HTTP, `/mcp`) that lets an agent edit and build a Docusaurus site (Markdown + React Flow). It runs as a **StatefulSet** with a PVC at `/data`, so the git checkout, `node_modules` and npm cache survive restarts. Runs under `restricted-v2`, with a Route and NetworkPolicy.

- `image/`: server source and Dockerfile (node:22 + git + the Go binary). Built to `ghcr.io/<owner>/docs-mcp` by `.github/workflows/build-docs-mcp.yaml`.
- Chart: this directory, published to GHCR by `release-charts.yaml`.

## Tools

| Group | Tools |
|---|---|
| Filesystem (sandboxed to `/data/workspace`, symlink-safe, `.git` write-protected) | `fs_list` `fs_read` `fs_write` `fs_edit` `fs_mkdir` `fs_move` `fs_delete` `fs_search` |
| Git (https only, no force push, protected branches refused) | `git_clone` `git_status` `git_diff` `git_log` `git_branch` `git_pull` `git_commit` `git_push` `git_fetch` `git_show` `git_restore` `git_merge` |
| GitLab / GitHub (token from `GIT_TOKEN`, API host derived from `origin`) | `gitlab_create_mr` `gitlab_list_mrs` `gitlab_get_mr` `gitlab_comment_mr` `gitlab_pipelines` `gitlab_job_log` ; `github_create_pr` |
| npm (scripts must exist in `package.json`; no shell, no `npx`) | `npm_scripts` `npm_install` `npm_run` `docusaurus_build` |
| NetBox / React Flow | `json_inspect` (explain any JSON), `netbox_to_reactflow` (NetBox devices + cables, inline or from file, to `{nodes, edges}`, optionally written to e.g. `docs/src/data/topology.json`), `reactflow_validate` |
| Docs | `docs_list_pages` (front matter overview) |

Typical agent flow: query NetBox MCP, pass the JSON to `netbox_to_reactflow` with `output_path`, `reactflow_validate`, edit the `.md`/`.mdx`, `git_branch create`, `npm_install`, `docusaurus_build`, `git_commit`, `git_push`, `gitlab_create_mr` (or `github_create_pr`), then `gitlab_pipelines` / `gitlab_job_log` to check CI. There is deliberately no merge tool: a human merges.

## Auth

A single static bearer token: `Authorization: Bearer <token>`. `/healthz` is unauthenticated. `MCP_AUTH_TOKEN` and `GIT_TOKEN` are never passed to npm processes, and the git token is redacted from output.

```bash
oc create secret generic mcp-auth --from-literal=token=$(openssl rand -hex 32) -n <ns>
oc create secret generic mcp-git  --from-literal=token=<github-pat> -n <ns>
```

GitLab tokens: use a project access token with role Developer and scope `api` (the MR and pipeline tools need `api`; `read_repository` + `write_repository` cover clone/push only). Set `git.username` to any non-blank value such as `oauth2`.

## Install

```bash
helm upgrade -i docs-mcp oci://ghcr.io/amayacitta/helm-charts/docs-mcp --version <v> -n <ns> --create-namespace \
  --set auth.existingSecret=mcp-auth --set git.existingSecret=mcp-git \
  --set docs.repoUrl=https://github.com/<owner>/<docs-repo>.git \
  --set route.host=docs-mcp.apps.example.com
```

Agent config: URL `https://<route-host>/mcp`, header `Authorization: Bearer <token>`.

## Security model

- **Token egress is allowlisted.** The git token is only released to the host of `docs.repoUrl`, the GitHub/GitLab API hosts, and `docs.gitAllowedHosts`. A repointed `origin` or an agent-supplied clone URL gets no credentials, and API calls never follow redirects.
- **Token handling.** `MCP_AUTH_TOKEN` (min 16 chars) and `GIT_TOKEN` are only in the server environment; npm and build processes never receive them, and the git token is redacted from output.
- **`npm_install` ignores dependency lifecycle scripts** unless `run_scripts: true`. `npm run` / `docusaurus_build` still execute repo build code, which is inherent: treat anyone who can change the docs repo, or the agent, as able to run code in this pod. The pod has no service account token, a read-only root filesystem, no capabilities and only the PVC as writable state. Egress is not restricted by the chart; add an egress policy for your cluster if needed.
- Limits: 4 concurrent commands, 8 MiB request bodies, output truncation, per-command timeouts.
- Pin `image.tag` to a digest or immutable tag in production rather than `latest`.

## Notes

- `replicaCount` stays at 1: the PVC is ReadWriteOnce and the working tree is not shareable.
- Builds are memory hungry; tune `resources` (default limit 3Gi). The Route timeout is 30m.
- The server is a code-execution surface (npm lifecycle scripts and build scripts run). Keep the token secret, scope the git token to the docs repo, and restrict ingress with `networkPolicy.extraIngress`.
- This server only produces branches and PRs. Your CI builds the image and the `docusaurus` chart deploys it.

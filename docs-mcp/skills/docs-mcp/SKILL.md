---
name: docs-mcp
description: Use when editing, building or proposing changes to a Docusaurus documentation site through the docs-mcp MCP server (filesystem, git, npm, GitLab/GitHub and NetBox-to-React-Flow tools). Covers the branch, edit, build, push and merge-request workflow and the site's content conventions.
metadata:
  version: "1.2.0"
---

# docs-mcp

Work on a Docusaurus docs site through the docs-mcp MCP server. The server keeps a git checkout on a persistent volume, so your work survives between calls. You only ever produce a branch and a merge/pull request; a human merges.

## Ground rules

- Never work on a protected branch (`main`, `master` by default). `git_push` refuses them. Always branch first.
- There is no merge tool and no force push. Do not try to work around either.
- All paths are relative to the workspace and sandboxed to it. `.git` is write-protected.
- Never print, store or ask for tokens. Credentials are configured on the server.
- Do not invent facts. If a detail (owner, model, version, address) is unknown, write a clear placeholder such as `_To be confirmed_` rather than guessing.
- Do not put secrets, internal hostnames or addresses into pages unless the user supplies them for that purpose.

## Workflow

1. **Orient.** `git_status`, `git_fetch`, `git_pull`. If the workspace is empty, `git_clone` the docs repo. Find the Docusaurus project: it may be a subfolder of the repo (look for `package.json` and `docusaurus.config.*` with `fs_list`). Pass that folder as `dir` to the npm and docs tools.
2. **Survey.** `docs_list_pages` for the structure, front matter and pages missing a title. Read neighbouring pages with `fs_read` to match tone and layout before writing.
3. **Branch.** `git_branch` create a short descriptive branch, e.g. `docs/add-storage-page`.
4. **Edit.** Use `fs_write` for new pages and `fs_edit` (exact text replace) for changes. Prefer small, focused edits.
5. **Build.** `npm_install` (once per checkout or after dependency changes), then `docusaurus_build`. Broken links, MDX errors and bad imports fail the build. Fix and rebuild until it passes. Builds are slow and memory hungry; do not retry blindly, read the error first.
6. **Review.** `git_status` and `git_diff` to confirm only intended files changed. Use `git_restore` for accidental edits.
7. **Commit and push.** `git_commit` with a concise message (match the repo's history via `git_log`), then `git_push`.
8. **Open the request.** `gitlab_create_mr` or `github_create_pr`, with a short summary of what changed and why. For `gitlab_create_mr`, pass `reviewers` (GitLab usernames) when the user has named who should review, and check the reply shows they were set.
9. **Check CI.** `gitlab_pipelines` for the branch; if a job fails, `gitlab_job_log` to find out why, fix, push again. `gitlab_get_mr` shows mergeability and conflicts. If the branch is behind, `git_fetch` then `git_merge` the base branch.

## Verify before you report

A page that exists is not a page that works. Past failures: a topology component was written but never imported by the page, so nothing rendered, and the summary still claimed success. Before saying a feature is done:

- Paths: report the real paths relative to the repo root (check with `fs_list`/`git_status`), never ones you assume. The Docusaurus project is often a subfolder such as `site/`, and anything outside it (for example a root `src/data/`) is invisible to the build.
- Wiring: a React component only renders if a page imports it AND uses it as a tag. Plain `.md` cannot import components; use `.mdx`. Prove it with `fs_search` for both the import and the `<Component />` tag in the page.
- Placement: do not put components or data in `src/theme/` (that is Docusaurus's swizzle folder). Put components in `src/components/<Name>/` and import data files from there, or from `static/`.
- Dependencies: if the task says React Flow, the package (`reactflow@11` or `@xyflow/react`) must be in `package.json`. Hand-drawn `<div>` boxes are not React Flow. Do not substitute silently; if you cannot do it, say so.
- Data: the component must actually read the JSON you generated. Hardcoded copies of the data are a defect.
- Build: `docusaurus_build` must pass after the last edit.
- Claims: only state counts, racks or devices you verified in the files. Do not report scope (for example "7 racks") that is not in the data you wrote.
- Pushing: a push to a feature branch plus a merge request is the deliverable; never claim the page is live at a URL until a human has merged it and the deployment has run.
- Moving pages: when asked to place a page at a section root, use a single file there (for example `showcase/tech-lab-hardware.mdx`) and delete the old folder and its `_category_.json`.

## Content conventions

Check the actual site first; these are the usual patterns:

- Pages are `.md` or `.mdx` under the docs folder, grouped in folders. Each folder has a `_category_.json` (label, position, optional generated index link).
- Front matter on every page: at least `title` and `sidebar_position`.
- The sidebar is usually autogenerated from the folder tree, so moving files changes navigation. Use `fs_move` and re-run the build to catch broken links.
- Start a page with one `#` heading, then an "At a glance" table of key facts, then detail sections.
- Diagrams are fenced `mermaid` blocks when the site enables the Mermaid theme.
- Link to other pages with root-relative paths like `/docs/section/page`.
- Keep unfinished sections explicit (`_To be completed: ..._`) so they are easy to find later.
- Run `docs_list_pages` before finishing to confirm no page lacks a title.

## Network topology diagrams (NetBox to React Flow)

For rack and end-to-end network diagrams, load the `netbox-reactflow` skill and follow it; it covers fetching from NetBox, building nodes and cable-labelled edges, validating, and the filtering requirements. The points that matter from this server's side:

- `netbox_to_reactflow` is a quick converter for small device/cable graphs. It labels edges only `portA ↔ portB` and does not group by rack, so for rack diagrams with cable labels build the JSON in the NetBox MCP's Python sandbox and write it with `fs_write`.
- Always run `reactflow_validate` on the written file. It checks unique ids, numeric positions and edge references, but not that group (rack) nodes precede their children; check that yourself.
- Keep each JSON file modest (aim for under about 60,000 characters) and shard by site, location or rack group; large payloads are slow, may be truncated, and cost context both when read and when written.
- Diagrams must be filterable, and racks are commonly selected by NetBox rack tags. Put filter metadata (role, rack, rack tags, site, status, device and cable tags, cable type) on every node and edge, and build the page component with filters, search, a neighbour "focus" mode and label toggles.
- Use `json_inspect` to understand any unfamiliar NetBox payload before transforming it.
- The data is a snapshot: put the scope and pulled date on the page, and mask IPs, hostnames and descriptions if the site is public.
- The React Flow package may need adding with `npm_install` (`packages: ["reactflow@11"]`); render client-side only, in a fixed-height container, then run `docusaurus_build`.

## Troubleshooting

| Symptom | Likely cause and action |
|---|---|
| 401 from the server | Bearer token missing or wrong; ask the user to check client config. |
| `git_push` refused | You are on a protected branch. Create a branch and push that. |
| Push or API call gets no credentials | The remote host is not on the server's allowlist; tell the user. |
| `npm_install` succeeds but build fails for a missing step | A dependency needs lifecycle scripts; retry once with `run_scripts: true`, and tell the user why. |
| Build killed or out of memory | The server memory limit is too low; report it, do not loop. |
| Empty workspace | Call `git_clone`. |
| Output looks cut off | Output is truncated; narrow the request (`fs_search`, line ranges, smaller diffs). |

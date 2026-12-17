---
name: netbox-reactflow
description: Use when you need to build React Flow {nodes, edges} JSON from NetBox for an end-to-end network diagram of devices in racks, with cable labels and filterable metadata, using a NetBox MCP server together with the docs-mcp server (reactflow_validate, fs_write, git and build tools).
metadata:
  version: "1.2.0"
---

# NetBox to React Flow (rack network diagrams)

Build a validated React Flow document from live NetBox data: rack groups containing device nodes, and one edge per cable carrying the cable's label and connection details. The result is deliberately rich in metadata so the site can filter a noisy diagram instead of drawing everything.

Two MCP servers are involved:

- **NetBox MCP**: `netbox_execute` (Python against the NetBox API) and `netbox_search_schema`. Read-only use only; never call create/update/delete helpers for this task.
- **docs-mcp**: `fs_write`, `reactflow_validate`, `json_inspect`, `npm_*`, `docusaurus_build`, `git_*`. See the `docs-mcp` skill for the branch and merge-request workflow and the page and component conventions.

## Why build the JSON in NetBox Python

docs-mcp's `netbox_to_reactflow` is fine for a quick device/cable graph, but it only labels edges `portA ↔ portB`, does not group devices into racks, and keeps few fields for filtering. For rack diagrams with real cable labels, build the document yourself in `netbox_execute`, then write it with `fs_write` and check it with `reactflow_validate`. Use `netbox_to_reactflow` only for small, throwaway graphs.

## 1. Agree the scope first

Never pull a whole instance. The JSON passes through your context twice (read, then write), and an unfiltered diagram is unreadable. Estimate before you build:

- A full site of roughly 240 rack devices and 230 cables comes to about 170,000 characters of React Flow JSON. That is too large for one tool round trip.
- Shard by site, location, or a group of racks, and aim for under about 60,000 characters per file (roughly 80 devices). Write an `index.json` listing the shards.
- Offer the user the choice: per site, per rack, or per role set (for example only core and distribution switches).

Racks are often selected by tag (for example a tag marking a lab or a zone), so ask which rack tags to include. A `tag` filter takes one slug or a list (matches any of them). Discover what exists:

```python
result = {
  "sites": get("dcim.site", fields=["id", "name", "slug"], limit=100)["results"],
  "racks": get("dcim.rack", fields=["id", "name", "site", "location", "u_height"], limit=200)["results"],
  "roles": get("dcim.devicerole", fields=["id", "name", "slug"], limit=100)["results"],
  "rackTags": sorted(set(t["slug"] for r in get("dcim.rack", fields=["id", "tags"], limit=500)["results"] for t in r["tags"])),
}
```

## 2. Where the labels come from

Cables and their ends live under Connections in NetBox (cables, and interface connections). Build each edge label from the first available of:

1. `cable.label`
2. `cable.description`
3. `<a port> ↔ <b port>` (interface names)

Always keep the rest in `edge.data` so nothing is lost: both port names, both interface descriptions (often the most useful text, such as "Trunk to ..."), cable type, status, colour, length and unit, tags. Many instances leave `cable.label` empty; do not invent labels, fall through the chain.

## 3. Build the document

Run in `netbox_execute`, changing `SITE` (or the rack filter) to the agreed scope. The helpers `get`, loops and functions are available; imports are not. Page through results rather than trusting one call: `count` greater than `limit` means more data.

```python
def fetch_all(t, filters, fields, page=200, cap=5000):
    out, off = [], 0
    while off < cap:
        r = get(t, filters=filters, fields=fields, limit=page, offset=off)
        out.extend(r["results"])
        off += page
        if off >= r["count"]:
            break
    return out

def n(o, k="name"):
    return (o or {}).get(k) or ""

SITE = "<site-slug>"           # or None to scope only by tag
RACK_TAGS = ["<rack-tag-slug>"]  # [] for no tag scoping; matches racks with any listed tag
rack_filter = {}
if SITE:
    rack_filter["site"] = SITE
if RACK_TAGS:
    rack_filter["tag"] = RACK_TAGS
racks = fetch_all("dcim.rack", rack_filter, ["id", "name", "site", "location", "u_height", "tags"])
devs = fetch_all("dcim.device", {"rack_id": [r["id"] for r in racks]},
    ["id", "name", "device_type", "role", "site", "location", "rack", "position",
     "face", "status", "tags", "primary_ip4"])
inset = set(d["id"] for d in devs)
cables = fetch_all("dcim.cable", {"device_id": list(inset)},
    ["id", "label", "description", "type", "color", "length", "length_unit",
     "status", "tags", "a_terminations", "b_terminations"])

W, H = 260, 56
by_rack = {}
for d in devs:
    by_rack.setdefault(d["rack"]["id"], []).append(d)

nodes, col = [], 0
for r in sorted(racks, key=lambda r: r["name"]):
    ds = by_rack.get(r["id"])
    if not ds:
        continue
    gid = "rack-%s" % r["id"]
    nodes.append({"id": gid, "type": "group",
        "position": {"x": (col % 6) * (W + 80), "y": (col // 6) * 900},
        "style": {"width": W + 40, "height": 60 + len(ds) * (H + 10)},
        "data": {"label": r["name"], "kind": "rack", "site": n(r["site"]), "location": n(r.get("location")),
                 "tags": [t["slug"] for t in r["tags"]]}})
    col += 1
    # parents must come before children in the array; highest U first
    for row, d in enumerate(sorted(ds, key=lambda d: -(d["position"] or 0))):
        nodes.append({"id": "device-%s" % d["id"], "type": "default",
            "parentId": gid, "extent": "parent",
            "position": {"x": 20, "y": 40 + row * (H + 10)},
            "data": {"label": d["name"], "kind": "device", "role": n(d["role"]),
                "status": n(d["status"], "value"), "site": n(d["site"]), "rack": r["name"],
                "rackId": r["id"], "rackTags": [t["slug"] for t in r["tags"]], "u": d["position"], "face": n(d["face"], "value"),
                "model": n(d["device_type"], "model"), "ip": n(d["primary_ip4"], "address"),
                "tags": [t["slug"] for t in d["tags"]], "netboxId": d["id"]}})

edges, external = [], 0
for c in cables:
    for ta in c["a_terminations"]:
        for tb in c["b_terminations"]:
            oa, ob = ta.get("object") or {}, tb.get("object") or {}
            a, b = (oa.get("device") or {}).get("id"), (ob.get("device") or {}).get("id")
            if a not in inset or b not in inset or a == b:
                external += 1
                continue
            pa, pb = oa.get("name"), ob.get("name")
            edges.append({"id": "cable-%s-%s-%s" % (c["id"], oa.get("id"), ob.get("id")),
                "source": "device-%s" % a, "target": "device-%s" % b,
                "label": c["label"] or c["description"] or "%s ↔ %s" % (pa, pb),
                "data": {"kind": "cable", "cableId": c["id"], "aPort": pa, "bPort": pb,
                    "aDesc": oa.get("description") or "", "bDesc": ob.get("description") or "",
                    "type": n(c["type"], "value"), "status": n(c["status"], "value"),
                    "color": c["color"], "length": c["length"],
                    "lengthUnit": n(c["length_unit"], "value"),
                    "tags": [t["slug"] for t in c["tags"]]}})

result = {"nodes": nodes, "edges": edges,
          "meta": {"scope": SITE, "rackTags": RACK_TAGS, "devices": len(devs), "cables": len(cables), "externalCables": external}}
```

Notes on the data shape:

- Group nodes (`type: "group"`) represent racks; devices use `parentId` and `extent: "parent"` so they move with their rack. React Flow requires every parent to appear before its children in `nodes`.
- Device `position` is relative to the rack group. Stack by rack unit, highest U first, to mirror the physical rack.
- Edge `source` and `target` are node ids (`device-<netbox id>`). Edges between devices in different racks are normal and are the interesting ones.
- Cables with one end outside the scope (another site, a circuit, a power feed) are counted in `externalCables` and not drawn. Tell the user; widen the scope if the picture looks incomplete.
- Devices with no cables still appear. Zero edges is valid.
- Devices not racked are out of scope for this skill. Mention how many exist if relevant (`get("dcim.device", filters={"site": SITE})` count minus the racked count).

## 4. End-to-end through patch panels

Patch panels are devices with front and rear ports, so the default (physical) edges show every hop: server to panel, panel to panel, panel to switch. For an end-to-end view, use each interface's resolved far end, which NetBox computes across pass-through ports:

```python
ifs = fetch_all("dcim.interface", {"device_id": list(inset), "cabled": True},
    ["id", "name", "description", "device", "link_peers",
     "connected_endpoints", "connected_endpoints_reachable"])
seen, paths = set(), []
for i in ifs:
    if not i.get("connected_endpoints_reachable"):
        continue
    for e in i.get("connected_endpoints") or []:
        a, b = i["device"]["id"], (e.get("device") or {}).get("id")
        key = tuple(sorted([i["id"], e["id"]]))
        if key in seen or b not in inset or a == b:
            continue
        seen.add(key)
        via = [(p.get("device") or {}).get("name") for p in i.get("link_peers") or []
               if (p.get("device") or {}).get("id") != b]
        paths.append({"id": "path-%s-%s" % key, "source": "device-%s" % a, "target": "device-%s" % b,
            "label": "%s ↔ %s" % (i["name"], e["name"]),
            "data": {"kind": "path", "aPort": i["name"], "bPort": e["name"], "via": via}})
```

Offer two modes and let the user choose. In physical mode, emit cable edges and keep the panels. In end-to-end mode, emit `path` edges and omit panel and other pass-through devices (filter them out by role) so the diagram shows endpoint to endpoint, with `data.via` naming the panels in between. Always set `data.kind` so the site can switch between them.

## 5. Write and validate

1. Write the document with `fs_write` to the site's data folder, for example `<project>/src/data/network/<scope>.json`. Compact JSON (no indentation) keeps it small. One file per shard.
2. Run `reactflow_validate` on each file: unique ids, numeric positions, every edge pointing at existing nodes. Fix the generator and regenerate rather than hand-editing.
3. Check ordering yourself, since the validator does not: rack group nodes precede their device nodes.
4. Report counts to the user: nodes, edges, external cables, shards.

If a payload is too large to return from `netbox_execute` in one piece, shard further (fewer racks, or a role filter) rather than splitting JSON by hand.

## 6. Make it filterable

A rack-wide diagram is noisy, so filtering is a requirement, not decoration. Every device node and cable edge carries the metadata above for that purpose. When you build or update the site component, provide at least:

- Filters on `role`, `rack`, `site`/`location`, device `status`, **rack tags**, device tags, cable tags, and cable `type`/`status`. Rack tags are the primary way to choose which racks appear: derive the tag list from the group nodes' `data.tags`, and selecting a tag keeps only racks carrying it (any-of by default, with an all-of option) along with their devices. Multi-select, defaulting to a sensible subset (for example switches and routers only), not everything.
- A search box on device name, IP, and port text.
- A focus mode: pick a device and show only it and its neighbours up to N hops (default 1 or 2), hiding all else.
- Toggles to show or hide edge labels (hide by default above a few dozen edges and show on hover or selection) and to switch between physical and end-to-end edges (`data.kind`).
- Hide nodes with no visible edges as an option, and always show counts ("42 of 239 devices").

Implement filtering as a pure function from the full `{nodes, edges}` plus a filter state to a filtered `{nodes, edges}`:

- Keep a rack group if it matches the active rack-tag filter, and drop every device whose `data.rackTags` does not. Keep a device if it matches every other active filter. Keep a rack group only if at least one of its devices is kept. Drop edges whose source or target was dropped.
- Never mutate the source JSON, and memoise the result so React Flow is not re-seeded on every render.
- Render with React Flow in a client-only wrapper (Docusaurus `BrowserOnly`) inside a fixed-height container, with `fitView` re-run after filters change. Use `onlyRenderVisibleElements` for large graphs.

## 7. Finish

Add or update the page and component, run `npm_install` if React Flow is missing (`packages: ["reactflow@11"]`, or match the project's version), run `docusaurus_build`, then commit on a branch and open a merge request via the `docs-mcp` skill. State the scope, mode, shard list and the date the data was pulled in the description and on the page.

## 8. Definition of done (check every item)

A previous run produced JSON and a table page but no diagram. Do not report success until all of these are true:

- The JSON is under the Docusaurus project folder (for example `site/src/components/<Name>/` or `site/static/`), not a repo-root `src/` outside it.
- It has `nodes` and, where cables exist, `edges`. Zero edges when the scope has cables means the cable step failed; investigate instead of shipping it.
- The scope in the JSON matches what you tell the user (racks, devices). Count them from the file, do not repeat NetBox totals from memory.
- The React Flow package is in `package.json`, and the component imports the JSON rather than duplicating it.
- The page is `.mdx`, imports the component and renders `<Component />`; confirm with `fs_search`.
- The component lives in `src/components/`, never `src/theme/`.
- `docusaurus_build` passes, and the summary lists the real file paths.

## Guidance

- The JSON is a snapshot; say so on the page and show the pulled date.
- Do not put NetBox URLs, tokens or internal addresses in public pages. `data.ip` and interface descriptions come from NetBox; remove or mask them if the site is public.
- Prefer deterministic output (sorted by name and id) so regenerated files produce small diffs.
- Check the NetBox schema when a field is missing (`netbox_search_schema`); the helper rejects unknown filters rather than ignoring them, so a rejected filter name is a prompt to look it up, not to drop the filter.

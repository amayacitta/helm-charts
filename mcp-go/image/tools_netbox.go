package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type jsonSrc struct {
	Path string `json:"path,omitempty" jsonschema:"workspace-relative path to a JSON file (e.g. one the agent saved earlier with fs_write)"`
	JSON string `json:"json,omitempty" jsonschema:"inline JSON text, e.g. a NetBox MCP response passed straight through"`
}

type inspectIn struct {
	jsonSrc
	MaxDepth int `json:"max_depth,omitempty" jsonschema:"how deep to describe the structure (default 4)"`
}
type topoIn struct {
	jsonSrc
	GroupBy    string `json:"group_by,omitempty" jsonschema:"column grouping: site (default), role, location, tenant or none"`
	OutputPath string `json:"output_path,omitempty" jsonschema:"if set, write {nodes, edges} JSON here, e.g. docs/src/data/topology.json"`
}

func (j jsonSrc) load(sb *Sandbox) (any, error) {
	var raw []byte
	switch {
	case j.JSON != "":
		raw = []byte(j.JSON)
	case j.Path != "":
		p, err := sb.Resolve(j.Path)
		if err != nil {
			return nil, err
		}
		if raw, err = os.ReadFile(p); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("provide either path or json")
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	return v, nil
}

func describe(v any, depth, max int, indent string, sb *strings.Builder) {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			c := t[k]
			switch cv := c.(type) {
			case map[string]any:
				fmt.Fprintf(sb, "%s%s: object (%d keys)\n", indent, k, len(cv))
				if depth < max {
					describe(cv, depth+1, max, indent+"  ", sb)
				}
			case []any:
				fmt.Fprintf(sb, "%s%s: array[%d]\n", indent, k, len(cv))
				if len(cv) > 0 && depth < max {
					describe(cv[0], depth+1, max, indent+"  [0] ", sb)
				}
			default:
				fmt.Fprintf(sb, "%s%s: %s = %s\n", indent, k, typeName(c), short(c))
			}
		}
	case []any:
		fmt.Fprintf(sb, "%sarray[%d]\n", indent, len(t))
		if len(t) > 0 && depth < max {
			describe(t[0], depth+1, max, indent+"  ", sb)
		}
	default:
		fmt.Fprintf(sb, "%s%s = %s\n", indent, typeName(v), short(v))
	}
}

func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "bool"
	}
	return "?"
}

func short(v any) string {
	s := fmt.Sprint(v)
	if len(s) > 60 {
		s = s[:57] + "..."
	}
	return s
}

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }

// label returns a display string for a NetBox nested object or plain value.
func label(v any) string {
	if m := asMap(v); m != nil {
		for _, k := range []string{"name", "display", "label", "value", "slug"} {
			if s, ok := m[k].(string); ok && s != "" {
				return s
			}
		}
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func idOf(v any) string {
	if m := asMap(v); m != nil {
		if f, ok := m["id"].(float64); ok {
			return fmt.Sprintf("%d", int64(f))
		}
	}
	return ""
}

// collect walks arbitrary NetBox responses ({"results":[...]}, bare arrays,
// or wrapper objects) and gathers device-like and cable-like objects.
func collect(v any, devices, cables *[]map[string]any) {
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			collect(e, devices, cables)
		}
	case map[string]any:
		_, hasA := t["a_terminations"]
		_, hasB := t["b_terminations"]
		_, hasDT := t["device_type"]
		switch {
		case hasA && hasB:
			*cables = append(*cables, t)
			return
		case hasDT && t["name"] != nil && idOf(t) != "":
			*devices = append(*devices, t)
			return
		}
		for _, c := range t {
			collect(c, devices, cables)
		}
	}
}

func terminationDevices(v any) []map[string]any {
	var out []map[string]any
	arr, _ := v.([]any)
	for _, t := range arr {
		obj := asMap(asMap(t)["object"])
		if d := asMap(obj["device"]); d != nil {
			out = append(out, map[string]any{"device": d, "port": obj["name"]})
		}
	}
	return out
}

func registerNetbox(s *mcp.Server, sb *Sandbox) {
	mcp.AddTool(s, &mcp.Tool{Name: "json_inspect",
		Description: "Describe the structure of a JSON document (file or inline): keys, types, array sizes, first-element shape. Use it to understand NetBox MCP output before deciding how to render it in the docs."},
		func(_ context.Context, _ *mcp.CallToolRequest, in inspectIn) (*mcp.CallToolResult, Result, error) {
			v, err := in.load(sb)
			if err != nil {
				return nil, Result{}, err
			}
			max := in.MaxDepth
			if max <= 0 {
				max = 4
			}
			var out strings.Builder
			describe(v, 0, max, "", &out)
			var d, c []map[string]any
			collect(v, &d, &c)
			fmt.Fprintf(&out, "\nNetBox objects detected: %d devices, %d cables (use netbox_to_reactflow to convert)\n", len(d), len(c))
			return text(out.String())
		})

	mcp.AddTool(s, &mcp.Tool{Name: "netbox_to_reactflow",
		Description: "Convert NetBox device and cable JSON (as returned by the NetBox MCP, inline or from a file) into React Flow {nodes, edges} JSON. Devices become nodes grouped into columns; cables become edges between devices. Optionally writes the result to a file in the docs repo."},
		func(_ context.Context, _ *mcp.CallToolRequest, in topoIn) (*mcp.CallToolResult, Result, error) {
			v, err := in.load(sb)
			if err != nil {
				return nil, Result{}, err
			}
			var devices, cables []map[string]any
			collect(v, &devices, &cables)
			if len(devices) == 0 {
				return nil, Result{}, fmt.Errorf("no NetBox devices found (objects need id, name and device_type)")
			}
			group := in.GroupBy
			if group == "" {
				group = "site"
			}
			groups := map[string][]map[string]any{}
			seen := map[string]bool{}
			for _, d := range devices {
				id := idOf(d)
				if seen[id] {
					continue
				}
				seen[id] = true
				g := "all"
				if group != "none" {
					if g = label(d[group]); g == "" {
						g = "unassigned"
					}
				}
				groups[g] = append(groups[g], d)
			}
			names := make([]string, 0, len(groups))
			for g := range groups {
				names = append(names, g)
			}
			sort.Strings(names)

			nodes := []map[string]any{}
			ids := map[string]bool{}
			for col, g := range names {
				ds := groups[g]
				sort.Slice(ds, func(i, j int) bool { return label(ds[i]["name"]) < label(ds[j]["name"]) })
				for row, d := range ds {
					id := "device-" + idOf(d)
					ids[id] = true
					data := map[string]any{
						"label": label(d["name"]), "role": label(d["role"]), "site": label(d["site"]),
						"status": label(d["status"]), "model": label(asMap(d["device_type"])["model"]),
						"group": g, "netboxId": d["id"],
					}
					if ip := label(asMap(d["primary_ip4"])["address"]); ip != "" {
						data["ip"] = ip
					} else if m := asMap(d["primary_ip4"]); m != nil {
						data["ip"], _ = m["address"].(string)
					}
					nodes = append(nodes, map[string]any{
						"id": id, "type": "default", "data": data,
						"position": map[string]any{"x": col * 300, "y": row * 110},
					})
				}
			}

			edges := []map[string]any{}
			skipped := 0
			for _, c := range cables {
				as, bs := terminationDevices(c["a_terminations"]), terminationDevices(c["b_terminations"])
				if len(as) == 0 || len(bs) == 0 {
					skipped++
					continue
				}
				for _, a := range as {
					for _, b := range bs {
						src, dst := "device-"+idOf(a["device"]), "device-"+idOf(b["device"])
						if !ids[src] || !ids[dst] || src == dst {
							skipped++
							continue
						}
						e := map[string]any{
							"id": fmt.Sprintf("cable-%s-%s-%s", idOf(c), src, dst), "source": src, "target": dst,
							"label": fmt.Sprintf("%v ↔ %v", a["port"], b["port"]),
						}
						edges = append(edges, e)
					}
				}
			}

			flow := map[string]any{"nodes": nodes, "edges": edges}
			b, _ := json.MarshalIndent(flow, "", "  ")
			summary := fmt.Sprintf("%d nodes, %d edges, %d cables skipped (endpoint not a device in this data), grouped by %s", len(nodes), len(edges), skipped, group)
			if in.OutputPath != "" {
				p, err := sb.ResolveWritable(in.OutputPath)
				if err != nil {
					return nil, Result{}, err
				}
				if err := os.MkdirAll(dirOf(p), 0o775); err != nil {
					return nil, Result{}, err
				}
				if err := os.WriteFile(p, append(b, '\n'), 0o664); err != nil {
					return nil, Result{}, err
				}
				return text(fmt.Sprintf("wrote %s: %s", in.OutputPath, summary))
			}
			if len(b) > 32*1024 {
				return text(summary + "\n(output too large to inline; set output_path)")
			}
			return text(summary + "\n" + string(b))
		})
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func dirOf(p string) string { return filepath.Dir(p) }

type docsListIn struct {
	Dir string `json:"dir,omitempty" jsonschema:"directory to scan (default: docs/docs inside the docs repo)"`
}

func frontMatter(src string) map[string]string {
	fm := map[string]string{}
	if !strings.HasPrefix(src, "---\n") {
		return fm
	}
	end := strings.Index(src[4:], "\n---")
	if end < 0 {
		return fm
	}
	for _, l := range strings.Split(src[4:4+end], "\n") {
		if k, v, ok := strings.Cut(l, ":"); ok {
			fm[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return fm
}

func registerDocs(s *mcp.Server, sb *Sandbox) {
	mcp.AddTool(s, &mcp.Tool{Name: "docs_list_pages", Description: "List Markdown/MDX pages with their front matter (title, id, sidebar_position) and flag pages that lack a title."},
		func(_ context.Context, _ *mcp.CallToolRequest, in docsListIn) (*mcp.CallToolResult, Result, error) {
			d := in.Dir
			if d == "" {
				d = filepath.Join(sb.DefaultRepo, "docs")
			}
			root, err := sb.Resolve(d)
			if err != nil {
				return nil, Result{}, err
			}
			var out []string
			filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if e.IsDir() && skipDirs[e.Name()] {
					return filepath.SkipDir
				}
				if e.IsDir() || (!strings.HasSuffix(p, ".md") && !strings.HasSuffix(p, ".mdx")) {
					return nil
				}
				b, _ := os.ReadFile(p)
				fm := frontMatter(string(b))
				line := sb.Rel(p)
				if t := fm["title"]; t != "" {
					line += "  title=" + t
				} else {
					line += "  (no title in front matter)"
				}
				for _, k := range []string{"id", "sidebar_position", "slug"} {
					if fm[k] != "" {
						line += fmt.Sprintf("  %s=%s", k, fm[k])
					}
				}
				out = append(out, line)
				return nil
			})
			return text(strings.Join(out, "\n"))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "reactflow_validate",
		Description: "Validate a React Flow JSON file ({nodes, edges}): unique ids, numeric positions, and edges that reference existing nodes. Run after generating or editing topology data."},
		func(_ context.Context, _ *mcp.CallToolRequest, in jsonSrc) (*mcp.CallToolResult, Result, error) {
			v, err := in.load(sb)
			if err != nil {
				return nil, Result{}, err
			}
			m := asMap(v)
			nodes, _ := m["nodes"].([]any)
			edges, _ := m["edges"].([]any)
			var problems []string
			if m == nil || m["nodes"] == nil {
				problems = append(problems, "missing top-level \"nodes\" array")
			}
			ids := map[string]bool{}
			for i, n := range nodes {
				nm := asMap(n)
				id, _ := nm["id"].(string)
				switch {
				case id == "":
					problems = append(problems, fmt.Sprintf("nodes[%d]: missing id", i))
				case ids[id]:
					problems = append(problems, fmt.Sprintf("nodes[%d]: duplicate id %q", i, id))
				}
				ids[id] = true
				pos := asMap(nm["position"])
				_, okx := pos["x"].(float64)
				_, oky := pos["y"].(float64)
				if !okx || !oky {
					problems = append(problems, fmt.Sprintf("nodes[%d] (%s): position.x/y must be numbers", i, id))
				}
			}
			eids := map[string]bool{}
			for i, e := range edges {
				em := asMap(e)
				id, _ := em["id"].(string)
				src, _ := em["source"].(string)
				dst, _ := em["target"].(string)
				if id == "" || eids[id] {
					problems = append(problems, fmt.Sprintf("edges[%d]: missing or duplicate id %q", i, id))
				}
				eids[id] = true
				if !ids[src] || !ids[dst] {
					problems = append(problems, fmt.Sprintf("edges[%d] (%s): source %q or target %q is not a node", i, id, src, dst))
				}
			}
			if len(problems) > 0 {
				return nil, Result{}, fmt.Errorf("%d problem(s):\n%s", len(problems), strings.Join(problems, "\n"))
			}
			b, _ := json.Marshal(map[string]int{"nodes": len(nodes), "edges": len(edges)})
			return text("valid " + string(b))
		})
}

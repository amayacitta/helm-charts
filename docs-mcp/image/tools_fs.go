package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxReadBytes = 1 << 20

var skipDirs = map[string]bool{".git": true, "node_modules": true, "build": true, ".docusaurus": true}

type listIn struct {
	Path      string `json:"path,omitempty" jsonschema:"directory relative to the workspace (default: workspace root)"`
	Recursive bool   `json:"recursive,omitempty" jsonschema:"list recursively (skips .git, node_modules, build, .docusaurus)"`
}
type readIn struct {
	Path   string `json:"path" jsonschema:"file path relative to the workspace"`
	Offset int    `json:"offset,omitempty" jsonschema:"1-based first line to return"`
	Limit  int    `json:"limit,omitempty" jsonschema:"maximum number of lines to return"`
}
type writeIn struct {
	Path    string `json:"path" jsonschema:"file path relative to the workspace; parent directories are created"`
	Content string `json:"content" jsonschema:"complete file content"`
}
type editIn struct {
	Path       string `json:"path"`
	OldString  string `json:"old_string" jsonschema:"exact text to replace"`
	NewString  string `json:"new_string"`
	ReplaceAll bool   `json:"replace_all,omitempty" jsonschema:"replace every occurrence; otherwise old_string must be unique"`
}
type pathIn struct {
	Path string `json:"path"`
}
type moveIn struct {
	From string `json:"from"`
	To   string `json:"to"`
}
type searchIn struct {
	Pattern string `json:"pattern" jsonschema:"regular expression (Go RE2 syntax)"`
	Path    string `json:"path,omitempty" jsonschema:"directory or file to search (default: workspace root)"`
	Include string `json:"include,omitempty" jsonschema:"glob matched against file names, e.g. *.md"`
	Limit   int    `json:"limit,omitempty" jsonschema:"max matches (default 100)"`
}

func text(s string) (*mcp.CallToolResult, Result, error) { return nil, Result{Output: s}, nil }

func registerFS(s *mcp.Server, sb *Sandbox) {
	mcp.AddTool(s, &mcp.Tool{Name: "fs_list", Description: "List files and directories inside the workspace."},
		func(_ context.Context, _ *mcp.CallToolRequest, in listIn) (*mcp.CallToolResult, Result, error) {
			dir, err := sb.Resolve(in.Path)
			if err != nil {
				return nil, Result{}, err
			}
			var lines []string
			if in.Recursive {
				filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
					if err != nil || p == dir {
						return nil
					}
					if d.IsDir() && skipDirs[d.Name()] {
						return filepath.SkipDir
					}
					n := sb.Rel(p)
					if d.IsDir() {
						n += "/"
					}
					lines = append(lines, n)
					if len(lines) >= 2000 {
						return filepath.SkipAll
					}
					return nil
				})
			} else {
				es, err := os.ReadDir(dir)
				if err != nil {
					return nil, Result{}, err
				}
				for _, e := range es {
					n := sb.Rel(filepath.Join(dir, e.Name()))
					if e.IsDir() {
						n += "/"
					}
					lines = append(lines, n)
				}
			}
			return text(strings.Join(lines, "\n"))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "fs_read", Description: "Read a text file (max 1 MiB) with line numbers."},
		func(_ context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, Result, error) {
			p, err := sb.Resolve(in.Path)
			if err != nil {
				return nil, Result{}, err
			}
			st, err := os.Stat(p)
			if err != nil {
				return nil, Result{}, err
			}
			if st.IsDir() || st.Size() > maxReadBytes {
				return nil, Result{}, fmt.Errorf("%s is a directory or larger than %d bytes", in.Path, maxReadBytes)
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, Result{}, err
			}
			lines := strings.Split(string(b), "\n")
			start := 0
			if in.Offset > 1 {
				start = in.Offset - 1
			}
			if start > len(lines) {
				start = len(lines)
			}
			end := len(lines)
			if in.Limit > 0 && start+in.Limit < end {
				end = start + in.Limit
			}
			var sbd strings.Builder
			for i := start; i < end; i++ {
				fmt.Fprintf(&sbd, "%d: %s\n", i+1, lines[i])
			}
			return text(sbd.String())
		})

	mcp.AddTool(s, &mcp.Tool{Name: "fs_write", Description: "Create or overwrite a file. Parent directories are created."},
		func(_ context.Context, _ *mcp.CallToolRequest, in writeIn) (*mcp.CallToolResult, Result, error) {
			p, err := sb.ResolveWritable(in.Path)
			if err != nil {
				return nil, Result{}, err
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o775); err != nil {
				return nil, Result{}, err
			}
			if err := os.WriteFile(p, []byte(in.Content), 0o664); err != nil {
				return nil, Result{}, err
			}
			return text(fmt.Sprintf("wrote %d bytes to %s", len(in.Content), in.Path))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "fs_edit", Description: "Replace exact text in an existing file."},
		func(_ context.Context, _ *mcp.CallToolRequest, in editIn) (*mcp.CallToolResult, Result, error) {
			p, err := sb.ResolveWritable(in.Path)
			if err != nil {
				return nil, Result{}, err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, Result{}, err
			}
			src := string(b)
			n := strings.Count(src, in.OldString)
			switch {
			case in.OldString == "" || in.OldString == in.NewString:
				return nil, Result{}, fmt.Errorf("old_string must be non-empty and differ from new_string")
			case n == 0:
				return nil, Result{}, fmt.Errorf("old_string not found")
			case n > 1 && !in.ReplaceAll:
				return nil, Result{}, fmt.Errorf("old_string matches %d places; add context or set replace_all", n)
			}
			src = strings.ReplaceAll(src, in.OldString, in.NewString)
			if err := os.WriteFile(p, []byte(src), 0o664); err != nil {
				return nil, Result{}, err
			}
			return text(fmt.Sprintf("replaced %d occurrence(s) in %s", n, in.Path))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "fs_mkdir", Description: "Create a directory (and parents)."},
		func(_ context.Context, _ *mcp.CallToolRequest, in pathIn) (*mcp.CallToolResult, Result, error) {
			p, err := sb.ResolveWritable(in.Path)
			if err != nil {
				return nil, Result{}, err
			}
			if err := os.MkdirAll(p, 0o775); err != nil {
				return nil, Result{}, err
			}
			return text("created " + in.Path)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "fs_move", Description: "Move or rename a file or directory."},
		func(_ context.Context, _ *mcp.CallToolRequest, in moveIn) (*mcp.CallToolResult, Result, error) {
			from, err := sb.ResolveWritable(in.From)
			if err != nil {
				return nil, Result{}, err
			}
			to, err := sb.ResolveWritable(in.To)
			if err != nil {
				return nil, Result{}, err
			}
			if err := os.MkdirAll(filepath.Dir(to), 0o775); err != nil {
				return nil, Result{}, err
			}
			if err := os.Rename(from, to); err != nil {
				return nil, Result{}, err
			}
			return text(fmt.Sprintf("moved %s -> %s", in.From, in.To))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "fs_delete", Description: "Delete a file or directory (recursive). The workspace root cannot be deleted."},
		func(_ context.Context, _ *mcp.CallToolRequest, in pathIn) (*mcp.CallToolResult, Result, error) {
			p, err := sb.ResolveWritable(in.Path)
			if err != nil {
				return nil, Result{}, err
			}
			if p == sb.RealRoot {
				return nil, Result{}, fmt.Errorf("refusing to delete the workspace root")
			}
			if err := os.RemoveAll(p); err != nil {
				return nil, Result{}, err
			}
			return text("deleted " + in.Path)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "fs_search", Description: "Search file contents with a regular expression."},
		func(_ context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, Result, error) {
			re, err := regexp.Compile(in.Pattern)
			if err != nil {
				return nil, Result{}, err
			}
			root, err := sb.Resolve(in.Path)
			if err != nil {
				return nil, Result{}, err
			}
			limit := in.Limit
			if limit <= 0 {
				limit = 100
			}
			var out []string
			filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if d.IsDir() {
					if p != root && skipDirs[d.Name()] {
						return filepath.SkipDir
					}
					return nil
				}
				if in.Include != "" {
					if ok, _ := filepath.Match(in.Include, d.Name()); !ok {
						return nil
					}
				}
				if info, err := d.Info(); err != nil || info.Size() > maxReadBytes || !info.Mode().IsRegular() {
					return nil
				}
				b, err := os.ReadFile(p)
				if err != nil || strings.IndexByte(string(b[:min(len(b), 512)]), 0) >= 0 {
					return nil
				}
				for i, l := range strings.Split(string(b), "\n") {
					if re.MatchString(l) {
						out = append(out, fmt.Sprintf("%s:%d: %s", sb.Rel(p), i+1, strings.TrimSpace(l)))
						if len(out) >= limit {
							return filepath.SkipAll
						}
					}
				}
				return nil
			})
			sort.Strings(out)
			return text(strings.Join(out, "\n"))
		})
}

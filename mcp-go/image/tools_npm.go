package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var pkgRe = regexp.MustCompile(`^(@[a-z0-9._-]+/)?[a-z0-9._-]+(@[A-Za-z0-9._^~<>=*-]+)?$`)

type npmInstallIn struct {
	Dir        string   `json:"dir,omitempty" jsonschema:"project directory relative to the workspace (default: the docs repo)"`
	Packages   []string `json:"packages,omitempty" jsonschema:"packages to add, e.g. reactflow@11 ; empty installs from package.json (npm ci when a lockfile exists)"`
	Dev        bool     `json:"dev,omitempty" jsonschema:"save as devDependency when adding packages"`
	RunScripts bool     `json:"run_scripts,omitempty" jsonschema:"run dependency lifecycle scripts (preinstall/postinstall). Off by default because they execute arbitrary package code; enable only if a build fails for lack of one"`
}
type npmRunIn struct {
	Dir    string   `json:"dir,omitempty"`
	Script string   `json:"script" jsonschema:"script name defined in package.json, e.g. build, start, lint, typecheck"`
	Args   []string `json:"args,omitempty" jsonschema:"extra arguments passed after --"`
}
type dirIn struct {
	Dir string `json:"dir,omitempty"`
}

func registerNPM(s *mcp.Server, sb *Sandbox) {
	scripts := func(dir string) (map[string]string, error) {
		b, err := os.ReadFile(filepath.Join(dir, "package.json"))
		if err != nil {
			return nil, err
		}
		var pj struct {
			Scripts map[string]string `json:"scripts"`
		}
		return pj.Scripts, json.Unmarshal(b, &pj)
	}
	ignore := func(in npmInstallIn) []string {
		if in.RunScripts {
			return nil
		}
		return []string{"--ignore-scripts"}
	}
	run := func(ctx context.Context, dir string, d time.Duration, args ...string) (*mcp.CallToolResult, Result, error) {
		out, err := sb.Run(ctx, dir, d, false, "npm", args...)
		if err != nil {
			return nil, Result{}, fmt.Errorf("%w\n%s", err, out)
		}
		return text(out)
	}

	mcp.AddTool(s, &mcp.Tool{Name: "npm_scripts", Description: "List the scripts defined in package.json."},
		func(_ context.Context, _ *mcp.CallToolRequest, in dirIn) (*mcp.CallToolResult, Result, error) {
			dir, err := sb.repoDir(in.Dir)
			if err != nil {
				return nil, Result{}, err
			}
			sc, err := scripts(dir)
			if err != nil {
				return nil, Result{}, err
			}
			var l []string
			for k, v := range sc {
				l = append(l, k+": "+v)
			}
			sort.Strings(l)
			return text(strings.Join(l, "\n"))
		})
	mcp.AddTool(s, &mcp.Tool{Name: "npm_install", Description: "Install dependencies (npm ci / npm install) or add specific packages."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in npmInstallIn) (*mcp.CallToolResult, Result, error) {
			dir, err := sb.repoDir(in.Dir)
			if err != nil {
				return nil, Result{}, err
			}
			if len(in.Packages) == 0 {
				if _, err := os.Stat(filepath.Join(dir, "package-lock.json")); err == nil {
					return run(ctx, dir, 15*time.Minute, append([]string{"ci"}, ignore(in)...)...)
				}
				return run(ctx, dir, 15*time.Minute, append([]string{"install"}, ignore(in)...)...)
			}
			args := append([]string{"install"}, ignore(in)...)
			if in.Dev {
				args = append(args, "--save-dev")
			}
			for _, p := range in.Packages {
				if !pkgRe.MatchString(p) {
					return nil, Result{}, fmt.Errorf("invalid package spec %q (registry names with optional version only)", p)
				}
			}
			return run(ctx, dir, 15*time.Minute, append(append(args, "--"), in.Packages...)...)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "npm_run", Description: "Run a script defined in package.json (build, lint, typecheck, ...). Long-running servers such as start are not supported; use build to validate changes."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in npmRunIn) (*mcp.CallToolResult, Result, error) {
			dir, err := sb.repoDir(in.Dir)
			if err != nil {
				return nil, Result{}, err
			}
			sc, err := scripts(dir)
			if err != nil {
				return nil, Result{}, err
			}
			if _, ok := sc[in.Script]; !ok {
				return nil, Result{}, fmt.Errorf("script %q not found in package.json", in.Script)
			}
			args := []string{"run", in.Script}
			if len(in.Args) > 0 {
				args = append(append(args, "--"), in.Args...)
			}
			return run(ctx, dir, 20*time.Minute, args...)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "docusaurus_build", Description: "Run the Docusaurus production build (npm run build). Broken links, MDX errors and bad React Flow imports fail the build, so run this before committing."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in dirIn) (*mcp.CallToolResult, Result, error) {
			dir, err := sb.repoDir(in.Dir)
			if err != nil {
				return nil, Result{}, err
			}
			if _, err := os.Stat(filepath.Join(dir, "node_modules")); err != nil {
				return nil, Result{}, fmt.Errorf("node_modules missing; run npm_install first")
			}
			return run(ctx, dir, 20*time.Minute, "run", "build")
		})
}

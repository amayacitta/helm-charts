package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Config struct {
	GitName, GitEmail, RepoURL, Branch, APIURL, GitLabAPI string
}

const gitTimeout = 5 * time.Minute

// apiClient never follows redirects: Go only strips the Authorization header on
// cross-host redirects, not custom ones such as PRIVATE-TOKEN.
var apiClient = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func mustHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func bootstrap(ctx context.Context, sb *Sandbox, c Config) error {
	for _, kv := range [][2]string{
		{"user.name", c.GitName}, {"user.email", c.GitEmail},
		{"safe.directory", "*"}, {"init.defaultBranch", "main"}, {"pull.ff", "only"},
	} {
		if _, err := sb.Run(ctx, sb.Root, 30*time.Second, false, "git", "config", "--global", kv[0], kv[1]); err != nil {
			return err
		}
	}
	if c.RepoURL == "" {
		return nil
	}
	dir, err := sb.repoDir("")
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return nil
	}
	_, err = cloneInto(ctx, sb, c.RepoURL, dir, c.Branch)
	return err
}

func cloneInto(ctx context.Context, sb *Sandbox, repoURL, dir, branch string) (string, error) {
	if !strings.HasPrefix(repoURL, "https://") {
		return "", fmt.Errorf("only https:// repository URLs are allowed")
	}
	args := []string{"clone"}
	if branch != "" {
		if err := validRef(branch); err != nil {
			return "", err
		}
		args = append(args, "--branch", branch)
	}
	args = append(args, "--", repoURL, dir)
	return sb.Run(ctx, sb.Root, gitTimeout, true, "git", args...)
}

type repoIn struct {
	Repo string `json:"repo,omitempty" jsonschema:"repository directory relative to the workspace (default: the configured docs repo)"`
}
type cloneIn struct {
	URL    string `json:"url,omitempty" jsonschema:"https clone URL (default: configured REPO_URL)"`
	Dir    string `json:"dir,omitempty" jsonschema:"target directory relative to the workspace (default: the configured docs repo dir)"`
	Branch string `json:"branch,omitempty"`
}
type diffIn struct {
	Repo   string `json:"repo,omitempty"`
	Staged bool   `json:"staged,omitempty"`
	Path   string `json:"path,omitempty" jsonschema:"limit the diff to this path inside the repo"`
}
type logIn struct {
	Repo string `json:"repo,omitempty"`
	N    int    `json:"n,omitempty" jsonschema:"number of commits (default 10, max 100)"`
}
type branchIn struct {
	Repo   string `json:"repo,omitempty"`
	Action string `json:"action" jsonschema:"one of: list, create, checkout"`
	Name   string `json:"name,omitempty"`
	From   string `json:"from,omitempty" jsonschema:"start point for create (default: current HEAD)"`
}
type commitIn struct {
	Repo    string   `json:"repo,omitempty"`
	Message string   `json:"message" jsonschema:"commit message"`
	Paths   []string `json:"paths,omitempty" jsonschema:"paths inside the repo to stage (default: all changes)"`
}
type showIn struct {
	Repo string `json:"repo,omitempty"`
	Rev  string `json:"rev,omitempty" jsonschema:"commit, branch or tag (default HEAD)"`
}
type restoreIn struct {
	Repo  string   `json:"repo,omitempty"`
	Paths []string `json:"paths"`
}
type mergeIn struct {
	Repo   string `json:"repo,omitempty"`
	Branch string `json:"branch" jsonschema:"branch to merge into the current one, e.g. origin/main"`
}
type pushIn struct {
	Repo   string `json:"repo,omitempty"`
	Branch string `json:"branch,omitempty" jsonschema:"branch to push (default: current branch); protected branches are refused"`
}
type prIn struct {
	Repo  string `json:"repo,omitempty"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	Head  string `json:"head,omitempty" jsonschema:"source branch (default: current branch)"`
	Base  string `json:"base,omitempty" jsonschema:"target branch (default: main)"`
	Draft bool   `json:"draft,omitempty"`
}

func registerGit(s *mcp.Server, sb *Sandbox, cfg Config) {
	git := func(ctx context.Context, repo string, net bool, args ...string) (*mcp.CallToolResult, Result, error) {
		dir, err := sb.repoDir(repo)
		if err != nil {
			return nil, Result{}, err
		}
		out, err := sb.Run(ctx, dir, gitTimeout, net, "git", args...)
		if err != nil {
			return nil, Result{}, fmt.Errorf("%w\n%s", err, out)
		}
		if strings.TrimSpace(out) == "" {
			out = "ok"
		}
		return text(out)
	}
	current := func(ctx context.Context, repo string) (string, error) {
		dir, err := sb.repoDir(repo)
		if err != nil {
			return "", err
		}
		out, err := sb.Run(ctx, dir, 30*time.Second, false, "git", "rev-parse", "--abbrev-ref", "HEAD")
		return strings.TrimSpace(out), err
	}

	mcp.AddTool(s, &mcp.Tool{Name: "git_clone", Description: "Clone a repository into the workspace (https only)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in cloneIn) (*mcp.CallToolResult, Result, error) {
			u := in.URL
			if u == "" {
				u = cfg.RepoURL
			}
			dir, err := sb.repoDir(in.Dir)
			if err != nil {
				return nil, Result{}, err
			}
			out, err := cloneInto(ctx, sb, u, dir, in.Branch)
			if err != nil {
				return nil, Result{}, fmt.Errorf("%w\n%s", err, out)
			}
			return text("cloned into " + sb.Rel(dir))
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_status", Description: "Show branch and working tree status."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in repoIn) (*mcp.CallToolResult, Result, error) {
			return git(ctx, in.Repo, false, "status", "--short", "--branch")
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_diff", Description: "Show unstaged or staged changes."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in diffIn) (*mcp.CallToolResult, Result, error) {
			args := []string{"diff", "--no-color"}
			if in.Staged {
				args = append(args, "--staged")
			}
			if in.Path != "" {
				args = append(args, "--", in.Path)
			}
			return git(ctx, in.Repo, false, args...)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_log", Description: "Show recent commits."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in logIn) (*mcp.CallToolResult, Result, error) {
			n := in.N
			if n <= 0 || n > 100 {
				n = 10
			}
			return git(ctx, in.Repo, false, "log", fmt.Sprintf("-n%d", n), "--date=short", "--pretty=format:%h %ad %an %s")
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_branch", Description: "List, create, or check out branches."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in branchIn) (*mcp.CallToolResult, Result, error) {
			switch in.Action {
			case "list":
				return git(ctx, in.Repo, false, "branch", "--all", "--verbose")
			case "create":
				if err := validRef(in.Name); err != nil {
					return nil, Result{}, err
				}
				args := []string{"checkout", "-b", in.Name}
				if in.From != "" {
					if err := validRef(in.From); err != nil {
						return nil, Result{}, err
					}
					args = append(args, in.From)
				}
				return git(ctx, in.Repo, false, args...)
			case "checkout":
				if err := validRef(in.Name); err != nil {
					return nil, Result{}, err
				}
				return git(ctx, in.Repo, false, "checkout", in.Name, "--")
			}
			return nil, Result{}, fmt.Errorf("action must be list, create or checkout")
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_pull", Description: "Fetch and fast-forward the current branch."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in repoIn) (*mcp.CallToolResult, Result, error) {
			return git(ctx, in.Repo, true, "pull", "--ff-only")
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_commit", Description: "Stage changes and create a commit."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in commitIn) (*mcp.CallToolResult, Result, error) {
			if strings.TrimSpace(in.Message) == "" {
				return nil, Result{}, fmt.Errorf("message is required")
			}
			add := []string{"add"}
			if len(in.Paths) == 0 {
				add = append(add, "-A")
			} else {
				add = append(add, "--")
				add = append(add, in.Paths...)
			}
			if _, _, err := git(ctx, in.Repo, false, add...); err != nil {
				return nil, Result{}, err
			}
			return git(ctx, in.Repo, false, "commit", "-m", in.Message)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_push", Description: "Push a branch to origin. Never force-pushes; protected branches (main, master by default) are refused so changes go through a pull request."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in pushIn) (*mcp.CallToolResult, Result, error) {
			b := in.Branch
			if b == "" {
				var err error
				if b, err = current(ctx, in.Repo); err != nil {
					return nil, Result{}, err
				}
			}
			if err := validRef(b); err != nil {
				return nil, Result{}, err
			}
			for _, p := range sb.Protected {
				if strings.TrimSpace(p) == b {
					return nil, Result{}, fmt.Errorf("branch %q is protected; push a feature branch and open a pull request", b)
				}
			}
			return git(ctx, in.Repo, true, "push", "--set-upstream", "origin", b)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "github_create_pr", Description: "Open a GitHub pull request for a pushed branch."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in prIn) (*mcp.CallToolResult, Result, error) {
			if sb.GitToken == "" {
				return nil, Result{}, fmt.Errorf("no GIT_TOKEN configured")
			}
			dir, err := sb.repoDir(in.Repo)
			if err != nil {
				return nil, Result{}, err
			}
			remote, err := sb.Run(ctx, dir, 30*time.Second, false, "git", "remote", "get-url", "origin")
			if err != nil {
				return nil, Result{}, err
			}
			u, err := url.Parse(strings.TrimSpace(remote))
			if err != nil {
				return nil, Result{}, err
			}
			slug := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
			head, base := in.Head, in.Base
			if head == "" {
				if head, err = current(ctx, in.Repo); err != nil {
					return nil, Result{}, err
				}
			}
			if base == "" {
				base = "main"
			}
			body, _ := json.Marshal(map[string]any{"title": in.Title, "body": in.Body, "head": head, "base": base, "draft": in.Draft})
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, cfg.APIURL+"/repos/"+slug+"/pulls", bytes.NewReader(body))
			if !sb.HostAllowed(mustHost(cfg.APIURL)) {
				return nil, Result{}, fmt.Errorf("GitHub API host is not in the allowed host list; refusing to send the token")
			}
			req.Header.Set("Authorization", "Bearer "+sb.GitToken)
			req.Header.Set("Accept", "application/vnd.github+json")
			resp, err := apiClient.Do(req)
			if err != nil {
				return nil, Result{}, err
			}
			defer resp.Body.Close()
			var r struct {
				HTMLURL string `json:"html_url"`
				Message string `json:"message"`
			}
			json.NewDecoder(resp.Body).Decode(&r)
			if resp.StatusCode >= 300 {
				return nil, Result{}, fmt.Errorf("github: %s %s", resp.Status, r.Message)
			}
			return text("created " + r.HTMLURL)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "git_fetch", Description: "Fetch from origin (with prune) without changing the working tree."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in repoIn) (*mcp.CallToolResult, Result, error) {
			return git(ctx, in.Repo, true, "fetch", "--prune", "origin")
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_show", Description: "Show a commit (message and diff)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in showIn) (*mcp.CallToolResult, Result, error) {
			rev := in.Rev
			if rev == "" {
				rev = "HEAD"
			}
			if err := validRef(rev); err != nil {
				return nil, Result{}, err
			}
			return git(ctx, in.Repo, false, "show", "--no-color", "--stat", "--patch", rev, "--")
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_restore", Description: "Discard uncommitted changes to the given paths (restores them from HEAD, and unstages them)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in restoreIn) (*mcp.CallToolResult, Result, error) {
			if len(in.Paths) == 0 {
				return nil, Result{}, fmt.Errorf("paths is required")
			}
			return git(ctx, in.Repo, false, append([]string{"restore", "--staged", "--worktree", "--"}, in.Paths...)...)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_merge", Description: "Merge another branch (e.g. origin/main) into the current branch, fast-forward or a merge commit. Aborts automatically on conflict, leaving the tree clean."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in mergeIn) (*mcp.CallToolResult, Result, error) {
			if err := validRef(in.Branch); err != nil {
				return nil, Result{}, err
			}
			res, out, err := git(ctx, in.Repo, false, "merge", "--no-edit", in.Branch)
			if err != nil {
				git(ctx, in.Repo, false, "merge", "--abort")
				return nil, Result{}, fmt.Errorf("merge failed and was aborted: %w", err)
			}
			return res, out, nil
		})
}

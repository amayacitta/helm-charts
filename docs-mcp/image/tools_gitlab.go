package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type glProject struct {
	api  string // e.g. https://gitlab.com/api/v4
	path string // group/subgroup/project
}

type mrCreateIn struct {
	Repo         string   `json:"repo,omitempty"`
	Title        string   `json:"title"`
	Description  string   `json:"description,omitempty"`
	SourceBranch string   `json:"source_branch,omitempty" jsonschema:"default: current branch (must already be pushed)"`
	TargetBranch string   `json:"target_branch,omitempty" jsonschema:"default: main"`
	Draft        bool     `json:"draft,omitempty"`
	Squash       bool     `json:"squash,omitempty"`
	RemoveSource bool     `json:"remove_source_branch,omitempty"`
	Labels       []string `json:"labels,omitempty"`
	Reviewers    []string `json:"reviewers,omitempty" jsonschema:"GitLab usernames to request a review from"`
}
type mrListIn struct {
	Repo         string `json:"repo,omitempty"`
	State        string `json:"state,omitempty" jsonschema:"opened (default), merged, closed or all"`
	SourceBranch string `json:"source_branch,omitempty"`
	Limit        int    `json:"limit,omitempty" jsonschema:"default 20, max 100"`
}
type mrRefIn struct {
	Repo string `json:"repo,omitempty"`
	IID  int    `json:"iid" jsonschema:"merge request number (the !N)"`
}
type mrCommentIn struct {
	Repo string `json:"repo,omitempty"`
	IID  int    `json:"iid"`
	Body string `json:"body"`
}
type pipelinesIn struct {
	Repo string `json:"repo,omitempty"`
	Ref  string `json:"ref,omitempty" jsonschema:"branch or tag (default: current branch)"`
}
type jobLogIn struct {
	Repo  string `json:"repo,omitempty"`
	JobID int    `json:"job_id"`
}

func registerGitLab(s *mcp.Server, sb *Sandbox, cfg Config) {
	project := func(ctx context.Context, repo string) (*glProject, error) {
		dir, err := sb.repoDir(repo)
		if err != nil {
			return nil, err
		}
		remote, err := sb.Run(ctx, dir, 30*time.Second, false, "git", "remote", "get-url", "origin")
		if err != nil {
			return nil, err
		}
		u, err := url.Parse(strings.TrimSpace(remote))
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("origin must be an https URL, got %q", strings.TrimSpace(remote))
		}
		if !sb.HostAllowed(u.Hostname()) {
			return nil, fmt.Errorf("origin host %q is not in the allowed host list; refusing to send the token", u.Hostname())
		}
		api := cfg.GitLabAPI
		if api == "" {
			api = "https://" + u.Host + "/api/v4"
		}
		return &glProject{api: strings.TrimRight(api, "/"), path: strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")}, nil
	}
	current := func(ctx context.Context, repo string) (string, error) {
		dir, err := sb.repoDir(repo)
		if err != nil {
			return "", err
		}
		out, err := sb.Run(ctx, dir, 30*time.Second, false, "git", "rev-parse", "--abbrev-ref", "HEAD")
		return strings.TrimSpace(out), err
	}
	// request performs an authenticated GitLab API request; path is relative to the API root.
	request := func(ctx context.Context, p *glProject, method, path string, body any, out any) error {
		if sb.GitToken == "" {
			return fmt.Errorf("no GIT_TOKEN configured")
		}
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, p.api+path, rd)
		if err != nil {
			return err
		}
		req.Header.Set("PRIVATE-TOKEN", sb.GitToken)
		req.Header.Set("Content-Type", "application/json")
		resp, err := apiClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if resp.StatusCode >= 300 {
			return fmt.Errorf("gitlab: %s: %s", resp.Status, sb.truncate(string(raw)))
		}
		if out == nil {
			return nil
		}
		if s, ok := out.(*string); ok {
			*s = string(raw)
			return nil
		}
		return json.Unmarshal(raw, out)
	}
	// call is request with sub relative to /projects/:id.
	call := func(ctx context.Context, p *glProject, method, sub string, body any, out any) error {
		return request(ctx, p, method, "/projects/"+url.PathEscape(p.path)+sub, body, out)
	}
	userIDs := func(ctx context.Context, p *glProject, names []string) ([]int, error) {
		var ids []int
		for _, name := range names {
			name = strings.TrimPrefix(strings.TrimSpace(name), "@")
			var users []struct {
				ID int `json:"id"`
			}
			if err := request(ctx, p, "GET", "/users?username="+url.QueryEscape(name), nil, &users); err != nil {
				return nil, err
			}
			if len(users) == 0 {
				return nil, fmt.Errorf("gitlab: no user with username %q", name)
			}
			ids = append(ids, users[0].ID)
		}
		return ids, nil
	}

	type mr struct {
		IID          int    `json:"iid"`
		Title        string `json:"title"`
		State        string `json:"state"`
		WebURL       string `json:"web_url"`
		SourceBranch string `json:"source_branch"`
		TargetBranch string `json:"target_branch"`
		MergeStatus  string `json:"detailed_merge_status"`
		HasConflicts bool   `json:"has_conflicts"`
		Draft        bool   `json:"draft"`
		Reviewers    []struct {
			Username string `json:"username"`
		} `json:"reviewers"`
		Pipeline *struct {
			ID     int    `json:"id"`
			Status string `json:"status"`
			WebURL string `json:"web_url"`
		} `json:"head_pipeline"`
	}
	line := func(m mr) string {
		l := fmt.Sprintf("!%d [%s] %s (%s -> %s) %s", m.IID, m.State, m.Title, m.SourceBranch, m.TargetBranch, m.WebURL)
		if m.Pipeline != nil {
			l += fmt.Sprintf(" pipeline=%s", m.Pipeline.Status)
		}
		return l
	}

	mcp.AddTool(s, &mcp.Tool{Name: "gitlab_create_mr", Description: "Open a GitLab merge request for a pushed branch. Merging is left to a human; there is no merge tool."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in mrCreateIn) (*mcp.CallToolResult, Result, error) {
			p, err := project(ctx, in.Repo)
			if err != nil {
				return nil, Result{}, err
			}
			src, dst := in.SourceBranch, in.TargetBranch
			if src == "" {
				if src, err = current(ctx, in.Repo); err != nil {
					return nil, Result{}, err
				}
			}
			if dst == "" {
				dst = "main"
			}
			title := in.Title
			if in.Draft && !strings.HasPrefix(strings.ToLower(title), "draft:") {
				title = "Draft: " + title
			}
			body := map[string]any{"title": title, "description": in.Description, "source_branch": src, "target_branch": dst,
				"squash": in.Squash, "remove_source_branch": in.RemoveSource}
			if len(in.Labels) > 0 {
				body["labels"] = strings.Join(in.Labels, ",")
			}
			if len(in.Reviewers) > 0 {
				ids, err := userIDs(ctx, p, in.Reviewers)
				if err != nil {
					return nil, Result{}, err
				}
				body["reviewer_ids"] = ids
			}
			var m mr
			if err := call(ctx, p, "POST", "/merge_requests", body, &m); err != nil {
				return nil, Result{}, err
			}
			out := "created " + line(m)
			if len(in.Reviewers) > 0 {
				// GitLab can drop reviewers without an error, so report what was actually set.
				set := []string{}
				for _, r := range m.Reviewers {
					set = append(set, r.Username)
				}
				out += fmt.Sprintf("\nreviewers set: %s (requested: %s)", strings.Join(set, ", "), strings.Join(in.Reviewers, ", "))
			}
			return text(out)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "gitlab_list_mrs", Description: "List merge requests for the repository."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in mrListIn) (*mcp.CallToolResult, Result, error) {
			p, err := project(ctx, in.Repo)
			if err != nil {
				return nil, Result{}, err
			}
			q := url.Values{"state": {"opened"}, "per_page": {"20"}}
			if in.State != "" {
				q.Set("state", in.State)
			}
			if in.SourceBranch != "" {
				q.Set("source_branch", in.SourceBranch)
			}
			if in.Limit > 0 && in.Limit <= 100 {
				q.Set("per_page", fmt.Sprint(in.Limit))
			}
			var ms []mr
			if err := call(ctx, p, "GET", "/merge_requests?"+q.Encode(), nil, &ms); err != nil {
				return nil, Result{}, err
			}
			var out []string
			for _, m := range ms {
				out = append(out, line(m))
			}
			if len(out) == 0 {
				return text("no merge requests")
			}
			return text(strings.Join(out, "\n"))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "gitlab_get_mr", Description: "Show a merge request: state, mergeability, conflicts and head pipeline status."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in mrRefIn) (*mcp.CallToolResult, Result, error) {
			p, err := project(ctx, in.Repo)
			if err != nil {
				return nil, Result{}, err
			}
			var m mr
			if err := call(ctx, p, "GET", fmt.Sprintf("/merge_requests/%d", in.IID), nil, &m); err != nil {
				return nil, Result{}, err
			}
			return text(fmt.Sprintf("%s\nmerge status: %s, conflicts: %v, draft: %v", line(m), m.MergeStatus, m.HasConflicts, m.Draft))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "gitlab_comment_mr", Description: "Add a comment to a merge request."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in mrCommentIn) (*mcp.CallToolResult, Result, error) {
			p, err := project(ctx, in.Repo)
			if err != nil {
				return nil, Result{}, err
			}
			if strings.TrimSpace(in.Body) == "" {
				return nil, Result{}, fmt.Errorf("body is required")
			}
			if err := call(ctx, p, "POST", fmt.Sprintf("/merge_requests/%d/notes", in.IID), map[string]string{"body": in.Body}, nil); err != nil {
				return nil, Result{}, err
			}
			return text(fmt.Sprintf("commented on !%d", in.IID))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "gitlab_pipelines", Description: "Show recent pipelines for a branch and the jobs of the latest one (use job ids with gitlab_job_log)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in pipelinesIn) (*mcp.CallToolResult, Result, error) {
			p, err := project(ctx, in.Repo)
			if err != nil {
				return nil, Result{}, err
			}
			ref := in.Ref
			if ref == "" {
				if ref, err = current(ctx, in.Repo); err != nil {
					return nil, Result{}, err
				}
			}
			var pls []struct {
				ID     int    `json:"id"`
				Status string `json:"status"`
				SHA    string `json:"sha"`
				WebURL string `json:"web_url"`
			}
			if err := call(ctx, p, "GET", "/pipelines?per_page=5&ref="+url.QueryEscape(ref), nil, &pls); err != nil {
				return nil, Result{}, err
			}
			if len(pls) == 0 {
				return text("no pipelines for " + ref)
			}
			var out []string
			for _, pl := range pls {
				out = append(out, fmt.Sprintf("pipeline %d [%s] %.8s %s", pl.ID, pl.Status, pl.SHA, pl.WebURL))
			}
			var jobs []struct {
				ID     int    `json:"id"`
				Name   string `json:"name"`
				Stage  string `json:"stage"`
				Status string `json:"status"`
			}
			if err := call(ctx, p, "GET", fmt.Sprintf("/pipelines/%d/jobs?per_page=100", pls[0].ID), nil, &jobs); err != nil {
				return nil, Result{}, err
			}
			out = append(out, fmt.Sprintf("\njobs of pipeline %d:", pls[0].ID))
			for _, j := range jobs {
				out = append(out, fmt.Sprintf("  job %d %s/%s [%s]", j.ID, j.Stage, j.Name, j.Status))
			}
			return text(strings.Join(out, "\n"))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "gitlab_job_log", Description: "Fetch the log of a CI job (head and tail kept when long). Use to see why a pipeline failed."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in jobLogIn) (*mcp.CallToolResult, Result, error) {
			p, err := project(ctx, in.Repo)
			if err != nil {
				return nil, Result{}, err
			}
			var raw string
			if err := call(ctx, p, "GET", fmt.Sprintf("/jobs/%d/trace", in.JobID), nil, &raw); err != nil {
				return nil, Result{}, err
			}
			return text(sb.truncate(raw))
		})
}

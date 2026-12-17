package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Sandbox confines all file and process activity to a single workspace root.
type Sandbox struct {
	Root         string
	RealRoot     string
	DefaultRepo  string
	MaxOutput    int
	Home         string
	CacheDir     string
	GitToken     string
	GitUser      string
	Protected    []string
	AllowedHosts []string
	sem          chan struct{}
}

func NewSandbox(root string) (*Sandbox, error) {
	if err := os.MkdirAll(root, 0o775); err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	return &Sandbox{Root: root, RealRoot: real, MaxOutput: 64 * 1024, sem: make(chan struct{}, 4)}, nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Resolve maps a workspace-relative path to an absolute path, rejecting any
// path that escapes the workspace (including via symlinks).
func (s *Sandbox) Resolve(rel string) (string, error) {
	if rel == "" {
		rel = "."
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("path must be relative to the workspace: %q", rel)
	}
	abs := filepath.Join(s.RealRoot, filepath.Clean(rel))
	if !within(s.RealRoot, abs) && abs != s.RealRoot {
		return "", fmt.Errorf("path escapes workspace: %q", rel)
	}
	// Resolve symlinks on the deepest existing ancestor.
	probe := abs
	for {
		if _, err := os.Lstat(probe); err == nil {
			break
		}
		next := filepath.Dir(probe)
		if next == probe {
			break
		}
		probe = next
	}
	real, err := filepath.EvalSymlinks(probe)
	if err != nil {
		return "", err
	}
	if real != s.RealRoot && !within(s.RealRoot, real) {
		return "", fmt.Errorf("path escapes workspace via symlink: %q", rel)
	}
	return abs, nil
}

// ResolveWritable additionally refuses to touch anything inside a .git directory.
func (s *Sandbox) ResolveWritable(rel string) (string, error) {
	abs, err := s.Resolve(rel)
	if err != nil {
		return "", err
	}
	r, _ := filepath.Rel(s.RealRoot, abs)
	for _, part := range strings.Split(filepath.ToSlash(r), "/") {
		if part == ".git" {
			return "", errors.New("writing inside .git is not allowed; use the git tools")
		}
	}
	return abs, nil
}

func (s *Sandbox) Rel(abs string) string {
	r, err := filepath.Rel(s.RealRoot, abs)
	if err != nil {
		return abs
	}
	return filepath.ToSlash(r)
}

func (s *Sandbox) repoDir(rel string) (string, error) {
	if rel == "" {
		rel = s.DefaultRepo
	}
	return s.Resolve(rel)
}

func (s *Sandbox) baseEnv(withGit bool) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + s.Home,
		"LANG=C.UTF-8",
		"CI=true",
		"GIT_TERMINAL_PROMPT=0",
		"npm_config_cache=" + s.CacheDir + "/npm",
		"npm_config_update_notifier=false",
		"npm_config_fund=false",
		"npm_config_audit=false",
	}
	if withGit && s.GitToken != "" {
		env = append(env,
			"GIT_ALLOWED_HOSTS="+strings.Join(s.AllowedHosts, ","),
			"GIT_ASKPASS=/usr/local/bin/git-askpass",
			"GIT_TOKEN="+s.GitToken,
			"GIT_USERNAME="+s.GitUser,
		)
	}
	return env
}

// Run executes a command without a shell and returns combined, truncated output.
func (s *Sandbox) Run(ctx context.Context, dir string, timeout time.Duration, withGit bool, name string, args ...string) (string, error) {
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = s.baseEnv(withGit)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	out := s.truncate(buf.String())
	if ctx.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("%s timed out after %s", name, timeout)
	}
	if err != nil {
		return out, fmt.Errorf("%s %s failed: %w", name, strings.Join(args, " "), err)
	}
	return out, nil
}

// truncate keeps the head and tail of long output, since errors are usually at the end.
func (s *Sandbox) truncate(o string) string {
	o = s.redact(o)
	if len(o) <= s.MaxOutput {
		return o
	}
	h := s.MaxOutput / 4
	return o[:h] + fmt.Sprintf("\n... [%d bytes truncated] ...\n", len(o)-s.MaxOutput) + o[len(o)-(s.MaxOutput-h):]
}

func (s *Sandbox) redact(o string) string {
	if s.GitToken != "" {
		o = strings.ReplaceAll(o, s.GitToken, "***")
	}
	return o
}

func validRef(v string) error {
	if v == "" || strings.HasPrefix(v, "-") || strings.ContainsAny(v, " \t\n~^:?*[\\") || strings.Contains(v, "..") {
		return fmt.Errorf("invalid ref or name: %q", v)
	}
	return nil
}

// HostAllowed reports whether the git token may be sent to host. The token is
// only ever released to hosts the operator listed, so a repointed remote or an
// agent-supplied clone URL cannot exfiltrate it.
func (s *Sandbox) HostAllowed(host string) bool {
	host = strings.ToLower(host)
	if i := strings.LastIndex(host, ":"); i >= 0 && !strings.Contains(host, "]") {
		host = host[:i]
	}
	for _, h := range s.AllowedHosts {
		if strings.EqualFold(strings.TrimSpace(h), host) {
			return true
		}
	}
	return false
}

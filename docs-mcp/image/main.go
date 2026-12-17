package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Result struct {
	Output string `json:"output"`
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func bearerAuth(token string, next http.Handler) http.Handler {
	want := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="mcp"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func allowedHosts(urls ...string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(h string) {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" && !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	for i, v := range urls {
		if i == len(urls)-1 { // GIT_ALLOWED_HOSTS: comma separated hostnames
			for _, h := range strings.Split(v, ",") {
				add(h)
			}
			continue
		}
		if u, err := url.Parse(v); err == nil {
			add(u.Hostname())
		}
	}
	return out
}

func main() {
	token := os.Getenv("MCP_AUTH_TOKEN")
	if token == "" {
		log.Fatal("MCP_AUTH_TOKEN must be set")
	}
	if len(token) < 16 {
		log.Fatal("MCP_AUTH_TOKEN must be at least 16 characters (use: openssl rand -hex 32)")
	}
	data := env("DATA_DIR", "/data")
	sb, err := NewSandbox(env("WORKSPACE_DIR", data+"/workspace"))
	if err != nil {
		log.Fatal(err)
	}
	sb.Home = env("HOME_DIR", data+"/home")
	sb.CacheDir = env("CACHE_DIR", data+"/cache")
	for _, d := range []string{sb.Home, sb.CacheDir} {
		if err := os.MkdirAll(d, 0o775); err != nil {
			log.Fatal(err)
		}
	}
	sb.DefaultRepo = env("DEFAULT_REPO_DIR", "docs")
	sb.GitToken = os.Getenv("GIT_TOKEN")
	sb.GitUser = env("GIT_USERNAME", "x-access-token")
	sb.Protected = strings.Split(env("PROTECTED_BRANCHES", "main,master"), ",")
	if n, err := strconv.Atoi(env("MAX_OUTPUT_BYTES", "65536")); err == nil && n > 0 {
		sb.MaxOutput = n
	}

	sb.AllowedHosts = allowedHosts(os.Getenv("REPO_URL"), env("GITHUB_API_URL", "https://api.github.com"), os.Getenv("GITLAB_API_URL"), os.Getenv("GIT_ALLOWED_HOSTS"))
	log.Printf("git token will only be sent to: %v", sb.AllowedHosts)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg := Config{
		GitName:   env("GIT_AUTHOR_NAME", "docs-agent"),
		GitEmail:  env("GIT_AUTHOR_EMAIL", "docs-agent@users.noreply.github.com"),
		RepoURL:   os.Getenv("REPO_URL"),
		Branch:    os.Getenv("REPO_BRANCH"),
		APIURL:    env("GITHUB_API_URL", "https://api.github.com"),
		GitLabAPI: os.Getenv("GITLAB_API_URL"),
	}
	if err := bootstrap(ctx, sb, cfg); err != nil {
		log.Printf("bootstrap warning: %v", err)
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "docs-mcp", Version: "0.1.0"}, nil)
	registerFS(server, sb)
	registerGit(server, sb, cfg)
	registerGitLab(server, sb, cfg)
	registerNPM(server, sb)
	registerNetbox(server, sb)
	registerDocs(server, sb)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	mux.Handle("/mcp", bearerAuth(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
		h.ServeHTTP(w, r)
	})))

	srv := &http.Server{Addr: ":" + env("PORT", "8080"), Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sc, c := context.WithTimeout(context.Background(), 15*time.Second)
		defer c()
		srv.Shutdown(sc)
	}()
	log.Printf("docs-mcp listening on %s, workspace %s", srv.Addr, sb.Root)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

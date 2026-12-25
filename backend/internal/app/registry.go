package app

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"raise/internal/credential"
	"raise/internal/platform"
	"raise/internal/platform/git"
	"raise/internal/platform/github"
	"raise/internal/platform/gitlab"
	"raise/internal/platform/jira"
	"raise/internal/platform/stackoverflow"
)

// buildRegistry constructs every platform. Forges are built first and handed
// to git as enrichers; adding a platform means adding it here.
func buildRegistry(cfg Config, pool *pgxpool.Pool, keys *credential.Keyring, logger *slog.Logger) (*platform.Registry, error) {
	transport := newHTTPTransport()
	deps := platform.Deps{
		DB:          pool,
		Credentials: credential.NewPool(pool, keys),
		HTTP:        &http.Client{Timeout: 60 * time.Second, Transport: transport},
		Logger:      logger,
	}

	gh := github.New(deps, github.Config{
		APIURL:      cfg.GitHubAPIURL,
		GraphQLURL:  cfg.GitHubGraphQLURL,
		Hosts:       cfg.GitHubHosts,
		Concurrency: cfg.GitHubConcurrency,
	})
	gl := gitlab.New(deps, gitlab.Config{Hosts: cfg.GitLabHosts, Concurrency: cfg.GitLabConcurrency})

	g := git.New(deps, git.Config{
		MirrorDir:   cfg.GitMirrorDir,
		GitBinary:   cfg.GitBinary,
		BatchSize:   cfg.GitCommitBatchSize,
		Concurrency: cfg.GitConcurrency,
	}, gh, gl)

	j := jira.New(deps, jira.Config{Concurrency: cfg.JiraConcurrency, Hosts: cfg.JiraHosts})
	so := stackoverflow.New(deps, stackoverflow.Config{
		APIURL:      cfg.StackOverflowAPIURL,
		Concurrency: cfg.StackOverflowConcurrency,
	})
	return platform.NewRegistry(g, gh, gl, j, so)
}

// newHTTPTransport clones http.DefaultTransport (preserving HTTP/2, proxy and
// TLS defaults) and raises idle connection limits to avoid TCP/TLS churn across
// concurrent platform workers.
func newHTTPTransport() *http.Transport {
	var t *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		t = base.Clone()
	} else {
		t = &http.Transport{}
	}
	t.MaxIdleConns = 256
	t.MaxIdleConnsPerHost = 64
	t.IdleConnTimeout = 90 * time.Second
	return t
}

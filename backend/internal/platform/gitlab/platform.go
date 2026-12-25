// Package gitlab is a forge: it enriches git repositories hosted on GitLab
// (gitlab.com or self-managed) with project metadata, issues and merge
// requests with their notes, and the profiles of the accounts involved, from
// the GraphQL API.
package gitlab

import (
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/riverqueue/river"

	"raise/internal/platform"
	"raise/internal/platform/git"
	"raise/internal/platform/gitlab/sqlc"
)

const ID platform.ID = "gitlab"

type Config struct {
	// Hosts are the GitLab instances this forge recognises. Credentials are
	// only ever sent to these.
	Hosts       []string
	Concurrency int
}

type Platform struct {
	cfg    Config
	deps   platform.Deps
	q      *sqlc.Queries
	client *Client
}

var (
	_ platform.Credentialed = (*Platform)(nil)
	_ platform.Hosted       = (*Platform)(nil)
	_ git.Enricher          = (*Platform)(nil)
)

func New(deps platform.Deps, cfg Config) *Platform {
	hosts := []string{}
	for _, h := range cfg.Hosts {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		hosts = []string{defaultHost}
	}
	cfg.Hosts = hosts
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 10
	}
	return &Platform{
		cfg:    cfg,
		deps:   deps,
		q:      sqlc.New(deps.DB),
		client: NewClient(deps.HTTP, deps.Credentials, cfg.Hosts),
	}
}

func (p *Platform) ID() platform.ID { return ID }

func (p *Platform) Hosts() []string { return p.cfg.Hosts }

func (p *Platform) Queues() map[string]river.QueueConfig {
	return map[string]river.QueueConfig{queue: {MaxWorkers: p.cfg.Concurrency}}
}

func (p *Platform) RegisterWorkers(w *river.Workers) {
	river.AddWorker(w, &fetchProjectWorker{p: p})
	river.AddWorker(w, &listIssuesWorker{p: p})
	river.AddWorker(w, &fetchIssuesWorker{p: p})
	river.AddWorker(w, &listMergeRequestsWorker{p: p})
	river.AddWorker(w, &fetchMergeRequestsWorker{p: p})
	river.AddWorker(w, &fetchConnectionWorker{p: p})
	river.AddWorker(w, &planUsersWorker{p: p})
	river.AddWorker(w, &fetchUsersWorker{p: p})
	river.AddWorker(w, &drainUsersWorker{p: p})
}

func (p *Platform) RegisterRoutes(api huma.API) { p.registerRoutes(api) }

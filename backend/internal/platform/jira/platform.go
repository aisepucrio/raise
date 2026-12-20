// Package jira is a standalone source: it mines the issues of Jira Cloud
// projects, with their comments, changelogs, worklogs, links, sprints and
// development-panel commits, through the REST API (v3).
package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"raise/internal/apperr"
	"raise/internal/jobkit"
	"raise/internal/platform"
	"raise/internal/platform/jira/sqlc"
)

const ID platform.ID = "jira"

type Config struct {
	Concurrency int
	// Hosts are the hosts collections may target and pooled credentials
	// are sent to: exact hosts or "*.suffix" patterns (see AllowedHost).
	Hosts []string
}

type fieldCacheKey struct {
	siteURL string
	credID  int64
}

type fieldCacheEntry struct {
	fields    Fields
	expiresAt time.Time
}

const fieldCacheTTL = 15 * time.Minute

type Platform struct {
	cfg    Config
	deps   platform.Deps
	q      *sqlc.Queries
	client *Client

	fieldsMu    sync.RWMutex
	fieldsCache map[fieldCacheKey]fieldCacheEntry
}

var (
	_ platform.Credentialed = (*Platform)(nil)
	_ platform.Source       = (*Platform)(nil)
)

func New(deps platform.Deps, cfg Config) *Platform {
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 10
	}
	if len(cfg.Hosts) == 0 {
		cfg.Hosts = DefaultHosts
	}
	return &Platform{
		cfg:         cfg,
		deps:        deps,
		q:           sqlc.New(deps.DB),
		client:      NewClient(deps.HTTP, deps.Credentials, cfg.Hosts),
		fieldsCache: map[fieldCacheKey]fieldCacheEntry{},
	}
}

// siteFields returns the sprint and development custom field IDs for site,
// cached per (site_url, credential_id) for fieldCacheTTL so per-project
// visibility pinning stays intact without re-fetching /rest/api/3/field for
// every project.
func (p *Platform) siteFields(ctx context.Context, site Site) (Fields, error) {
	key := fieldCacheKey{siteURL: site.SiteURL, credID: site.CredentialID}
	now := time.Now()
	p.fieldsMu.RLock()
	entry, ok := p.fieldsCache[key]
	p.fieldsMu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		return entry.fields, nil
	}
	var fields []restField
	if err := p.client.mustGet(ctx, site, "/rest/api/3/field", &fields); err != nil {
		return Fields{}, err
	}
	resolved := customFields(fields)
	p.fieldsMu.Lock()
	if p.fieldsCache == nil {
		p.fieldsCache = map[fieldCacheKey]fieldCacheEntry{}
	}
	p.fieldsCache[key] = fieldCacheEntry{fields: resolved, expiresAt: now.Add(fieldCacheTTL)}
	p.fieldsMu.Unlock()
	return resolved, nil
}

func (p *Platform) ID() platform.ID { return ID }

func (p *Platform) Queues() map[string]river.QueueConfig {
	return map[string]river.QueueConfig{queue: {MaxWorkers: p.cfg.Concurrency}}
}

func (p *Platform) RegisterWorkers(w *river.Workers) {
	river.AddWorker(w, &planProjectWorker{p: p})
	river.AddWorker(w, &listIssuesWorker{p: p})
	river.AddWorker(w, &fetchIssuesWorker{p: p})
	river.AddWorker(w, &fetchChangelogsWorker{p: p})
	river.AddWorker(w, &fetchIssuePageWorker{p: p})
	river.AddWorker(w, &fetchIssueCommitsWorker{p: p})
}

// CollectParams are the params of a Jira collection: issues of one or more
// projects of one site.
type CollectParams struct {
	Site       string   `json:"site" doc:"Jira Cloud site, e.g. https://your-org.atlassian.net"`
	Projects   []string `json:"projects" doc:"Project keys, e.g. [\"PROJ\"]"`
	IssueTypes []string `json:"issue_types,omitempty" doc:"Only issues of these types, e.g. [\"Bug\"]; all types when empty"`
	// The creation window, as for GitHub: created_since inclusive,
	// created_until exclusive.
	CreatedSince *time.Time `json:"created_since,omitempty"`
	CreatedUntil *time.Time `json:"created_until,omitempty"`
	// Since mines only the issues updated since then (an incremental run).
	Since *time.Time `json:"since,omitempty"`
	// Commits also mines the commits linked to each issue through the
	// development panel, which costs one or more requests per issue that
	// has any.
	Commits bool `json:"commits,omitempty"`
}

// maxCollectionProjects bounds a collection, whose root jobs are all
// enqueued in the request's transaction.
const maxCollectionProjects = 100

var projectKeyRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

func (p *Platform) StartCollection(ctx context.Context, tx pgx.Tx, enq jobkit.Enqueuer, raw json.RawMessage) error {
	params, err := parseParams(raw, p.cfg.Hosts)
	if err != nil {
		return fmt.Errorf("%w: %v", apperr.ErrInvalid, err)
	}
	// Shared: a deletion on the site waits for this collection to commit,
	// then sees its jobs (handlers.go).
	if err := jobkit.LockScope(ctx, tx, siteLockScope, params.Site, false); err != nil {
		return err
	}
	siteID, err := p.q.WithTx(tx).UpsertSite(ctx, params.Site)
	if err != nil {
		return err
	}
	jobs := make([]river.InsertManyParams, len(params.Projects))
	for i, key := range params.Projects {
		jobs[i] = jobkit.Job(PlanProjectArgs{
			Site: Site{SiteID: siteID, SiteURL: params.Site}, Project: key, IssueTypes: params.IssueTypes,
			CreatedSince: params.CreatedSince, CreatedUntil: params.CreatedUntil, Since: params.Since,
			Commits: params.Commits,
		})
	}
	_, err = enq.Enqueue(ctx, tx, jobs...)
	return err
}

// parseParams validates and normalises a collection's params: the site URL,
// which must be on one of hosts, and upper-case project keys without
// duplicates.
func parseParams(raw json.RawMessage, hosts []string) (CollectParams, error) {
	var params CollectParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&params); err != nil {
		return params, err
	}
	site, err := NormalizeSite(params.Site)
	if err != nil {
		return params, err
	}
	params.Site = site
	if host := strings.TrimPrefix(site, "https://"); !AllowedHost(host, hosts) {
		return params, fmt.Errorf("%s is not an allowed Jira host (JIRA_HOSTS)", host)
	}
	if len(params.Projects) == 0 {
		return params, fmt.Errorf("projects is required")
	}
	if len(params.Projects) > maxCollectionProjects {
		return params, fmt.Errorf("%d projects, more than %d per collection", len(params.Projects), maxCollectionProjects)
	}
	var keys []string
	for _, k := range params.Projects {
		if !projectKeyRE.MatchString(k) {
			return params, fmt.Errorf("%q is not a project key", k)
		}
		if k = strings.ToUpper(k); !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	params.Projects = keys
	for _, t := range params.IssueTypes {
		if strings.TrimSpace(t) == "" {
			return params, fmt.Errorf("issue_types must not contain empty names")
		}
	}
	if params.CreatedSince != nil && params.CreatedUntil != nil && !params.CreatedSince.Before(*params.CreatedUntil) {
		return params, fmt.Errorf("created_since must be before created_until")
	}
	return params, nil
}

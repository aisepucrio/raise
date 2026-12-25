package gitlab

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"raise/internal/apperr"
	"raise/internal/jobkit"
	"raise/internal/platform/git"
	"raise/internal/platform/gitlab/sqlc"
)

// Resources that StartEnrichment accepts. Issues and merge requests include
// their notes; merge requests also include their commits. Users are the
// profiles of the accounts that the other resources refer to.
const (
	ResourceMetadata      = "metadata"
	ResourceIssues        = "issues"
	ResourceMergeRequests = "merge_requests"
	ResourceUsers         = "users"
)

var supportedResources = []string{ResourceMetadata, ResourceIssues, ResourceMergeRequests, ResourceUsers}

// MatchRemote accepts nested groups: the last path segment is the project
// name and everything before it the namespace.
func (p *Platform) MatchRemote(host, path string) (git.RepoRef, bool) {
	if !slices.Contains(p.cfg.Hosts, host) {
		return git.RepoRef{}, false
	}
	i := strings.LastIndex(path, "/")
	if i <= 0 || i == len(path)-1 {
		return git.RepoRef{}, false
	}
	return git.RepoRef{Platform: ID, Owner: path[:i], Name: path[i+1:]}, true
}

// CloneAuth uses a credential of the repository's own instance.
func (p *Platform) CloneAuth(ctx context.Context, repo git.Repository, _ git.RepoRef) (*git.CloneAuth, error) {
	lease, err := p.client.lease(ctx, repo.Host)
	if err != nil {
		return nil, err
	}
	return &git.CloneAuth{Username: "oauth2", Password: lease.Credential().Field("token")}, nil
}

func (p *Platform) StartEnrichment(ctx context.Context, tx pgx.Tx, enq jobkit.Enqueuer, repo git.Repository, ref git.RepoRef, req git.EnrichRequest) error {
	if len(req.Resources) == 0 {
		return fmt.Errorf("%w: gitlab: no resources requested (supported: %s)", apperr.ErrInvalid, strings.Join(supportedResources, ", "))
	}
	project := Project{
		RepositoryID: repo.ID, Host: repo.Host, Path: ref.Owner + "/" + ref.Name,
		Users: slices.Contains(req.Resources, ResourceUsers),
	}
	window := ListWindow{Since: req.Since, CreatedSince: req.CreatedSince, CreatedUntil: req.CreatedUntil}
	var jobs []river.InsertManyParams
	for _, r := range req.Resources {
		switch r {
		case ResourceMetadata:
			jobs = append(jobs, jobkit.Job(FetchProjectArgs{Project: project}))
		case ResourceIssues:
			jobs = append(jobs, jobkit.Job(ListIssuesArgs{Project: project, ListWindow: window}))
		case ResourceMergeRequests:
			jobs = append(jobs, jobkit.Job(ListMergeRequestsArgs{Project: project, ListWindow: window}))
		case ResourceUsers:
			// Accounts referenced by data this collection mines are fetched
			// as each batch is stored; this covers those mined before.
			jobs = append(jobs, jobkit.Job(PlanUsersArgs{RepositoryID: repo.ID, Host: repo.Host}))
		default:
			return fmt.Errorf("%w: gitlab: unknown resource %q (supported: %s)", apperr.ErrInvalid, r, strings.Join(supportedResources, ", "))
		}
	}
	_, err := enq.Enqueue(ctx, tx, jobs...)
	return err
}

// OnCommitsMined does nothing: GitLab has no commit-level enrichment.
func (p *Platform) OnCommitsMined(git.Repository, git.RepoRef, git.EnrichRequest, []string) []river.InsertManyParams {
	return nil
}

// RepositoryData describes the repository's GitLab data, one part per
// resource. Users are left out: profiles aren't tied to a repository.
func (p *Platform) RepositoryData(ctx context.Context, repoID int64) ([]git.DataPart, error) {
	c, err := p.q.RepositoryDataCounts(ctx, repoID)
	if err != nil {
		return nil, err
	}
	part := func(key, label, doc string, count int64, minedAt any) git.DataPart {
		return git.DataPart{Platform: ID, Key: key, Label: label, Description: doc, ItemCount: count, LastMinedAt: git.MinedAt(minedAt)}
	}
	return []git.DataPart{
		part(ResourceMetadata, "Project details", "Stars, forks, languages, topics, …", c.MetadataCount, c.MetadataLastMinedAt),
		part(ResourceIssues, "Issues", "Issues with their comments and system notes.", c.IssueCount, c.IssueLastMinedAt),
		part(ResourceMergeRequests, "Merge requests", "Merge requests with their commits, comments and system notes.",
			c.MergeRequestCount, c.MergeRequestLastMinedAt),
	}, nil
}

// DeleteRepositoryData removes one resource's data, with everything nested
// in it, in tx.
func (p *Platform) DeleteRepositoryData(ctx context.Context, tx pgx.Tx, repoID int64, key string) error {
	q := p.q.WithTx(tx)
	notes := func(noteableType string) error {
		return q.DeleteNotes(ctx, sqlc.DeleteNotesParams{RepositoryID: repoID, NoteableType: noteableType})
	}
	var steps []func() error
	switch key {
	case ResourceMetadata:
		steps = []func() error{func() error { return q.DeleteProject(ctx, repoID) }}
	case ResourceIssues:
		steps = []func() error{
			func() error { return notes(noteableIssue) },
			func() error { return q.DeleteIssues(ctx, repoID) },
		}
	case ResourceMergeRequests:
		steps = []func() error{
			func() error { return notes(noteableMergeRequest) },
			func() error { return q.DeleteMergeRequestCommits(ctx, repoID) },
			func() error { return q.DeleteMergeRequests(ctx, repoID) },
		}
	default:
		return fmt.Errorf("%w: gitlab has no data part %q", apperr.ErrNotFound, key)
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

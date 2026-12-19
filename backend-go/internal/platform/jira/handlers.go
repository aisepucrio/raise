package jira

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"raise/internal/access"
	"raise/internal/apperr"
	"raise/internal/httpapi"
	"raise/internal/jobkit"
	"raise/internal/platform"
	"raise/internal/platform/jira/sqlc"
)

// Removing data: admins remove a whole site, a whole project, or one part of
// what was mined for a project, as git does for repositories
// (architecture.md §4.4).

// Data part keys of a project.
const (
	partIssues    = "issues"
	partComments  = "comments"
	partChangelog = "changelog"
	partWorklogs  = "worklogs"
	partLinks     = "links"
	partSprints   = "sprints"
	partCommits   = "commits"
)

// JiraProject identifies a mined project and its site.
type JiraProject struct {
	SiteID       int64     `json:"site_id"`
	BaseURL      string    `json:"base_url"`
	JiraID       string    `json:"jira_id"`
	Key          string    `json:"key"`
	Name         string    `json:"name"`
	FirstMinedAt time.Time `json:"first_mined_at"`
	LastMinedAt  time.Time `json:"last_mined_at"`
}

// JiraProjectData is what was mined for a project, part by part.
type JiraProjectData struct {
	Project JiraProject         `json:"project"`
	Parts   []platform.DataPart `json:"parts"`
}

type projectPath struct {
	SiteID int64  `path:"site_id"`
	JiraID string `path:"jira_id" example:"10000"`
}

const busyDoc = "Refused with 409 while Jira jobs of the site are queued or running."

func (p *Platform) RegisterRoutes(api huma.API) {
	tags := []string{"jira"}

	huma.Register(api, huma.Operation{
		OperationID: "get-jira-project-data", Method: http.MethodGet,
		Path:    "/api/jira/sites/{site_id}/projects/{jira_id}/data",
		Summary: "Summarise what was mined for a Jira project, part by part", Tags: tags,
	}, func(ctx context.Context, in *projectPath) (*struct{ Body JiraProjectData }, error) {
		d, err := p.ProjectData(ctx, in.SiteID, in.JiraID)
		if err != nil {
			return nil, httpapi.Error(err)
		}
		return &struct{ Body JiraProjectData }{d}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-jira-project-data", Method: http.MethodDelete,
		Path:    "/api/jira/sites/{site_id}/projects/{jira_id}/data/{key}",
		Summary: "Remove one part of what was mined for a Jira project",
		Description: "Returns what remains. Links and sprints that issues of other projects also have (shared_count) are kept for them. " +
			busyDoc,
		Tags: tags, Metadata: access.Require(access.Admin),
	}, func(ctx context.Context, in *struct {
		// Spelled out: huma doesn't bind an embedded unexported struct.
		SiteID int64  `path:"site_id"`
		JiraID string `path:"jira_id" example:"10000"`
		Key    string `path:"key" example:"comments"`
	}) (*struct{ Body JiraProjectData }, error) {
		d, err := p.DeleteProjectData(ctx, in.SiteID, in.JiraID, in.Key)
		if err != nil {
			return nil, httpapi.Error(err)
		}
		return &struct{ Body JiraProjectData }{d}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-jira-project", Method: http.MethodDelete,
		Path:    "/api/jira/sites/{site_id}/projects/{jira_id}",
		Summary: "Delete a Jira project and everything mined for it",
		Description: "Users stay with the site. Links and sprints that issues of other projects also have are kept for them. " +
			busyDoc,
		Tags: tags, Metadata: access.Require(access.Admin), DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *projectPath) (*struct{}, error) {
		return nil, httpapi.Error(p.DeleteProject(ctx, in.SiteID, in.JiraID))
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-jira-site", Method: http.MethodDelete, Path: "/api/jira/sites/{site_id}",
		Summary:     "Delete a Jira site with its projects, users and everything mined for them",
		Description: busyDoc,
		Tags:        tags, Metadata: access.Require(access.Admin), DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *struct {
		SiteID int64 `path:"site_id"`
	}) (*struct{}, error) {
		return nil, httpapi.Error(p.DeleteSite(ctx, in.SiteID))
	})
}

func (p *Platform) getProject(ctx context.Context, q *sqlc.Queries, siteID int64, jiraID string) (JiraProject, error) {
	r, err := q.GetProject(ctx, sqlc.GetProjectParams{SiteID: siteID, JiraID: jiraID})
	if errors.Is(err, pgx.ErrNoRows) {
		return JiraProject{}, fmt.Errorf("%w: Jira project %d:%s", apperr.ErrNotFound, siteID, jiraID)
	}
	if err != nil {
		return JiraProject{}, err
	}
	return JiraProject(r), nil
}

// ProjectData describes what was mined for the project, one part per kind
// of data that can be removed on its own, empty ones included. Users are
// left out: they belong to the site, not to a project.
func (p *Platform) ProjectData(ctx context.Context, siteID int64, jiraID string) (JiraProjectData, error) {
	project, err := p.getProject(ctx, p.q, siteID, jiraID)
	if err != nil {
		return JiraProjectData{}, err
	}
	c, err := p.q.ProjectDataCounts(ctx, sqlc.ProjectDataCountsParams{SiteID: siteID, ProjectJiraID: jiraID})
	if err != nil {
		return JiraProjectData{}, err
	}
	part := func(key, label, doc string, count, shared int64, minedAt any) platform.DataPart {
		return platform.DataPart{
			Platform: ID, Key: key, Label: label, Description: doc,
			ItemCount: count, SharedCount: shared, LastMinedAt: platform.NullTime(minedAt),
		}
	}
	return JiraProjectData{Project: project, Parts: []platform.DataPart{
		part(partIssues, "Issues",
			"The project's issues. Removing them also removes every other part below.",
			c.IssueCount, 0, c.IssueLastMinedAt),
		part(partComments, "Comments", "The issues' comments.", c.CommentCount, 0, c.CommentLastMinedAt),
		part(partChangelog, "Changelog", "The issues' change history, counted per change (each with the fields it changed).",
			c.ChangeCount, 0, c.ChangeLastMinedAt),
		part(partWorklogs, "Worklogs", "Time logged on the issues.", c.WorklogCount, 0, c.WorklogLastMinedAt),
		part(partLinks, "Issue links", "Links between the issues and other issues (blocks, duplicates, …).",
			c.LinkCount, c.LinkSharedCount, c.LinkLastMinedAt),
		part(partSprints, "Sprints", "The sprints the issues are or were in, and their memberships.",
			c.SprintCount, c.SprintSharedCount, c.SprintLastMinedAt),
		part(partCommits, "Linked commits", "Commits linked to the issues through the development panel.",
			c.CommitCount, 0, c.CommitLastMinedAt),
	}}, nil
}

// DeleteProjectData removes one part of what was mined for the project,
// then returns what remains.
func (p *Platform) DeleteProjectData(ctx context.Context, siteID int64, jiraID, key string) (JiraProjectData, error) {
	project, err := p.getProject(ctx, p.q, siteID, jiraID)
	if err != nil {
		return JiraProjectData{}, err
	}
	err = p.deleteOnIdleSite(ctx, siteID, project.BaseURL, func(q *sqlc.Queries) error {
		return deleteParts(ctx, q, siteID, jiraID, key)
	})
	if err != nil {
		return JiraProjectData{}, err
	}
	return p.ProjectData(ctx, siteID, jiraID)
}

// deleteParts removes one part; the issues part removes every part nested
// in issues first, since those rows find their project through their issue.
func deleteParts(ctx context.Context, q *sqlc.Queries, siteID int64, jiraID, key string) error {
	keys := []string{key}
	if key == partIssues {
		keys = []string{partComments, partChangelog, partWorklogs, partLinks, partSprints, partCommits, partIssues}
	}
	for _, k := range keys {
		if err := deletePart(ctx, q, siteID, jiraID, k); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

func deletePart(ctx context.Context, q *sqlc.Queries, siteID int64, jiraID, key string) error {
	switch key {
	case partIssues:
		return q.DeleteProjectIssues(ctx, sqlc.DeleteProjectIssuesParams{SiteID: siteID, ProjectJiraID: jiraID})
	case partComments:
		return q.DeleteProjectComments(ctx, sqlc.DeleteProjectCommentsParams{SiteID: siteID, ProjectJiraID: jiraID})
	case partChangelog:
		if err := q.DeleteProjectChangeItems(ctx, sqlc.DeleteProjectChangeItemsParams{SiteID: siteID, ProjectJiraID: jiraID}); err != nil {
			return err
		}
		return q.DeleteProjectChanges(ctx, sqlc.DeleteProjectChangesParams{SiteID: siteID, ProjectJiraID: jiraID})
	case partWorklogs:
		return q.DeleteProjectWorklogs(ctx, sqlc.DeleteProjectWorklogsParams{SiteID: siteID, ProjectJiraID: jiraID})
	case partLinks:
		return q.DeleteProjectLinks(ctx, sqlc.DeleteProjectLinksParams{SiteID: siteID, ProjectJiraID: jiraID})
	case partSprints:
		sprints, err := q.DeleteProjectIssueSprints(ctx, sqlc.DeleteProjectIssueSprintsParams{SiteID: siteID, ProjectJiraID: jiraID})
		if err != nil || len(sprints) == 0 {
			return err
		}
		return q.DeleteUnusedSprints(ctx, sqlc.DeleteUnusedSprintsParams{SiteID: siteID, SprintJiraIds: sprints})
	case partCommits:
		return q.DeleteProjectCommits(ctx, sqlc.DeleteProjectCommitsParams{SiteID: siteID, ProjectJiraID: jiraID})
	}
	return fmt.Errorf("%w: Jira projects have no data part %q", apperr.ErrNotFound, key)
}

// DeleteProject removes the project and everything mined for it.
func (p *Platform) DeleteProject(ctx context.Context, siteID int64, jiraID string) error {
	project, err := p.getProject(ctx, p.q, siteID, jiraID)
	if err != nil {
		return err
	}
	return p.deleteOnIdleSite(ctx, siteID, project.BaseURL, func(q *sqlc.Queries) error {
		if err := deleteParts(ctx, q, siteID, jiraID, partIssues); err != nil {
			return err
		}
		return q.DeleteProject(ctx, sqlc.DeleteProjectParams{SiteID: siteID, JiraID: jiraID})
	})
}

// DeleteSite removes the site; every Jira table cascades from it.
func (p *Platform) DeleteSite(ctx context.Context, siteID int64) error {
	baseURL, err := p.q.GetSiteURL(ctx, siteID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: Jira site %d", apperr.ErrNotFound, siteID)
	}
	if err != nil {
		return err
	}
	return p.deleteOnIdleSite(ctx, siteID, baseURL, func(q *sqlc.Queries) error {
		return q.DeleteSite(ctx, siteID)
	})
}

// siteLockScope names the advisory lock that serialises starting a
// collection on a site (shared) with deleting its data (exclusive). It is
// keyed by the site's URL, which StartCollection knows before it upserts the
// site row, so both sides lock in the same order.
const siteLockScope = "jira_site"

// deleteOnIdleSite runs del in a transaction that holds the site's lock
// exclusively, and refuses while jobs are writing the site's data. Below
// plan_project, jobs name issues rather than their project, so any
// unfinished job of the site blocks (every Jira job's args carry site_id).
// Holding the lock, no collection can enqueue jobs between the check and
// the deletion.
func (p *Platform) deleteOnIdleSite(ctx context.Context, siteID int64, baseURL string, del func(*sqlc.Queries) error) error {
	return pgx.BeginFunc(ctx, p.deps.DB, func(tx pgx.Tx) error {
		if err := jobkit.LockScope(ctx, tx, siteLockScope, baseURL, true); err != nil {
			return err
		}
		n, err := jobkit.UnfinishedJobs(ctx, tx, map[string]any{"site_id": siteID})
		if err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: Jira site %d has %d jobs queued or running; wait for its collections to finish or cancel them",
				apperr.ErrConflict, siteID, n)
		}
		return del(p.q.WithTx(tx))
	})
}

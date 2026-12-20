package jira

import (
	"time"

	"github.com/riverqueue/river"

	"raise/internal/jobkit"
)

const queue = "jira"

func insertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queue, UniqueOpts: jobkit.UniqueInFlight()}
}

// Site identifies the site a job works on: our jira_sites row and its URL,
// so jobs never look the URL up, and the credential the project is pinned
// to. PlanProject picks the credential (StartCollection leaves it zero);
// every job below it uses only that one, so a collection sees one
// account's view of the project.
type Site struct {
	SiteID       int64  `json:"site_id"`
	SiteURL      string `json:"site_url"`
	CredentialID int64  `json:"credential_id,omitempty"`
}

// Fields names the site's custom fields that are stored in columns or
// tables. Their IDs differ per site, so PlanProject looks them up once.
type Fields struct {
	// Sprint fields hold the sprints an issue is in (jira_sprints).
	Sprint []string `json:"sprint_fields,omitempty"`
	// Development is the development-panel summary field, which says
	// whether an issue has linked commits.
	Development string `json:"development_field,omitempty"`
}

// PlanProjectArgs stores the project, looks up the site's custom fields and
// fans out one ListIssues job per year of the project's issues, so long
// histories are listed in parallel and no page-token chain grows long
// (tokens expire after 7 days).
type PlanProjectArgs struct {
	Site
	Project      string     `json:"project"`
	IssueTypes   []string   `json:"issue_types,omitempty"`
	CreatedSince *time.Time `json:"created_since,omitempty"`
	CreatedUntil *time.Time `json:"created_until,omitempty"`
	Since        *time.Time `json:"since,omitempty"`
	Commits      bool       `json:"commits,omitempty"`
}

func (PlanProjectArgs) Kind() string                 { return "jira.plan_project" }
func (PlanProjectArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// ListIssuesArgs lists one page of issue IDs created in [CreatedSince,
// CreatedUntil) (nil Until: no end) and, with Since, updated since then. It
// fans out FetchIssues batches for the page and the ListIssues job for the
// next page token, in the same transaction.
type ListIssuesArgs struct {
	Site
	Fields
	Project      string     `json:"project"`
	IssueTypes   []string   `json:"issue_types,omitempty"`
	CreatedSince time.Time  `json:"created_since"`
	CreatedUntil *time.Time `json:"created_until,omitempty"`
	Since        *time.Time `json:"since,omitempty"`
	PageToken    string     `json:"page_token,omitempty"`
	Commits      bool       `json:"commits,omitempty"`
}

func (ListIssuesArgs) Kind() string                 { return "jira.list_issues" }
func (ListIssuesArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// FetchIssuesArgs fetches a batch of issues with all their fields, which
// include the first page of comments and worklogs, links and sprints. It
// fans out their changelogs, the remaining comment and worklog pages and,
// with Commits, their development-panel commits.
type FetchIssuesArgs struct {
	Site
	Fields
	IssueIDs []string `json:"issue_ids"`
	Commits  bool     `json:"commits,omitempty"`
}

func (FetchIssuesArgs) Kind() string                 { return "jira.fetch_issues" }
func (FetchIssuesArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// FetchChangelogsArgs fetches one page of the changelogs of a batch of
// issues, and chains itself while there are more pages.
type FetchChangelogsArgs struct {
	Site
	IssueIDs  []string `json:"issue_ids"`
	PageToken string   `json:"page_token,omitempty"`
}

func (FetchChangelogsArgs) Kind() string                 { return "jira.fetch_changelogs" }
func (FetchChangelogsArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// Issue resources paged by FetchIssuePage.
const (
	ResourceComments = "comments"
	ResourceWorklogs = "worklogs"
)

// FetchIssuePageArgs fetches one page, starting at StartAt, of an issue's
// comments or worklogs that didn't fit in its FetchIssues response, and chains
// the next page based on the actual returned count so Jira clamping maxResults
// can never skip items.
type FetchIssuePageArgs struct {
	Site
	IssueID  string `json:"issue_id"`
	Resource string `json:"resource"`
	StartAt  int    `json:"start_at"`
}

func (FetchIssuePageArgs) Kind() string                 { return "jira.fetch_issue_page" }
func (FetchIssuePageArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// FetchIssueCommitsArgs fetches the commits linked to one issue through the
// development panel and replaces the issue's stored set. When ApplicationTypes
// is populated from a non-stale cached development field summary, the /summary
// request is skipped; otherwise /summary is queried to discover integrations.
type FetchIssueCommitsArgs struct {
	Site
	IssueID          string   `json:"issue_id"`
	ApplicationTypes []string `json:"application_types,omitempty"`
}

func (FetchIssueCommitsArgs) Kind() string                 { return "jira.fetch_issue_commits" }
func (FetchIssueCommitsArgs) InsertOpts() river.InsertOpts { return insertOpts() }

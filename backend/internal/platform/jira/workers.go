package jira

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"raise/internal/jobkit"
	"raise/internal/platform/jira/sqlc"
)

const (
	// listPageSize is the IDs per search page. Jira returns up to 5,000
	// when only a few fields are requested (and safely uses nextPageToken if
	// it ever clamps the page size).
	listPageSize = 5000
	// fetchBatchSize is the issues per bulk fetch: Jira's maximum with all
	// fields.
	fetchBatchSize = 100
	// changelogPageSize is the changes per changelog page (Jira's default).
	changelogPageSize = 1000
	// listWindow is the creation period one ListIssues chain covers.
	listWindow = 365 * 24 * time.Hour
	// jqlSlack widens the JQL date bounds. JQL reads dates in the time zone
	// of the credential's account, which we don't know, so ListIssues asks
	// for a day more on each side and filters by the exact bounds itself.
	jqlSlack = 24 * time.Hour
)

// Custom field types (schema.custom) that are stored in tables.
const (
	sprintFieldType      = "com.pyxis.greenhopper.jira:gh-sprint"
	developmentFieldType = "com.atlassian.jira.plugins.jira-development-integration-plugin:devsummarycf"
)

type planProjectWorker struct {
	river.WorkerDefaults[PlanProjectArgs]
	p *Platform
}

type restProject struct {
	ID             string          `json:"id"`
	Key            string          `json:"key"`
	Name           string          `json:"name"`
	Description    *string         `json:"description"`
	ProjectTypeKey *string         `json:"projectTypeKey"`
	Simplified     bool            `json:"simplified"`
	Lead           *node[restUser] `json:"lead"`
}

type restField struct {
	ID     string `json:"id"`
	Schema *struct {
		Custom string `json:"custom"`
	} `json:"schema"`
}

type searchResult struct {
	Issues []struct {
		ID     string `json:"id"`
		Fields struct {
			Created jiraTime `json:"created"`
			Updated jiraTime `json:"updated"`
		} `json:"fields"`
	} `json:"issues"`
	NextPageToken string `json:"nextPageToken"`
	IsLast        bool   `json:"isLast"`
}

func (w *planProjectWorker) Work(ctx context.Context, job *river.Job[PlanProjectArgs]) error {
	a := job.Args
	cred, proj, err := w.pin(ctx, a)
	if err != nil {
		return err
	}
	a.CredentialID = cred

	fields, err := w.p.siteFields(ctx, a.Site)
	if err != nil {
		return err
	}

	// The oldest issue in scope bounds the listing windows.
	var first searchResult
	jql := issueJQL(a.Project, a.IssueTypes, a.CreatedSince, a.CreatedUntil, a.Since)
	err = w.p.client.mustPost(ctx, a.Site, "/rest/api/3/search/jql", map[string]any{
		"jql": jql, "maxResults": 1, "fields": []string{"created"},
	}, &first)
	if err != nil {
		return err
	}

	b := newBatch(a.Site, Fields{}, false)
	v := proj.V
	row := sqlc.UpsertProjectParams{
		SiteID: a.SiteID, JiraID: v.ID, Key: v.Key, Name: v.Name, Description: emptyToNil(v.Description),
		ProjectType: v.ProjectTypeKey, IsTeamManaged: v.Simplified, LeadAccountID: b.user(v.Lead), RawPayload: proj.Raw,
	}
	var jobs []river.InsertManyParams
	if len(first.Issues) > 0 {
		start := first.Issues[0].Fields.Created.Time
		if a.CreatedSince != nil && a.CreatedSince.After(start) {
			start = *a.CreatedSince
		}
		var windows []window
		if a.Since != nil {
			// Incremental runs are sparse: use a single listing window instead
			// of firing one job per historical year.
			windows = []window{{Start: start, End: a.CreatedUntil}}
		} else {
			windows = listWindows(start, a.CreatedUntil, time.Now())
		}
		for _, win := range windows {
			jobs = append(jobs, jobkit.Job(ListIssuesArgs{
				Site: a.Site, Fields: fields, Project: a.Project, IssueTypes: a.IssueTypes,
				CreatedSince: win.Start, CreatedUntil: win.End, Since: a.Since, Commits: a.Commits,
			}))
		}
	}
	return pgx.BeginFunc(ctx, w.p.deps.DB, func(tx pgx.Tx) error {
		q := w.p.q.WithTx(tx)
		if err := b.write(ctx, q); err != nil {
			return err
		}
		if err := q.UpsertProject(ctx, row); err != nil {
			return err
		}
		_, err := jobkit.FromJob(ctx, job.JobRow).Enqueue(ctx, tx, jobs...)
		return err
	})
}

// pin picks the credential the project's collection uses: the first pooled
// one, by ID, that can read the project. Accounts can see different
// projects and issues, so one account is used throughout. It also returns
// the project, read with that credential.
func (w *planProjectWorker) pin(ctx context.Context, a PlanProjectArgs) (int64, node[restProject], error) {
	var proj node[restProject]
	ids, err := w.p.client.Candidates(ctx)
	if err != nil {
		return 0, proj, err
	}
	path := "/rest/api/3/project/" + url.PathEscape(a.Project) + "?expand=description,lead"
	var limited error
	for _, id := range ids {
		found, err := w.p.client.Get(ctx, id, a.SiteURL, path, &proj)
		var rl *jobkit.RateLimitedError
		switch {
		case err == nil && found:
			return id, proj, nil
		case err == nil, errors.Is(err, jobkit.ErrNoCredential):
			// Not visible to this account, or the credential is invalid.
		case errors.As(err, &rl):
			if limited == nil {
				limited = err
			}
		case errors.Is(err, jobkit.ErrPermanent) && !errors.Is(err, errHostNotAllowed):
			// 403 or 400: this account may not browse the project.
		default:
			return 0, proj, err
		}
	}
	if limited != nil {
		// A credential that is rate-limited now may be the one that can
		// read the project: wait for it rather than give up.
		return 0, proj, limited
	}
	return 0, proj, fmt.Errorf("%w: Jira project %s not found on %s or not readable with any pooled credential", jobkit.ErrPermanent, a.Project, a.SiteURL)
}

// window is a creation period; a nil End is open.
type window struct {
	Start time.Time
	End   *time.Time
}

// listWindows splits [start, until) into listWindow periods. Without until
// the last window is open, so issues created after planning are listed too.
func listWindows(start time.Time, until *time.Time, now time.Time) []window {
	end := now
	if until != nil {
		end = *until
	}
	var out []window
	for _, w := range jobkit.SplitWindows(start, end, listWindow) {
		out = append(out, window{Start: w.Start, End: &w.End})
	}
	if len(out) == 0 {
		// start is at or after the end: only possible without until (an
		// issue created after now by clock skew), so one open window.
		if until != nil {
			return nil
		}
		return []window{{Start: start}}
	}
	if until == nil {
		out[len(out)-1].End = nil
	}
	return out
}

// customFields finds the site's sprint and development fields.
func customFields(fields []restField) Fields {
	var f Fields
	for _, field := range fields {
		if field.Schema == nil {
			continue
		}
		switch field.Schema.Custom {
		case sprintFieldType:
			f.Sprint = append(f.Sprint, field.ID)
		case developmentFieldType:
			if f.Development == "" {
				f.Development = field.ID
			}
		}
	}
	return f
}

var jqlEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

func jqlString(s string) string { return `"` + jqlEscaper.Replace(s) + `"` }

func jqlTime(t time.Time) string { return jqlString(t.UTC().Format("2006/01/02 15:04")) }

// issueJQL selects a project's issues, in creation order. Date bounds are
// widened by jqlSlack; callers filter by the exact ones.
func issueJQL(project string, types []string, createdSince, createdUntil, since *time.Time) string {
	clauses := []string{"project = " + jqlString(project)}
	if len(types) > 0 {
		quoted := make([]string, len(types))
		for i, t := range types {
			quoted[i] = jqlString(t)
		}
		clauses = append(clauses, "issuetype in ("+strings.Join(quoted, ", ")+")")
	}
	if createdSince != nil {
		clauses = append(clauses, "created >= "+jqlTime(createdSince.Add(-jqlSlack)))
	}
	if createdUntil != nil {
		clauses = append(clauses, "created < "+jqlTime(createdUntil.Add(jqlSlack)))
	}
	if since != nil {
		clauses = append(clauses, "updated >= "+jqlTime(since.Add(-jqlSlack)))
	}
	return strings.Join(clauses, " AND ") + " ORDER BY created ASC"
}

type listIssuesWorker struct {
	river.WorkerDefaults[ListIssuesArgs]
	p *Platform
}

func (w *listIssuesWorker) Timeout(*river.Job[ListIssuesArgs]) time.Duration {
	return 3 * time.Minute
}

func (w *listIssuesWorker) Work(ctx context.Context, job *river.Job[ListIssuesArgs]) error {
	a := job.Args
	body := map[string]any{
		"jql":        issueJQL(a.Project, a.IssueTypes, &a.CreatedSince, a.CreatedUntil, a.Since),
		"maxResults": listPageSize,
		"fields":     []string{"created", "updated"},
	}
	if a.PageToken != "" {
		body["nextPageToken"] = a.PageToken
	}
	var res searchResult
	if err := w.p.client.mustPost(ctx, a.Site, "/rest/api/3/search/jql", body, &res); err != nil {
		return err
	}
	ids, past := pageInWindow(res, a.CreatedSince, a.CreatedUntil, a.Since)

	var jobs []river.InsertManyParams
	for chunk := range slices.Chunk(ids, fetchBatchSize) {
		jobs = append(jobs, jobkit.Job(FetchIssuesArgs{Site: a.Site, Fields: a.Fields, IssueIDs: chunk, Commits: a.Commits}))
	}
	if res.NextPageToken != "" && !res.IsLast && !past {
		next := a
		next.PageToken = res.NextPageToken
		jobs = append(jobs, jobkit.Job(next))
	}
	return w.p.write(ctx, job.JobRow, nil, jobs)
}

// pageInWindow keeps the IDs of a search page (in creation order) created
// in [since, until) and, with updatedSince, updated since then. past
// reports that the page reached until, so the listing can stop.
func pageInWindow(res searchResult, since time.Time, until, updatedSince *time.Time) (ids []string, past bool) {
	for _, is := range res.Issues {
		created := is.Fields.Created.Time
		if until != nil && !created.Before(*until) {
			return ids, true
		}
		if created.Before(since) || (updatedSince != nil && is.Fields.Updated.Before(*updatedSince)) {
			continue
		}
		ids = append(ids, is.ID)
	}
	return ids, false
}

type fetchIssuesWorker struct {
	river.WorkerDefaults[FetchIssuesArgs]
	p *Platform
}

// issueError is an issue a bulk fetch could not return.
type issueError struct {
	ID           string `json:"id"`
	ErrorMessage string `json:"errorMessage"`
}

func (w *fetchIssuesWorker) Work(ctx context.Context, job *river.Job[FetchIssuesArgs]) error {
	a := job.Args
	var res struct {
		Issues      []restIssue  `json:"issues"`
		IssueErrors []issueError `json:"issueErrors"`
	}
	err := w.p.client.mustPost(ctx, a.Site, "/rest/api/3/issue/bulkfetch", map[string]any{
		"issueIdsOrKeys": a.IssueIDs, "fields": []string{"*all"},
	}, &res)
	if err != nil {
		return err
	}
	b := newBatch(a.Site, a.Fields, a.Commits)
	ids := make([]string, 0, len(res.Issues))
	for _, is := range res.Issues {
		b.addIssue(is)
		ids = append(ids, is.ID)
	}
	if len(ids) > 0 {
		b.jobs = append(b.jobs, jobkit.Job(FetchChangelogsArgs{Site: a.Site, IssueIDs: ids}))
	}
	if err := w.p.write(ctx, job.JobRow, b, b.jobs); err != nil {
		return err
	}
	return issueErrors(res.IssueErrors)
}

// issueErrors turns the issues a bulk fetch could not return (deleted or
// no longer visible since they were listed) into a permanent error once
// the others are stored, so the collection ends partial and says which.
// Retrying would not bring them back.
func issueErrors(errs []issueError) error {
	if len(errs) == 0 {
		return nil
	}
	msgs := make([]string, len(errs))
	for i, e := range errs {
		msgs[i] = e.ID + ": " + e.ErrorMessage
	}
	return fmt.Errorf("%w: Jira could not return %d issues (%s)", jobkit.ErrPermanent, len(errs), strings.Join(msgs, "; "))
}

type fetchChangelogsWorker struct {
	river.WorkerDefaults[FetchChangelogsArgs]
	p *Platform
}

func (w *fetchChangelogsWorker) Work(ctx context.Context, job *river.Job[FetchChangelogsArgs]) error {
	a := job.Args
	body := map[string]any{"issueIdsOrKeys": a.IssueIDs, "maxResults": changelogPageSize}
	if a.PageToken != "" {
		body["nextPageToken"] = a.PageToken
	}
	var res restChangelogs
	if err := w.p.client.mustPost(ctx, a.Site, "/rest/api/3/changelog/bulkfetch", body, &res); err != nil {
		return err
	}
	b := newBatch(a.Site, Fields{}, false)
	b.addChangelogs(res)
	if res.NextPageToken != "" {
		next := a
		next.PageToken = res.NextPageToken
		b.jobs = append(b.jobs, jobkit.Job(next))
	}
	return w.p.write(ctx, job.JobRow, b, b.jobs)
}

type fetchIssuePageWorker struct {
	river.WorkerDefaults[FetchIssuePageArgs]
	p *Platform
}

func (w *fetchIssuePageWorker) Work(ctx context.Context, job *river.Job[FetchIssuePageArgs]) error {
	a := job.Args
	path := "/rest/api/3/issue/" + url.PathEscape(a.IssueID)
	start := strconv.Itoa(a.StartAt)
	switch a.Resource {
	case ResourceComments:
		path += "/comment?orderBy=created&maxResults=" + strconv.Itoa(commentPageSize) + "&startAt=" + start
	case ResourceWorklogs:
		path += "/worklog?maxResults=" + strconv.Itoa(worklogPageSize) + "&startAt=" + start
	default:
		return fmt.Errorf("%w: unknown issue resource %q", jobkit.ErrPermanent, a.Resource)
	}
	var res page
	found, err := w.p.client.Get(ctx, a.CredentialID, a.SiteURL, path, &res)
	if err != nil || !found {
		return err // a deleted issue is skipped
	}
	b := newBatch(a.Site, Fields{}, false)
	b.addComments(a.IssueID, res.Comments)
	b.addWorklogs(a.IssueID, res.Worklogs)
	var jobs []river.InsertManyParams
	if next := res.next(); next < res.Total && next > a.StartAt {
		nextArgs := a
		nextArgs.StartAt = next
		jobs = append(jobs, jobkit.Job(nextArgs))
	}
	return w.p.write(ctx, job.JobRow, b, jobs)
}

type fetchIssueCommitsWorker struct {
	river.WorkerDefaults[FetchIssueCommitsArgs]
	p *Platform
}

// devSummary is the development panel's summary of an issue. Its
// byInstanceType keys are the applicationType values the detail request
// takes; they name the integration (e.g. GitHub's changed in 2026), so they
// are read rather than hard-coded.
type devSummary struct {
	Summary struct {
		Repository struct {
			ByInstanceType map[string]struct {
				Count int `json:"count"`
			} `json:"byInstanceType"`
		} `json:"repository"`
	} `json:"summary"`
}

type devDetail struct {
	Detail []struct {
		Repositories []struct {
			URL     string `json:"url"`
			Commits []struct {
				ID string `json:"id"`
			} `json:"commits"`
		} `json:"repositories"`
	} `json:"detail"`
}

func (w *fetchIssueCommitsWorker) Work(ctx context.Context, job *river.Job[FetchIssueCommitsArgs]) error {
	a := job.Args
	issue := url.QueryEscape(a.IssueID)

	fetchDetails := func(keys []string, tolerateNotFound bool) ([]devDetail, bool, error) {
		var details []devDetail
		for _, k := range keys {
			var d devDetail
			path := "/rest/dev-status/latest/issue/detail?dataType=repository&issueId=" + issue + "&applicationType=" + url.QueryEscape(k)
			if tolerateNotFound {
				found, err := w.p.client.Get(ctx, a.CredentialID, a.SiteURL, path, &d)
				if err != nil {
					return nil, false, err
				}
				if !found {
					return nil, false, nil // deleted issue
				}
			} else {
				if err := w.p.client.mustGet(ctx, a.Site, path, &d); err != nil {
					return nil, false, err
				}
			}
			details = append(details, d)
		}
		return details, true, nil
	}

	var shas, repos []string
	if len(a.ApplicationTypes) > 0 {
		details, found, err := fetchDetails(a.ApplicationTypes, true)
		if err != nil || !found {
			return err
		}
		shas, repos = issueCommits(details)
	}
	// Fall back to live /summary whenever ApplicationTypes was absent or when
	// cached applicationType keys yielded zero commits (e.g. casing/alias
	// mismatch), so cached keys can never wipe stored commits.
	if len(shas) == 0 {
		var sum devSummary
		found, err := w.p.client.Get(ctx, a.CredentialID, a.SiteURL, "/rest/dev-status/latest/issue/summary?issueId="+issue, &sum)
		if err != nil || !found {
			return err // a deleted issue is skipped
		}
		keys := make([]string, 0, len(sum.Summary.Repository.ByInstanceType))
		for k, v := range sum.Summary.Repository.ByInstanceType {
			if v.Count > 0 {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		details, _, err := fetchDetails(keys, false)
		if err != nil {
			return err
		}
		shas, repos = issueCommits(details)
	}
	return pgx.BeginFunc(ctx, w.p.deps.DB, func(tx pgx.Tx) error {
		return w.p.q.WithTx(tx).ReplaceIssueCommits(ctx, sqlc.ReplaceIssueCommitsParams{
			SiteID: a.SiteID, IssueJiraID: a.IssueID, Shas: shas, RepositoryURLs: repos,
		})
	})
}

var shaRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// issueCommits flattens development-panel details into (sha, repository
// URL) pairs without duplicates. Only full git SHAs are kept, and URLs are
// normalised like git's repository URLs so they can be joined.
func issueCommits(details []devDetail) (shas, repos []string) {
	seen := map[[2]string]bool{}
	for _, d := range details {
		for _, dd := range d.Detail {
			for _, r := range dd.Repositories {
				repo := normalizeRepositoryURL(r.URL)
				for _, c := range r.Commits {
					sha := strings.ToLower(c.ID)
					if !shaRE.MatchString(sha) || seen[[2]string{sha, repo}] {
						continue
					}
					seen[[2]string{sha, repo}] = true
					shas, repos = append(shas, sha), append(repos, repo)
				}
			}
		}
	}
	return shas, repos
}

// normalizeRepositoryURL lower-cases the host and drops a trailing slash or
// .git, matching the canonical URLs in repositories.url.
func normalizeRepositoryURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return raw
	}
	return "https://" + strings.ToLower(u.Host) + "/" + strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
}

// write stores b (if any) and inserts jobs in one transaction.
func (p *Platform) write(ctx context.Context, row *rivertype.JobRow, b *batch, jobs []river.InsertManyParams) error {
	return pgx.BeginFunc(ctx, p.deps.DB, func(tx pgx.Tx) error {
		if b != nil {
			if err := b.write(ctx, p.q.WithTx(tx)); err != nil {
				return err
			}
		}
		_, err := jobkit.FromJob(ctx, row).Enqueue(ctx, tx, jobs...)
		return err
	})
}

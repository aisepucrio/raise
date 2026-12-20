package jira

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"raise/internal/jobkit"
	"raise/internal/platform/jira/sqlc"
)

// REST response types: the subset of each object that is modelled in
// columns. The object's full JSON is kept in raw_payload.

// node decodes a T and keeps the raw JSON it was decoded from.
type node[T any] struct {
	V   T
	Raw json.RawMessage
}

func (n *node[T]) UnmarshalJSON(b []byte) error {
	n.Raw = append(json.RawMessage(nil), b...)
	return json.Unmarshal(b, &n.V)
}

// jiraTime decodes Jira's timestamps, which have a numeric offset without a
// colon ("2024-01-15T10:30:00.000+0000"), and RFC 3339 ones (sprints).
type jiraTime struct{ time.Time }

var timeLayouts = []string{"2006-01-02T15:04:05.000-0700", "2006-01-02T15:04:05-0700", time.RFC3339Nano}

func (t *jiraTime) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" || s == "" {
		return nil
	}
	for _, layout := range timeLayouts {
		if v, err := time.Parse(layout, s); err == nil {
			t.Time = v
			return nil
		}
	}
	return fmt.Errorf("unrecognised Jira timestamp %q", s)
}

func (t jiraTime) ptr() *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t.Time
}

// flexID decodes an ID that Jira sends as a string or as a number (sprint
// and board IDs are numbers).
type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	*f = flexID(strings.Trim(string(b), `"`))
	if *f == "null" {
		*f = ""
	}
	return nil
}

type named struct {
	Name string `json:"name"`
}

type idRef struct {
	ID string `json:"id"`
}

type restUser struct {
	AccountID    string  `json:"accountId"`
	DisplayName  *string `json:"displayName"`
	EmailAddress *string `json:"emailAddress"`
	AccountType  *string `json:"accountType"`
	TimeZone     *string `json:"timeZone"`
	Active       *bool   `json:"active"`
}

type restIssue struct {
	ID     string          `json:"id"`
	Key    string          `json:"key"`
	Fields json.RawMessage `json:"fields"`
}

type issueFields struct {
	Summary   string `json:"summary"`
	IssueType struct {
		Name    string `json:"name"`
		Subtask bool   `json:"subtask"`
	} `json:"issuetype"`
	Parent      *idRef          `json:"parent"`
	Project     idRef           `json:"project"`
	Description json.RawMessage `json:"description"`
	Status      struct {
		Name           string `json:"name"`
		StatusCategory *struct {
			Key string `json:"key"`
		} `json:"statusCategory"`
	} `json:"status"`
	Priority             *named          `json:"priority"`
	Resolution           *named          `json:"resolution"`
	Creator              *node[restUser] `json:"creator"`
	Reporter             *node[restUser] `json:"reporter"`
	Assignee             *node[restUser] `json:"assignee"`
	Labels               []string        `json:"labels"`
	Components           []named         `json:"components"`
	FixVersions          []named         `json:"fixVersions"`
	DueDate              *string         `json:"duedate"`
	TimeOriginalEstimate *int64          `json:"timeoriginalestimate"`
	TimeEstimate         *int64          `json:"timeestimate"`
	TimeSpent            *int64          `json:"timespent"`
	Votes                struct {
		Votes int32 `json:"votes"`
	} `json:"votes"`
	Watches struct {
		WatchCount int32 `json:"watchCount"`
	} `json:"watches"`
	Created        jiraTime   `json:"created"`
	Updated        jiraTime   `json:"updated"`
	ResolutionDate jiraTime   `json:"resolutiondate"`
	Comment        *page      `json:"comment"`
	Worklog        *page      `json:"worklog"`
	IssueLinks     []restLink `json:"issuelinks"`
}

// page is an offset-paged list of comments or worklogs: Jira names the
// list after the resource.
type page struct {
	StartAt  int                 `json:"startAt"`
	Total    int                 `json:"total"`
	Comments []node[restComment] `json:"comments"`
	Worklogs []node[restWorklog] `json:"worklogs"`
}

// next is the offset after this page.
func (p page) next() int { return p.StartAt + len(p.Comments) + len(p.Worklogs) }

type restComment struct {
	ID           string          `json:"id"`
	Author       *node[restUser] `json:"author"`
	UpdateAuthor *node[restUser] `json:"updateAuthor"`
	Body         json.RawMessage `json:"body"`
	Created      jiraTime        `json:"created"`
	Updated      jiraTime        `json:"updated"`
}

type restWorklog struct {
	ID               string          `json:"id"`
	Author           *node[restUser] `json:"author"`
	Comment          json.RawMessage `json:"comment"`
	TimeSpentSeconds int64           `json:"timeSpentSeconds"`
	Started          jiraTime        `json:"started"`
	Created          jiraTime        `json:"created"`
	Updated          jiraTime        `json:"updated"`
}

type restLink struct {
	ID           string `json:"id"`
	Type         named  `json:"type"`
	InwardIssue  *idRef `json:"inwardIssue"`
	OutwardIssue *idRef `json:"outwardIssue"`
}

type restSprint struct {
	ID           flexID   `json:"id"`
	BoardID      flexID   `json:"boardId"`
	Name         string   `json:"name"`
	Goal         *string  `json:"goal"`
	State        string   `json:"state"`
	StartDate    jiraTime `json:"startDate"`
	EndDate      jiraTime `json:"endDate"`
	CompleteDate jiraTime `json:"completeDate"`
}

type restChangelogs struct {
	IssueChangeLogs []struct {
		IssueID         string `json:"issueId"`
		ChangeHistories []struct {
			ID      string          `json:"id"`
			Author  *node[restUser] `json:"author"`
			Created jiraTime        `json:"created"`
			Items   []struct {
				Field      string  `json:"field"`
				FieldID    *string `json:"fieldId"`
				FieldType  *string `json:"fieldtype"`
				From       *string `json:"from"`
				FromString *string `json:"fromString"`
				To         *string `json:"to"`
				ToString   *string `json:"toString"`
			} `json:"items"`
		} `json:"changeHistories"`
	} `json:"issueChangeLogs"`
	NextPageToken string `json:"nextPageToken"`
}

// Page sizes of the offset-paged issue resources (the APIs' maximums are
// 100 comments and 5,000 worklogs).
const (
	commentPageSize = 100
	worklogPageSize = 1000
)

// batch accumulates the rows of one job and the jobs it fans out, and
// writes them in one transaction.
type batch struct {
	site    Site
	fields  Fields
	commits bool

	users       map[string]sqlc.UpsertUserParams
	sprints     map[string]sqlc.UpsertSprintParams
	issues      []sqlc.UpsertIssueParams
	comments    []sqlc.UpsertCommentParams
	worklogs    []sqlc.UpsertWorklogParams
	links       map[string]sqlc.UpsertLinkParams // by link ID and issue
	linkSyncs   []sqlc.DeleteStaleLinksParams
	issueSprint []sqlc.InsertIssueSprintParams
	sprintSyncs []sqlc.DeleteStaleIssueSprintsParams
	changes     []sqlc.InsertChangeParams
	changeItems []sqlc.InsertChangeItemParams
	noCommits   []sqlc.DeleteIssueCommitsParams

	jobs []river.InsertManyParams
	err  error
}

func newBatch(site Site, fields Fields, commits bool) *batch {
	return &batch{
		site: site, fields: fields, commits: commits,
		users: map[string]sqlc.UpsertUserParams{}, sprints: map[string]sqlc.UpsertSprintParams{},
		links: map[string]sqlc.UpsertLinkParams{},
	}
}

func (b *batch) fail(err error) {
	if err != nil && b.err == nil {
		b.err = err
	}
}

// user records an embedded user and returns its account ID.
func (b *batch) user(u *node[restUser]) *string {
	if u == nil || u.V.AccountID == "" {
		return nil
	}
	v := u.V
	b.users[v.AccountID] = sqlc.UpsertUserParams{
		SiteID: b.site.SiteID, AccountID: v.AccountID, DisplayName: v.DisplayName,
		EmailAddress: emptyToNil(v.EmailAddress), AccountType: v.AccountType, TimeZone: v.TimeZone,
		IsActive: v.Active, RawPayload: u.Raw,
	}
	return &v.AccountID
}

// addIssue maps one issue of a FetchIssues response, and fans out the pages
// of its comments and worklogs that the response didn't include.
func (b *batch) addIssue(is restIssue) {
	var f issueFields
	if err := json.Unmarshal(is.Fields, &f); err != nil {
		b.fail(fmt.Errorf("decode issue %s: %w", is.Key, err))
		return
	}
	var custom map[string]json.RawMessage
	b.fail(json.Unmarshal(is.Fields, &custom))

	row := sqlc.UpsertIssueParams{
		SiteID: b.site.SiteID, JiraID: is.ID, Key: is.Key, ProjectJiraID: f.Project.ID,
		IssueTypeName: f.IssueType.Name, IsSubtask: f.IssueType.Subtask, Summary: f.Summary,
		StatusName: f.Status.Name, CreatorAccountID: b.user(f.Creator), ReporterAccountID: b.user(f.Reporter),
		AssigneeAccountID: b.user(f.Assignee), LabelNames: nonNil(f.Labels), ComponentNames: names(f.Components),
		FixVersionNames: names(f.FixVersions), OriginalEstimateSeconds: f.TimeOriginalEstimate,
		RemainingEstimateSeconds: f.TimeEstimate, TimeSpentSeconds: f.TimeSpent,
		VoteCount: f.Votes.Votes, WatchCount: f.Watches.WatchCount,
		JiraCreatedAt: f.Created.Time, JiraUpdatedAt: f.Updated.Time, JiraResolvedAt: f.ResolutionDate.ptr(),
	}
	if f.Parent != nil {
		row.ParentJiraID = &f.Parent.ID
	}
	if adf := nullJSON(f.Description); adf != nil {
		row.DescriptionAdf, row.DescriptionText = adf, new(adfText(adf))
	}
	if f.Status.StatusCategory != nil {
		row.StatusCategory = &f.Status.StatusCategory.Key
	}
	if f.Priority != nil {
		row.PriorityName = &f.Priority.Name
	}
	if f.Resolution != nil {
		row.ResolutionName = &f.Resolution.Name
	}
	if f.DueDate != nil {
		d, err := time.Parse(time.DateOnly, *f.DueDate)
		b.fail(err)
		row.DueDate = pgtype.Date{Time: d, Valid: err == nil}
	}
	if f.Comment != nil {
		row.CommentCount = int32(f.Comment.Total)
		b.addComments(is.ID, f.Comment.Comments)
		b.morePages(is.ID, ResourceComments, *f.Comment)
	}
	if f.Worklog != nil {
		b.addWorklogs(is.ID, f.Worklog.Worklogs)
		b.morePages(is.ID, ResourceWorklogs, *f.Worklog)
	}

	keepLinks := []string{}
	for _, l := range f.IssueLinks {
		// The issue is the other side of the issue the link names: with an
		// outward issue it is the inward one ("this blocks that").
		link := sqlc.UpsertLinkParams{
			SiteID: b.site.SiteID, JiraID: l.ID, LinkTypeName: l.Type.Name,
			IssueJiraID: is.ID, JiraUpdatedAt: f.Updated.Time,
		}
		switch {
		case l.OutwardIssue != nil:
			link.OutwardIssueJiraID, link.InwardIssueJiraID = is.ID, l.OutwardIssue.ID
		case l.InwardIssue != nil:
			link.OutwardIssueJiraID, link.InwardIssueJiraID = l.InwardIssue.ID, is.ID
		default:
			continue
		}
		// Both issues of a link may be in the batch; each writes it under
		// its own snapshot.
		b.links[l.ID+"/"+is.ID] = link
		keepLinks = append(keepLinks, l.ID)
	}
	b.linkSyncs = append(b.linkSyncs, sqlc.DeleteStaleLinksParams{
		SiteID: b.site.SiteID, IssueJiraID: is.ID, Keep: keepLinks, JiraUpdatedAt: f.Updated.Time,
	})

	keepSprints := []string{}
	for _, field := range b.fields.Sprint {
		var sprints []node[restSprint]
		if v := nullJSON(custom[field]); v != nil {
			if err := json.Unmarshal(v, &sprints); err != nil {
				b.fail(fmt.Errorf("decode sprints of %s: %w", is.Key, err))
			}
		}
		for _, s := range sprints {
			b.addSprint(s)
			b.issueSprint = append(b.issueSprint, sqlc.InsertIssueSprintParams{
				SiteID: b.site.SiteID, IssueJiraID: is.ID, SprintJiraID: string(s.V.ID), JiraUpdatedAt: f.Updated.Time,
			})
			keepSprints = append(keepSprints, string(s.V.ID))
		}
	}
	b.sprintSyncs = append(b.sprintSyncs, sqlc.DeleteStaleIssueSprintsParams{
		SiteID: b.site.SiteID, IssueJiraID: is.ID, Keep: keepSprints, JiraUpdatedAt: f.Updated.Time,
	})

	if b.commits && b.fields.Development != "" {
		if ok, appTypes := devStatusInfo(custom[b.fields.Development]); ok {
			b.jobs = append(b.jobs, jobkit.Job(FetchIssueCommitsArgs{
				Site: b.site, IssueID: is.ID, ApplicationTypes: appTypes,
			}))
		} else {
			// Commits stored by an earlier run may have been unlinked.
			b.noCommits = append(b.noCommits, sqlc.DeleteIssueCommitsParams{
				SiteID: b.site.SiteID, IssueJiraID: is.ID, JiraUpdatedAt: f.Updated.Time,
			})
		}
	}

	raw, err := issuePayloadFromMap(is.ID, is.Key, custom)
	b.fail(err)
	row.RawPayload = raw
	b.issues = append(b.issues, row)
}

// morePages enqueues the next page of an issue resource after p. Subsequent
// pages chain off the actual returned count in fetchIssuePageWorker so Jira
// clamping maxResults can never cause silent gaps.
func (b *batch) morePages(issueID, resource string, p page) {
	if next := p.next(); next < p.Total && next > p.StartAt {
		b.jobs = append(b.jobs, jobkit.Job(FetchIssuePageArgs{Site: b.site, IssueID: issueID, Resource: resource, StartAt: next}))
	}
}

func (b *batch) addSprint(s node[restSprint]) {
	v := s.V
	row := sqlc.UpsertSprintParams{
		SiteID: b.site.SiteID, JiraID: string(v.ID), Name: v.Name, Goal: emptyToNil(v.Goal), State: v.State,
		JiraStartsAt: v.StartDate.ptr(), JiraEndsAt: v.EndDate.ptr(), JiraCompletedAt: v.CompleteDate.ptr(),
		RawPayload: s.Raw,
	}
	if v.BoardID != "" {
		row.BoardJiraID = new(string(v.BoardID))
	}
	b.sprints[row.JiraID] = row
}

func (b *batch) addComments(issueID string, comments []node[restComment]) {
	for _, c := range comments {
		v := c.V
		row := sqlc.UpsertCommentParams{
			SiteID: b.site.SiteID, JiraID: v.ID, IssueJiraID: issueID, AuthorAccountID: b.user(v.Author),
			UpdateAuthorAccountID: b.user(v.UpdateAuthor), JiraCreatedAt: v.Created.Time,
			JiraUpdatedAt: v.Updated.Time, RawPayload: c.Raw,
		}
		if adf := nullJSON(v.Body); adf != nil {
			row.BodyAdf, row.BodyText = adf, new(adfText(adf))
		}
		b.comments = append(b.comments, row)
	}
}

func (b *batch) addWorklogs(issueID string, worklogs []node[restWorklog]) {
	for _, w := range worklogs {
		v := w.V
		row := sqlc.UpsertWorklogParams{
			SiteID: b.site.SiteID, JiraID: v.ID, IssueJiraID: issueID, AuthorAccountID: b.user(v.Author),
			TimeSpentSeconds: v.TimeSpentSeconds, JiraStartedAt: v.Started.Time, JiraCreatedAt: v.Created.Time,
			JiraUpdatedAt: v.Updated.Time, RawPayload: w.Raw,
		}
		if adf := nullJSON(v.Comment); adf != nil {
			row.CommentText = new(adfText(adf))
		}
		b.worklogs = append(b.worklogs, row)
	}
}

func (b *batch) addChangelogs(c restChangelogs) {
	for _, issue := range c.IssueChangeLogs {
		for _, h := range issue.ChangeHistories {
			b.changes = append(b.changes, sqlc.InsertChangeParams{
				SiteID: b.site.SiteID, JiraID: h.ID, IssueJiraID: issue.IssueID,
				AuthorAccountID: b.user(h.Author), JiraCreatedAt: h.Created.Time,
			})
			for i, it := range h.Items {
				b.changeItems = append(b.changeItems, sqlc.InsertChangeItemParams{
					SiteID: b.site.SiteID, ChangeJiraID: h.ID, Position: int32(i), FieldName: it.Field,
					FieldID: it.FieldID, FieldType: it.FieldType, FromValue: it.From, ToValue: it.To,
					FromDisplay: it.FromString, ToDisplay: it.ToString,
				})
			}
		}
	}
}

// write stores every accumulated row. Rows shared between concurrent jobs
// (users, sprints, links) are written first and in key order, so
// transactions lock them in the same order and can't deadlock.
func (b *batch) write(ctx context.Context, q *sqlc.Queries) error {
	if b.err != nil {
		return b.err
	}
	for _, run := range []func() error{
		func() error { return execBatch(ctx, q.UpsertUser, sorted(b.users)) },
		func() error { return execBatch(ctx, q.UpsertSprint, sorted(b.sprints)) },
		func() error { return execBatch(ctx, q.UpsertIssue, b.issues) },
		func() error { return execBatch(ctx, q.UpsertComment, b.comments) },
		func() error { return execBatch(ctx, q.UpsertWorklog, b.worklogs) },
		func() error { return execBatch(ctx, q.UpsertLink, sorted(b.links)) },
		func() error { return execBatch(ctx, q.DeleteStaleLinks, b.linkSyncs) },
		func() error { return execBatch(ctx, q.InsertIssueSprint, b.issueSprint) },
		func() error { return execBatch(ctx, q.DeleteStaleIssueSprints, b.sprintSyncs) },
		func() error { return execBatch(ctx, q.InsertChange, b.changes) },
		func() error { return execBatch(ctx, q.InsertChangeItem, b.changeItems) },
		func() error { return execBatch(ctx, q.DeleteIssueCommits, b.noCommits) },
	} {
		if err := run(); err != nil {
			return err
		}
	}
	return nil
}

func sorted[V any](m map[string]V) []V {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, cmp.Compare)
	out := make([]V, len(keys))
	for i, k := range keys {
		out[i] = m[k]
	}
	return out
}

type batchResults interface {
	Exec(func(int, error))
	Close() error
}

// execBatch sends one sqlc :batchexec query for all params and returns the
// first error.
func execBatch[P any, R batchResults](ctx context.Context, send func(context.Context, []P) R, params []P) error {
	if len(params) == 0 {
		return nil
	}
	res := send(ctx, params)
	var first error
	res.Exec(func(_ int, err error) {
		if err != nil && first == nil {
			first = err
		}
	})
	if err := res.Close(); err != nil && first == nil {
		first = err
	}
	return first
}

// issuePayloadFromMap builds the issue's raw_payload from an already-decoded
// fields map, stripping comments and worklogs (which have their own tables)
// without re-unmarshaling is.Fields.
func issuePayloadFromMap(id, key string, fields map[string]json.RawMessage) (json.RawMessage, error) {
	delete(fields, "comment")
	delete(fields, "worklog")
	return json.Marshal(map[string]any{"id": id, "key": key, "fields": fields})
}

// devRepositoryCount finds the repository count in the development field's
// value, a string such as "{repository={count=2, ...}, json={...
// \"repository\":{\"overall\":{\"count\":2,...". The format is not
// documented, so an unrecognised value counts as having commits.
var devRepositoryCount = regexp.MustCompile(`repository=\{count=(\d+)|"repository":\{"overall":\{"count":(\d+)`)

// hasCommits reports whether an issue's development field says it has
// linked commits.
func hasCommits(raw json.RawMessage) bool {
	ok, _ := devStatusInfo(raw)
	return ok
}

// devStatusInfo inspects an issue's development custom field and reports
// whether it has linked commits and, when the embedded JSON summary is
// non-stale, complete and internally consistent, the sorted applicationType
// keys with count > 0 so fetchIssueCommitsWorker can skip
// /rest/dev-status/latest/issue/summary.
func devStatusInfo(raw json.RawMessage) (bool, []string) {
	var s string
	if raw == nil || json.Unmarshal(raw, &s) != nil || s == "" || s == "{}" {
		return false, nil
	}
	if _, after, found := strings.Cut(s, "json="); found {
		if j := extractJSONObject(after); j != "" {
			var parsed struct {
				CachedValue struct {
					Errors  []any `json:"errors"`
					Summary struct {
						Repository struct {
							Overall struct {
								Count *int `json:"count"`
							} `json:"overall"`
							ByInstanceType map[string]struct {
								Count int `json:"count"`
							} `json:"byInstanceType"`
						} `json:"repository"`
					} `json:"summary"`
				} `json:"cachedValue"`
				IsStale *bool `json:"isStale"`
			}
			if json.Unmarshal([]byte(j), &parsed) == nil &&
				len(parsed.CachedValue.Errors) == 0 &&
				parsed.IsStale != nil && !*parsed.IsStale &&
				parsed.CachedValue.Summary.Repository.Overall.Count != nil {
				overall := *parsed.CachedValue.Summary.Repository.Overall.Count
				var appTypes []string
				bySum := 0
				for k, v := range parsed.CachedValue.Summary.Repository.ByInstanceType {
					if v.Count > 0 {
						appTypes = append(appTypes, k)
						bySum += v.Count
					}
				}
				slices.Sort(appTypes)
				if overall == 0 && bySum == 0 {
					return false, nil
				}
				if overall > 0 && len(appTypes) > 0 && bySum == overall {
					return true, appTypes
				}
				// Incomplete or inconsistent cached summary: fall back to live /summary.
				if overall > 0 || bySum > 0 {
					return true, nil
				}
			}
		}
	}
	if m := devRepositoryCount.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1] + m[2])
		return n > 0, nil
	}
	return strings.Contains(s, "repository"), nil
}

// extractJSONObject returns the balanced top-level JSON object starting at s[0]
// ('{'), or "" if s does not start with a complete JSON object.
func extractJSONObject(s string) string {
	if len(s) == 0 || s[0] != '{' {
		return ""
	}
	depth, inString, escaped := 0, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[:i+1]
			}
		}
	}
	return ""
}

func names(ns []named) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.Name
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nullJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return raw
}

func emptyToNil(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

// ---- Atlassian Document Format ----

// adfBlocks are the ADF nodes rendered on their own lines.
var adfBlocks = map[string]bool{
	"paragraph": true, "heading": true, "blockquote": true, "codeBlock": true, "listItem": true,
	"taskItem": true, "decisionItem": true, "tableRow": true, "rule": true, "panel": true,
	"mediaSingle": true, "mediaGroup": true, "expand": true, "nestedExpand": true, "blockCard": true,
}

type adfNode struct {
	Type    string    `json:"type"`
	Text    string    `json:"text"`
	Content []adfNode `json:"content"`
	Attrs   struct {
		Text      string `json:"text"`
		ShortName string `json:"shortName"`
		URL       string `json:"url"`
	} `json:"attrs"`
}

// adfText renders a rich-text document as plain text for analysis: text,
// mentions, emoji and links, with blocks on separate lines and table cells
// separated by tabs. A plain string (older API versions) is returned as is.
func adfText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var doc adfNode
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	var sb strings.Builder
	renderADF(&sb, doc)
	lines := strings.Split(sb.String(), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	out := strings.Join(lines, "\n")
	for strings.Contains(out, "\n\n\n") {
		out = strings.ReplaceAll(out, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(out)
}

func renderADF(sb *strings.Builder, n adfNode) {
	switch n.Type {
	case "text":
		sb.WriteString(n.Text)
	case "hardBreak":
		sb.WriteString("\n")
	case "mention", "status":
		sb.WriteString(n.Attrs.Text)
	case "emoji":
		sb.WriteString(cmp.Or(n.Attrs.Text, n.Attrs.ShortName))
	case "inlineCard", "blockCard", "embedCard":
		sb.WriteString(n.Attrs.URL)
	case "tableCell", "tableHeader":
		// A cell's paragraphs stay on the row's line.
		var cell strings.Builder
		for _, c := range n.Content {
			renderADF(&cell, c)
		}
		sb.WriteString(strings.ReplaceAll(strings.TrimSpace(cell.String()), "\n", " "))
		sb.WriteString("\t")
		return
	}
	for _, c := range n.Content {
		renderADF(sb, c)
	}
	// Nested blocks (a paragraph in a list item) end one line, not two.
	if adfBlocks[n.Type] && !strings.HasSuffix(sb.String(), "\n") {
		sb.WriteString("\n")
	}
}

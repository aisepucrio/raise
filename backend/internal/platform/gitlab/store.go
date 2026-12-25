package gitlab

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/riverqueue/river"

	"raise/internal/jobkit"
	"raise/internal/platform/gitlab/sqlc"
)

// gitlab_notes.noteable_type values.
const (
	noteableIssue        = "issue"
	noteableMergeRequest = "merge_request"
)

// GraphQL response types: the subset of each node that is modelled in
// columns. The node's full JSON is kept in raw_payload, minus nested
// connections that are stored in their own tables.

// node decodes a T and keeps the raw JSON it was decoded from.
type node[T any] struct {
	V   T
	Raw json.RawMessage
}

func (n *node[T]) UnmarshalJSON(b []byte) error {
	n.Raw = append(json.RawMessage(nil), b...)
	return json.Unmarshal(b, &n.V)
}

type gqlPageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

type conn[T any] struct {
	PageInfo gqlPageInfo `json:"pageInfo"`
	Nodes    []T         `json:"nodes"`
}

// gid decodes a global ID ("gid://gitlab/DiffNote/42") to its number.
type gid int64

func (g *gid) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	n, err := strconv.ParseInt(s[strings.LastIndex(s, "/")+1:], 10, 64)
	if err != nil {
		return fmt.Errorf("global ID %q has no number", s)
	}
	*g = gid(n)
	return nil
}

// iid decodes an issue or merge request number, which GraphQL sends as a
// string.
type iid int32

func (i *iid) UnmarshalJSON(b []byte) error {
	n, err := strconv.ParseInt(strings.Trim(string(b), `"`), 10, 32)
	*i = iid(n)
	return err
}

type gqlActor struct {
	Username string `json:"username"`
}

type gqlPath struct {
	FullPath string `json:"fullPath"`
}

type gqlProject struct {
	ID          gid      `json:"id"`
	FullPath    string   `json:"fullPath"`
	Description *string  `json:"description"`
	Visibility  string   `json:"visibility"`
	Archived    bool     `json:"archived"`
	IsForked    bool     `json:"isForked"`
	ForkedFrom  *gqlPath `json:"forkedFrom"`
	Topics      []string `json:"topics"`
	Languages   []struct {
		Name  string  `json:"name"`
		Share float64 `json:"share"`
	} `json:"languages"`
	Repository *struct {
		RootRef *string `json:"rootRef"`
	} `json:"repository"`
	StarCount              int32      `json:"starCount"`
	ForksCount             int32      `json:"forksCount"`
	OpenIssuesCount        *int32     `json:"openIssuesCount"`
	OpenMergeRequestsCount *int32     `json:"openMergeRequestsCount"`
	CreatedAt              time.Time  `json:"createdAt"`
	UpdatedAt              time.Time  `json:"updatedAt"`
	LastActivityAt         *time.Time `json:"lastActivityAt"`
}

// gqlItem holds the fields issues and merge requests share.
type gqlItem struct {
	ID          gid            `json:"id"`
	IID         iid            `json:"iid"`
	Title       string         `json:"title"`
	Description *string        `json:"description"`
	State       string         `json:"state"`
	Author      *gqlActor      `json:"author"`
	Assignees   conn[gqlActor] `json:"assignees"`
	Labels      conn[struct {
		Title string `json:"title"`
	}] `json:"labels"`
	Milestone *struct {
		Title string `json:"title"`
	} `json:"milestone"`
	UserNotesCount int32               `json:"userNotesCount"`
	Upvotes        int32               `json:"upvotes"`
	Downvotes      int32               `json:"downvotes"`
	CreatedAt      time.Time           `json:"createdAt"`
	UpdatedAt      time.Time           `json:"updatedAt"`
	ClosedAt       *time.Time          `json:"closedAt"`
	Notes          conn[node[gqlNote]] `json:"notes"`
}

type gqlIssue struct {
	gqlItem
	Type         string `json:"type"`
	Confidential bool   `json:"confidential"`
}

type gqlMergeRequest struct {
	gqlItem
	Draft            bool           `json:"draft"`
	MergedAt         *time.Time     `json:"mergedAt"`
	MergeUser        *gqlActor      `json:"mergeUser"`
	Reviewers        conn[gqlActor] `json:"reviewers"`
	ApprovedBy       conn[gqlActor] `json:"approvedBy"`
	SourceBranch     string         `json:"sourceBranch"`
	TargetBranch     string         `json:"targetBranch"`
	SourceProject    *gqlPath       `json:"sourceProject"`
	DiffHeadSha      *string        `json:"diffHeadSha"`
	MergeCommitSha   *string        `json:"mergeCommitSha"`
	CommitCount      *int32         `json:"commitCount"`
	DiffStatsSummary *struct {
		Additions int32 `json:"additions"`
		Deletions int32 `json:"deletions"`
		FileCount int32 `json:"fileCount"`
	} `json:"diffStatsSummary"`
	Commits conn[gqlCommitRef] `json:"commits"`
}

type gqlCommitRef struct {
	Sha string `json:"sha"`
}

type gqlNote struct {
	ID                 gid       `json:"id"`
	System             bool      `json:"system"`
	Internal           bool      `json:"internal"`
	Body               string    `json:"body"`
	Author             *gqlActor `json:"author"`
	SystemNoteMetadata *struct {
		Action *string `json:"action"`
	} `json:"systemNoteMetadata"`
	Discussion *struct {
		ID string `json:"id"`
	} `json:"discussion"`
	Resolvable bool `json:"resolvable"`
	Resolved   bool `json:"resolved"`
	Position   *struct {
		FilePath string `json:"filePath"`
		OldLine  *int32 `json:"oldLine"`
		NewLine  *int32 `json:"newLine"`
	} `json:"position"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type gqlUser struct {
	ID           gid        `json:"id"`
	Username     string     `json:"username"`
	Name         string     `json:"name"`
	State        string     `json:"state"`
	Bot          bool       `json:"bot"`
	PublicEmail  *string    `json:"publicEmail"`
	Location     *string    `json:"location"`
	Organization *string    `json:"organization"`
	JobTitle     *string    `json:"jobTitle"`
	CreatedAt    *time.Time `json:"createdAt"`
}

func projectRow(repoID int64, n node[gqlProject]) (sqlc.UpsertProjectParams, error) {
	v := n.V
	langs := map[string]float64{}
	for _, l := range v.Languages {
		langs[l.Name] = l.Share
	}
	langJSON, err := json.Marshal(langs)
	if err != nil {
		return sqlc.UpsertProjectParams{}, err
	}
	row := sqlc.UpsertProjectParams{
		RepositoryID: repoID, GitlabID: int64(v.ID), PathWithNamespace: v.FullPath,
		Description: emptyToNil(v.Description), Visibility: v.Visibility, LanguagePercentages: langJSON,
		TopicNames: append([]string{}, v.Topics...), IsArchived: v.Archived, IsFork: v.IsForked,
		StarCount: v.StarCount, ForkCount: v.ForksCount, OpenIssueCount: v.OpenIssuesCount,
		OpenMergeRequestCount: v.OpenMergeRequestsCount, GitlabCreatedAt: v.CreatedAt, GitlabUpdatedAt: v.UpdatedAt,
		GitlabLastActivityAt: v.LastActivityAt, RawPayload: n.Raw,
	}
	if v.Repository != nil {
		row.DefaultBranch = emptyToNil(v.Repository.RootRef)
	}
	if v.ForkedFrom != nil {
		row.ParentPathWithNamespace = &v.ForkedFrom.FullPath
	}
	return row, nil
}

// batch accumulates the rows and follow-up jobs produced by one job, so they
// are written and enqueued in a single transaction.
type batch struct {
	project       Project
	issues        []sqlc.UpsertIssueParams
	mergeRequests []sqlc.UpsertMergeRequestParams
	commits       []sqlc.UpsertMergeRequestCommitParams
	commitTrims   []sqlc.TrimMergeRequestCommitsParams
	notes         []sqlc.UpsertNoteParams
	jobs          []river.InsertManyParams
	err           error
}

func (b *batch) addIssue(n node[gqlIssue]) {
	v := n.V
	number := int32(v.IID)
	b.issues = append(b.issues, sqlc.UpsertIssueParams{
		RepositoryID: b.project.RepositoryID, Number: number, GitlabID: int64(v.ID), Title: v.Title,
		Description: emptyToNil(v.Description), State: v.State, IssueType: strings.ToLower(v.Type),
		AuthorUsername: username(v.Author), LabelNames: v.labelNames(), AssigneeUsernames: usernames(v.Assignees),
		MilestoneTitle: v.milestoneTitle(), CommentCount: v.UserNotesCount, UpvoteCount: v.Upvotes,
		DownvoteCount: v.Downvotes, IsConfidential: v.Confidential, GitlabCreatedAt: v.CreatedAt,
		GitlabUpdatedAt: v.UpdatedAt, GitlabClosedAt: v.ClosedAt, RawPayload: b.strip(n.Raw),
	})
	b.addNotes(noteableIssue, number, v.Notes)
}

func (b *batch) addMergeRequest(n node[gqlMergeRequest]) {
	v := n.V
	number := int32(v.IID)
	row := sqlc.UpsertMergeRequestParams{
		RepositoryID: b.project.RepositoryID, Number: number, GitlabID: int64(v.ID), Title: v.Title,
		Description: emptyToNil(v.Description), State: v.State, IsDraft: v.Draft,
		AuthorUsername: username(v.Author), LabelNames: v.labelNames(),
		AssigneeUsernames: usernames(v.Assignees), ReviewerUsernames: usernames(v.Reviewers),
		ApproverUsernames: usernames(v.ApprovedBy), MilestoneTitle: v.milestoneTitle(),
		SourceBranch: v.SourceBranch, TargetBranch: v.TargetBranch,
		HeadSha: emptyToNil(v.DiffHeadSha), MergeCommitSha: emptyToNil(v.MergeCommitSha), CommitCount: v.CommitCount,
		CommentCount: v.UserNotesCount, UpvoteCount: v.Upvotes, DownvoteCount: v.Downvotes,
		GitlabCreatedAt: v.CreatedAt, GitlabUpdatedAt: v.UpdatedAt, GitlabMergedAt: v.MergedAt,
		GitlabClosedAt: v.ClosedAt, RawPayload: b.strip(n.Raw),
	}
	// On an open merge request, mergeUser is who set it to auto-merge.
	if v.State == "merged" {
		row.MergedByUsername = username(v.MergeUser)
	}
	if v.SourceProject != nil {
		row.SourcePathWithNamespace = &v.SourceProject.FullPath
	}
	if s := v.DiffStatsSummary; s != nil {
		row.LinesAdded, row.LinesDeleted = &s.Additions, &s.Deletions
		// GitLab reports no files for some merge requests that change lines.
		if s.FileCount > 0 || s.Additions+s.Deletions == 0 {
			row.FilesChanged = &s.FileCount
		}
	}
	b.mergeRequests = append(b.mergeRequests, row)
	b.addCommits(number, v.UpdatedAt, 0, v.Commits)
	b.addNotes(noteableMergeRequest, number, v.Notes)
}

func (i gqlItem) labelNames() []string {
	out := make([]string, len(i.Labels.Nodes))
	for j, l := range i.Labels.Nodes {
		out[j] = l.Title
	}
	return out
}

func (i gqlItem) milestoneTitle() *string {
	if i.Milestone == nil {
		return nil
	}
	return &i.Milestone.Title
}

// addCommits adds a page of a merge request's commits, as they were when the
// merge request had the given updatedAt.
func (b *batch) addCommits(number int32, updatedAt time.Time, offset int, c conn[gqlCommitRef]) {
	for i, n := range c.Nodes {
		b.commits = append(b.commits, sqlc.UpsertMergeRequestCommitParams{
			RepositoryID: b.project.RepositoryID, MergeRequestNumber: number, Position: int32(offset + i), Sha: n.Sha,
			MergeRequestUpdatedAt: updatedAt,
		})
	}
	end := offset + len(c.Nodes)
	more := b.continueConnection(c.PageInfo, FetchConnectionArgs{
		Connection: ConnMergeRequestCommits, Number: number, Offset: end, ParentUpdatedAt: updatedAt,
	})
	if !more {
		b.commitTrims = append(b.commitTrims, sqlc.TrimMergeRequestCommitsParams{
			RepositoryID: b.project.RepositoryID, MergeRequestNumber: number, CommitCount: int32(end),
			MergeRequestUpdatedAt: updatedAt,
		})
	}
}

func (b *batch) addNotes(noteableType string, number int32, c conn[node[gqlNote]]) {
	for _, n := range c.Nodes {
		v := n.V
		row := sqlc.UpsertNoteParams{
			RepositoryID: b.project.RepositoryID, GitlabID: int64(v.ID), NoteableType: noteableType, NoteableNumber: number,
			AuthorUsername: username(v.Author), Body: v.Body, IsSystem: v.System, IsInternal: v.Internal,
			GitlabCreatedAt: v.CreatedAt, GitlabUpdatedAt: v.UpdatedAt, RawPayload: n.Raw,
		}
		if v.SystemNoteMetadata != nil {
			row.SystemAction = v.SystemNoteMetadata.Action
		}
		if v.Discussion != nil {
			row.DiscussionGitlabID = new(v.Discussion.ID[strings.LastIndex(v.Discussion.ID, "/")+1:])
		}
		if v.Resolvable {
			row.IsResolved = &v.Resolved
		}
		if pos := v.Position; pos != nil {
			row.DiffPath, row.DiffOldLine, row.DiffLine = &pos.FilePath, pos.OldLine, pos.NewLine
		}
		b.notes = append(b.notes, row)
	}
	connection := ConnIssueNotes
	if noteableType == noteableMergeRequest {
		connection = ConnMergeRequestNotes
	}
	b.continueConnection(c.PageInfo, FetchConnectionArgs{Connection: connection, Number: number})
}

// continueConnection enqueues the next page of a nested connection that
// didn't fit in this response, and reports whether there is one. It sets the
// project and cursor of args.
func (b *batch) continueConnection(pi gqlPageInfo, args FetchConnectionArgs) bool {
	if !pi.HasNextPage || pi.EndCursor == "" {
		return false
	}
	args.Project, args.Cursor = b.project, pi.EndCursor
	b.jobs = append(b.jobs, jobkit.Job(args))
	return true
}

// strip removes nested connections, which have their own tables, from a
// node's raw JSON.
func (b *batch) strip(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	err := json.Unmarshal(raw, &m)
	if err == nil {
		delete(m, "notes")
		delete(m, "commits")
		raw, err = json.Marshal(m)
	}
	if err != nil && b.err == nil {
		b.err = err
	}
	return raw
}

// write stores every accumulated row, parents first.
func (b *batch) write(ctx context.Context, q *sqlc.Queries) error {
	if b.err != nil {
		return b.err
	}
	for _, run := range []func() error{
		func() error { return execBatch(ctx, q.UpsertIssue, b.issues) },
		func() error { return execBatch(ctx, q.UpsertMergeRequest, b.mergeRequests) },
		func() error { return execBatch(ctx, q.UpsertMergeRequestCommit, b.commits) },
		func() error { return execBatch(ctx, q.TrimMergeRequestCommits, b.commitTrims) },
		func() error { return execBatch(ctx, q.UpsertNote, b.notes) },
	} {
		if err := run(); err != nil {
			return err
		}
	}
	return nil
}

// usernames returns every username in the accumulated rows, possibly repeated.
func (b *batch) usernames() []string {
	var out []string
	add := func(us ...*string) {
		for _, u := range us {
			if u != nil {
				out = append(out, *u)
			}
		}
	}
	for _, r := range b.issues {
		add(r.AuthorUsername)
		out = append(out, r.AssigneeUsernames...)
	}
	for _, r := range b.mergeRequests {
		add(r.AuthorUsername, r.MergedByUsername)
		out = append(out, r.AssigneeUsernames...)
		out = append(out, r.ReviewerUsernames...)
		out = append(out, r.ApproverUsernames...)
	}
	for _, r := range b.notes {
		add(r.AuthorUsername)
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

func username(a *gqlActor) *string {
	if a == nil {
		return nil
	}
	return emptyToNil(&a.Username)
}

func usernames(c conn[gqlActor]) []string {
	out := make([]string, len(c.Nodes))
	for i, a := range c.Nodes {
		out[i] = a.Username
	}
	return out
}

func emptyToNil(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

// userRows maps a queryFetchUsers response and returns the requested
// usernames it has no account for.
func userRows(host string, nodes []node[gqlUser], requested []string) ([]sqlc.UpsertUserParams, []string) {
	rows := make([]sqlc.UpsertUserParams, len(nodes))
	found := make(map[string]bool, len(nodes))
	for i, n := range nodes {
		v := n.V
		found[strings.ToLower(v.Username)] = true
		rows[i] = sqlc.UpsertUserParams{
			Host: host, GitlabID: int64(v.ID), Username: v.Username, Name: v.Name, State: v.State, IsBot: v.Bot,
			PublicEmail: emptyToNil(v.PublicEmail), Location: emptyToNil(v.Location),
			Organization: emptyToNil(v.Organization), JobTitle: emptyToNil(v.JobTitle),
			GitlabCreatedAt: v.CreatedAt, RawPayload: n.Raw,
		}
	}
	var missing []string
	for _, u := range requested {
		if !found[strings.ToLower(u)] {
			missing = append(missing, u)
		}
	}
	return rows, missing
}

// writeUsers stores profiles, first taking their usernames away from any
// stale row of another account, and updates the negative cache.
func writeUsers(ctx context.Context, q *sqlc.Queries, host string, rows []sqlc.UpsertUserParams, missing []string) error {
	if len(missing) > 0 {
		if err := q.UpsertMissingUsers(ctx, sqlc.UpsertMissingUsersParams{Host: host, Usernames: missing}); err != nil {
			return err
		}
	}
	if len(rows) == 0 {
		return nil
	}
	conflicts := make([]sqlc.DeleteUsernameConflictsParams, len(rows))
	found := make([]string, len(rows))
	for i, r := range rows {
		conflicts[i] = sqlc.DeleteUsernameConflictsParams{Host: host, Username: r.Username, GitlabID: r.GitlabID}
		found[i] = strings.ToLower(r.Username)
	}
	if err := execBatch(ctx, q.DeleteUsernameConflicts, conflicts); err != nil {
		return err
	}
	if err := execBatch(ctx, q.UpsertUser, rows); err != nil {
		return err
	}
	return q.DeleteMissingUsers(ctx, sqlc.DeleteMissingUsersParams{Host: host, UsernamesLower: found})
}

// claimUserJobs turns pending usernames into FetchUsers jobs, while at least
// atLeast are pending.
func claimUserJobs(ctx context.Context, q *sqlc.Queries, collectionID int64, host string, atLeast int64) (jobs []river.InsertManyParams, left int64, err error) {
	left, err = q.CountPendingUsers(ctx, sqlc.CountPendingUsersParams{CollectionID: collectionID, Host: host})
	if err != nil {
		return nil, 0, err
	}
	for left >= atLeast {
		claimed, err := q.ClaimPendingUsers(ctx, sqlc.ClaimPendingUsersParams{
			CollectionID: collectionID, Host: host, BatchLimit: userBatchSize,
		})
		if err != nil {
			return nil, 0, err
		}
		if len(claimed) == 0 {
			break
		}
		jobs = append(jobs, jobkit.Job(FetchUsersArgs{Host: host, Usernames: claimed}))
		left -= int64(len(claimed))
	}
	return jobs, left, nil
}

// unminedUserJobs records unseen usernames in the collection's pending queue,
// claims full batches as FetchUsers jobs, and schedules a DrainUsers job
// whenever a partial batch remains (even if this call added none, so pending
// rows are never stranded).
func unminedUserJobs(ctx context.Context, q *sqlc.Queries, collectionID int64, host string, names []string) ([]river.InsertManyParams, error) {
	if len(names) == 0 {
		return nil, nil
	}
	if _, err := q.EnqueuePendingUsers(ctx, sqlc.EnqueuePendingUsersParams{
		CollectionID: collectionID, Host: host, Usernames: names,
	}); err != nil {
		return nil, err
	}
	jobs, left, err := claimUserJobs(ctx, q, collectionID, host, userBatchSize)
	if err != nil {
		return nil, err
	}
	if left > 0 {
		args := DrainUsersArgs{CollectionID: collectionID, Host: host}
		opts := args.InsertOpts()
		opts.ScheduledAt = time.Now().Add(drainUsersDelay)
		jobs = append(jobs, river.InsertManyParams{Args: args, InsertOpts: &opts})
	}
	return jobs, nil
}

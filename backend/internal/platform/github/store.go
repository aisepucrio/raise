package github

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/riverqueue/river"

	"raise/internal/jobkit"
	"raise/internal/platform/github/sqlc"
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
	TotalCount int32       `json:"totalCount"`
	PageInfo   gqlPageInfo `json:"pageInfo"`
	Nodes      []T         `json:"nodes"`
}

// gqlActor is a user, organization, bot or mannequin. Deleted accounts
// ("ghost") come back as null.
type gqlActor struct {
	Typename string `json:"__typename"`
	Login    string `json:"login"`
}

type gqlCommitRef struct {
	Oid string `json:"oid"`
}

// bigInt decodes GraphQL's BigInt scalar, which GitHub serialises as a string.
// The Int databaseId fields overflow for recent issues, comments and reviews,
// so fullDatabaseId is used throughout.
type bigInt int64

func (b *bigInt) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	if s == "null" {
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	*b = bigInt(n)
	return err
}

type gqlReactionGroup struct {
	Content  string `json:"content"`
	Reactors struct {
		TotalCount int32 `json:"totalCount"`
	} `json:"reactors"`
}

type gqlRepository struct {
	ID            string  `json:"id"`
	DatabaseID    int64   `json:"databaseId"`
	NameWithOwner string  `json:"nameWithOwner"`
	Description   *string `json:"description"`
	HomepageURL   *string `json:"homepageUrl"`
	Owner         struct {
		Typename string `json:"__typename"`
		Login    string `json:"login"`
	} `json:"owner"`
	DefaultBranchRef *struct {
		Name string `json:"name"`
	} `json:"defaultBranchRef"`
	PrimaryLanguage *struct {
		Name string `json:"name"`
	} `json:"primaryLanguage"`
	Languages struct {
		Edges []struct {
			Size int64 `json:"size"`
			Node struct {
				Name string `json:"name"`
			} `json:"node"`
		} `json:"edges"`
	} `json:"languages"`
	RepositoryTopics conn[struct {
		Topic struct {
			Name string `json:"name"`
		} `json:"topic"`
	}] `json:"repositoryTopics"`
	LicenseInfo *struct {
		SpdxID *string `json:"spdxId"`
	} `json:"licenseInfo"`
	Visibility string `json:"visibility"`
	IsFork     bool   `json:"isFork"`
	IsArchived bool   `json:"isArchived"`
	IsTemplate bool   `json:"isTemplate"`
	Parent     *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"parent"`
	StargazerCount   int32      `json:"stargazerCount"`
	ForkCount        int32      `json:"forkCount"`
	Watchers         conn[any]  `json:"watchers"`
	Labels           conn[any]  `json:"labels"`
	Releases         conn[any]  `json:"releases"`
	OpenIssues       conn[any]  `json:"openIssues"`
	OpenPullRequests conn[any]  `json:"openPullRequests"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
	PushedAt         *time.Time `json:"pushedAt"`
}

// gqlConversation holds the fields issues and pull requests share; both are
// stored in github_issues.
type gqlConversation struct {
	ID                string    `json:"id"`
	FullDatabaseID    bigInt    `json:"fullDatabaseId"`
	Number            int32     `json:"number"`
	Title             string    `json:"title"`
	State             string    `json:"state"`
	Body              string    `json:"body"`
	Locked            bool      `json:"locked"`
	Author            *gqlActor `json:"author"`
	AuthorAssociation string    `json:"authorAssociation"`
	Milestone         *struct {
		Title string `json:"title"`
	} `json:"milestone"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
	ClosedAt  *time.Time `json:"closedAt"`
	Labels    conn[struct {
		Name string `json:"name"`
	}] `json:"labels"`
	Assignees      conn[gqlActor]              `json:"assignees"`
	ReactionGroups []gqlReactionGroup          `json:"reactionGroups"`
	Comments       conn[node[gqlComment]]      `json:"comments"`
	TimelineItems  conn[node[gqlTimelineItem]] `json:"timelineItems"`
}

type gqlIssue struct {
	gqlConversation
	StateReason *string `json:"stateReason"`
}

type gqlPullRequest struct {
	gqlConversation
	IsDraft        bool       `json:"isDraft"`
	Merged         bool       `json:"merged"`
	MergedAt       *time.Time `json:"mergedAt"`
	MergedBy       *gqlActor  `json:"mergedBy"`
	HeadRefName    string     `json:"headRefName"`
	HeadRefOid     string     `json:"headRefOid"`
	HeadRepository *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"headRepository"`
	BaseRefName    string        `json:"baseRefName"`
	BaseRefOid     string        `json:"baseRefOid"`
	MergeCommit    *gqlCommitRef `json:"mergeCommit"`
	ChangedFiles   int32         `json:"changedFiles"`
	Additions      int32         `json:"additions"`
	Deletions      int32         `json:"deletions"`
	ReviewRequests conn[struct {
		RequestedReviewer *gqlActor `json:"requestedReviewer"` // teams have no login
	}] `json:"reviewRequests"`
	Commits       conn[gqlPullRequestCommit] `json:"commits"`
	Reviews       conn[node[gqlReview]]      `json:"reviews"`
	ReviewThreads conn[gqlReviewThread]      `json:"reviewThreads"`
}

type gqlComment struct {
	FullDatabaseID    bigInt             `json:"fullDatabaseId"`
	Author            *gqlActor          `json:"author"`
	AuthorAssociation string             `json:"authorAssociation"`
	Body              string             `json:"body"`
	CreatedAt         time.Time          `json:"createdAt"`
	UpdatedAt         time.Time          `json:"updatedAt"`
	ReactionGroups    []gqlReactionGroup `json:"reactionGroups"`
}

type gqlTimelineItem struct {
	Typename  string    `json:"__typename"`
	ID        string    `json:"id"`
	Actor     *gqlActor `json:"actor"`
	CreatedAt time.Time `json:"createdAt"`
	// Commit references, depending on the event type.
	Commit      *gqlCommitRef `json:"commit"`
	AfterCommit *gqlCommitRef `json:"afterCommit"`
	Closer      *struct {
		Oid string `json:"oid"`
	} `json:"closer"`
}

type gqlPullRequestCommit struct {
	Commit gqlCommitRef `json:"commit"`
}

type gqlReview struct {
	FullDatabaseID    *bigInt       `json:"fullDatabaseId"`
	Author            *gqlActor     `json:"author"`
	AuthorAssociation string        `json:"authorAssociation"`
	State             string        `json:"state"`
	Body              string        `json:"body"`
	Commit            *gqlCommitRef `json:"commit"`
	SubmittedAt       *time.Time    `json:"submittedAt"`
	UpdatedAt         time.Time     `json:"updatedAt"`
}

type gqlReviewThread struct {
	ID             string                       `json:"id"`
	ReviewComments conn[node[gqlReviewComment]] `json:"reviewComments"`
}

type gqlReviewComment struct {
	FullDatabaseID    bigInt        `json:"fullDatabaseId"`
	Author            *gqlActor     `json:"author"`
	AuthorAssociation string        `json:"authorAssociation"`
	Body              string        `json:"body"`
	Path              string        `json:"path"`
	Line              *int32        `json:"line"`
	OriginalLine      *int32        `json:"originalLine"`
	DiffHunk          string        `json:"diffHunk"`
	Commit            *gqlCommitRef `json:"commit"`
	PullRequestReview *struct {
		FullDatabaseID *bigInt `json:"fullDatabaseId"`
	} `json:"pullRequestReview"`
	ReplyTo *struct {
		FullDatabaseID *bigInt `json:"fullDatabaseId"`
	} `json:"replyTo"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type gqlCommit struct {
	ID     string `json:"id"`
	Oid    string `json:"oid"`
	Author *struct {
		User *gqlActor `json:"user"`
	} `json:"author"`
	Committer *struct {
		User *gqlActor `json:"user"`
	} `json:"committer"`
	Signature *struct {
		IsValid bool `json:"isValid"`
	} `json:"signature"`
	AssociatedPullRequests conn[struct {
		Number         int32 `json:"number"`
		BaseRepository *struct {
			DatabaseID int64 `json:"databaseId"`
		} `json:"baseRepository"`
	}] `json:"associatedPullRequests"`
}

type gqlRelease struct {
	ID             string             `json:"id"`
	DatabaseID     *int64             `json:"databaseId"`
	TagName        string             `json:"tagName"`
	Name           *string            `json:"name"`
	Description    *string            `json:"description"`
	IsDraft        bool               `json:"isDraft"`
	IsPrerelease   bool               `json:"isPrerelease"`
	IsLatest       bool               `json:"isLatest"`
	Author         *gqlActor          `json:"author"`
	TagCommit      *gqlCommitRef      `json:"tagCommit"`
	ReactionGroups []gqlReactionGroup `json:"reactionGroups"`
	CreatedAt      time.Time          `json:"createdAt"`
	UpdatedAt      time.Time          `json:"updatedAt"`
	PublishedAt    *time.Time         `json:"publishedAt"`
	// Listing selects only the count; assets are fetched separately.
	ReleaseAssets conn[any] `json:"releaseAssets"`
}

// gqlReleaseAssets is a release as queryFetchReleaseAssets and the
// release_assets continuation select it.
type gqlReleaseAssets struct {
	ID            string                      `json:"id"`
	DatabaseID    *int64                      `json:"databaseId"`
	ReleaseAssets conn[node[gqlReleaseAsset]] `json:"releaseAssets"`
}

type gqlReleaseAsset struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	ContentType   string    `json:"contentType"`
	Size          int64     `json:"size"`
	DownloadCount int32     `json:"downloadCount"`
	DownloadURL   string    `json:"downloadUrl"`
	Digest        *string   `json:"digest"`
	UploadedBy    *gqlActor `json:"uploadedBy"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// nestedConnections are stripped from raw_payload: they have their own tables.
var nestedConnections = []string{"comments", "timelineItems", "commits", "reviews", "reviewThreads", "releaseAssets"}

func repositoryRow(repoID int64, r node[gqlRepository]) (sqlc.UpsertRepositoryParams, error) {
	v := r.V
	langs := map[string]int64{}
	for _, e := range v.Languages.Edges {
		langs[e.Node.Name] = e.Size
	}
	langJSON, err := json.Marshal(langs)
	if err != nil {
		return sqlc.UpsertRepositoryParams{}, err
	}
	p := sqlc.UpsertRepositoryParams{
		RepositoryID: repoID, GithubID: v.DatabaseID, GithubNodeID: v.ID, FullName: v.NameWithOwner,
		Description: emptyToNil(v.Description), HomepageURL: emptyToNil(v.HomepageURL),
		LanguageBytes: langJSON, TopicNames: []string{}, Visibility: strings.ToLower(v.Visibility),
		IsFork: v.IsFork, IsArchived: v.IsArchived, IsTemplate: v.IsTemplate,
		StarCount: v.StargazerCount, WatcherCount: v.Watchers.TotalCount, ForkCount: v.ForkCount,
		OpenIssueCount: v.OpenIssues.TotalCount, OpenPullRequestCount: v.OpenPullRequests.TotalCount,
		OwnerLogin: v.Owner.Login, OwnerType: v.Owner.Typename,
		LabelCount: v.Labels.TotalCount, ReleaseCount: v.Releases.TotalCount,
		GithubCreatedAt: v.CreatedAt, GithubUpdatedAt: v.UpdatedAt, GithubPushedAt: v.PushedAt,
		RawPayload: r.Raw,
	}
	if v.DefaultBranchRef != nil {
		p.DefaultBranch = &v.DefaultBranchRef.Name
	}
	if v.PrimaryLanguage != nil {
		p.PrimaryLanguage = &v.PrimaryLanguage.Name
	}
	if v.LicenseInfo != nil {
		p.LicenseSpdxID = v.LicenseInfo.SpdxID
	}
	if v.Parent != nil {
		p.ParentFullName = &v.Parent.NameWithOwner
	}
	for _, t := range v.RepositoryTopics.Nodes {
		p.TopicNames = append(p.TopicNames, t.Topic.Name)
	}
	return p, nil
}

// batch accumulates the rows and follow-up jobs produced by one job, so they
// are written and enqueued in a single transaction.
type batch struct {
	repoID int64
	// users enqueues profile fetches for stored logins (see FetchRepositoryArgs).
	users          bool
	issues         []sqlc.UpsertIssueParams
	pullRequests   []sqlc.UpsertPullRequestParams
	commitTrims    []sqlc.TrimPullRequestCommitsParams
	commits        []sqlc.UpsertPullRequestCommitParams
	reviews        []sqlc.UpsertPullRequestReviewParams
	reviewComments []sqlc.UpsertPullRequestReviewCommentParams
	comments       []sqlc.UpsertIssueCommentParams
	events         []sqlc.InsertIssueEventParams
	releases       []sqlc.UpsertReleaseParams
	releaseAssets  []sqlc.UpsertReleaseAssetParams
	jobs           []river.InsertManyParams
	err            error
}

func (b *batch) addIssue(n node[gqlIssue]) {
	v := n.V
	row := b.conversationRow(v.gqlConversation, n.Raw, false)
	if v.StateReason != nil {
		row.StateReason = new(strings.ToLower(*v.StateReason))
	}
	b.issues = append(b.issues, row)
	b.addComments(v.ID, v.Number, v.Comments)
	b.addTimeline(v.ID, v.Number, v.TimelineItems)
}

func (b *batch) addPullRequest(n node[gqlPullRequest]) {
	v := n.V
	b.issues = append(b.issues, b.conversationRow(v.gqlConversation, n.Raw, true))

	p := sqlc.UpsertPullRequestParams{
		RepositoryID: b.repoID, Number: v.Number, GithubID: int64(v.FullDatabaseID), GithubNodeID: v.ID,
		State: conversationState(v.State), IsDraft: v.IsDraft, IsMerged: v.Merged,
		AuthorLogin: login(v.Author), MergedByLogin: login(v.MergedBy),
		HeadRef: v.HeadRefName, HeadSha: v.HeadRefOid, BaseRef: v.BaseRefName, BaseSha: v.BaseRefOid,
		CommitCount: v.Commits.TotalCount, FilesChanged: v.ChangedFiles,
		LinesAdded: v.Additions, LinesDeleted: v.Deletions,
		CommentCount: v.Comments.TotalCount, ReviewCount: v.Reviews.TotalCount,
		ReviewThreadCount: v.ReviewThreads.TotalCount, RequestedReviewerLogins: []string{},
		GithubCreatedAt: v.CreatedAt, GithubUpdatedAt: v.UpdatedAt,
		GithubClosedAt: v.ClosedAt, GithubMergedAt: v.MergedAt,
		RawPayload: b.strip(n.Raw),
	}
	if v.HeadRepository != nil {
		p.HeadRepositoryFullName = &v.HeadRepository.NameWithOwner
	}
	if v.MergeCommit != nil {
		p.MergeCommitSha = &v.MergeCommit.Oid
	}
	for _, r := range v.ReviewRequests.Nodes {
		if r.RequestedReviewer != nil && r.RequestedReviewer.Login != "" {
			p.RequestedReviewerLogins = append(p.RequestedReviewerLogins, *login(r.RequestedReviewer))
		}
	}
	b.pullRequests = append(b.pullRequests, p)
	b.commitTrims = append(b.commitTrims, sqlc.TrimPullRequestCommitsParams{
		RepositoryID: b.repoID, PullRequestNumber: v.Number, CommitCount: v.Commits.TotalCount,
		PullRequestUpdatedAt: v.UpdatedAt,
	})

	b.addComments(v.ID, v.Number, v.Comments)
	b.addTimeline(v.ID, v.Number, v.TimelineItems)
	b.addCommits(v.ID, v.Number, v.UpdatedAt, 0, v.Commits)
	b.addReviews(v.ID, v.Number, v.Reviews)
	b.addReviewThreads(v.ID, v.Number, v.ReviewThreads)
}

func (b *batch) conversationRow(v gqlConversation, raw json.RawMessage, isPR bool) sqlc.UpsertIssueParams {
	row := sqlc.UpsertIssueParams{
		RepositoryID: b.repoID, Number: v.Number, GithubID: int64(v.FullDatabaseID), GithubNodeID: v.ID,
		Title: v.Title, State: conversationState(v.State),
		AuthorLogin: login(v.Author), AuthorAssociation: v.AuthorAssociation,
		LabelNames: []string{}, AssigneeLogins: []string{}, IsLocked: v.Locked,
		CommentCount: v.Comments.TotalCount, ReactionCounts: b.reactions(v.ReactionGroups),
		IsPullRequest: isPR, Body: emptyToNil(&v.Body),
		GithubCreatedAt: v.CreatedAt, GithubUpdatedAt: v.UpdatedAt, GithubClosedAt: v.ClosedAt,
		RawPayload: b.strip(raw),
	}
	if v.Milestone != nil {
		row.MilestoneTitle = &v.Milestone.Title
	}
	for _, l := range v.Labels.Nodes {
		row.LabelNames = append(row.LabelNames, l.Name)
	}
	for _, a := range v.Assignees.Nodes {
		row.AssigneeLogins = append(row.AssigneeLogins, *login(&a))
	}
	return row
}

func (b *batch) addComments(parentID string, number int32, c conn[node[gqlComment]]) {
	for _, n := range c.Nodes {
		v := n.V
		b.comments = append(b.comments, sqlc.UpsertIssueCommentParams{
			GithubID: int64(v.FullDatabaseID), RepositoryID: b.repoID, IssueNumber: number,
			AuthorLogin: login(v.Author), AuthorAssociation: v.AuthorAssociation, Body: v.Body,
			ReactionCounts:  b.reactions(v.ReactionGroups),
			GithubCreatedAt: v.CreatedAt, GithubUpdatedAt: v.UpdatedAt, RawPayload: n.Raw,
		})
	}
	b.continueConnection(c.PageInfo, FetchConnectionArgs{Connection: ConnIssueComments, NodeID: parentID})
}

func (b *batch) addTimeline(parentID string, number int32, c conn[node[gqlTimelineItem]]) {
	for _, n := range c.Nodes {
		v := n.V
		eventType, ok := eventTypes[v.Typename]
		if !ok || v.ID == "" {
			continue
		}
		e := sqlc.InsertIssueEventParams{
			GithubNodeID: v.ID, RepositoryID: b.repoID, IssueNumber: number, EventType: eventType,
			ActorLogin: login(v.Actor), GithubCreatedAt: v.CreatedAt, RawPayload: n.Raw,
		}
		switch {
		case v.Commit != nil:
			e.CommitSha = &v.Commit.Oid
		case v.AfterCommit != nil:
			e.CommitSha = &v.AfterCommit.Oid
		case v.Closer != nil && v.Closer.Oid != "":
			e.CommitSha = &v.Closer.Oid
		}
		b.events = append(b.events, e)
	}
	b.continueConnection(c.PageInfo, FetchConnectionArgs{Connection: ConnTimelineItems, NodeID: parentID})
}

// addCommits adds a page of a pull request's commits, as they were when the
// pull request had the given updatedAt.
func (b *batch) addCommits(prID string, number int32, updatedAt time.Time, offset int, c conn[gqlPullRequestCommit]) {
	for i, n := range c.Nodes {
		b.commits = append(b.commits, sqlc.UpsertPullRequestCommitParams{
			RepositoryID: b.repoID, PullRequestNumber: number, Position: int32(offset + i), Sha: n.Commit.Oid,
			PullRequestUpdatedAt: updatedAt,
		})
	}
	b.continueConnection(c.PageInfo, FetchConnectionArgs{
		Connection: ConnPullRequestCommits, NodeID: prID, Offset: offset + len(c.Nodes), ParentUpdatedAt: updatedAt,
	})
}

func (b *batch) addReviews(prID string, number int32, c conn[node[gqlReview]]) {
	for _, n := range c.Nodes {
		v := n.V
		// Pending reviews are drafts, visible only to their author.
		if v.FullDatabaseID == nil || v.State == "PENDING" {
			continue
		}
		r := sqlc.UpsertPullRequestReviewParams{
			GithubID: int64(*v.FullDatabaseID), RepositoryID: b.repoID, PullRequestNumber: number,
			ReviewerLogin: login(v.Author), AuthorAssociation: v.AuthorAssociation,
			State: strings.ToLower(v.State), Body: v.Body,
			GithubSubmittedAt: v.SubmittedAt, GithubUpdatedAt: v.UpdatedAt, RawPayload: n.Raw,
		}
		if v.Commit != nil {
			r.CommitSha = &v.Commit.Oid
		}
		b.reviews = append(b.reviews, r)
	}
	b.continueConnection(c.PageInfo, FetchConnectionArgs{Connection: ConnPullRequestReviews, NodeID: prID})
}

func (b *batch) addReviewThreads(prID string, number int32, c conn[gqlReviewThread]) {
	for _, t := range c.Nodes {
		b.addThreadComments(t.ID, number, t.ReviewComments)
	}
	b.continueConnection(c.PageInfo, FetchConnectionArgs{Connection: ConnReviewThreads, NodeID: prID})
}

func (b *batch) addThreadComments(threadID string, number int32, c conn[node[gqlReviewComment]]) {
	for _, n := range c.Nodes {
		v := n.V
		rc := sqlc.UpsertPullRequestReviewCommentParams{
			GithubID: int64(v.FullDatabaseID), RepositoryID: b.repoID, PullRequestNumber: number,
			ThreadGithubNodeID: threadID, AuthorLogin: login(v.Author), AuthorAssociation: v.AuthorAssociation,
			Path: v.Path, Line: v.Line, OriginalLine: v.OriginalLine, DiffHunk: v.DiffHunk, Body: v.Body,
			GithubCreatedAt: v.CreatedAt, GithubUpdatedAt: v.UpdatedAt, RawPayload: n.Raw,
		}
		if v.PullRequestReview != nil && v.PullRequestReview.FullDatabaseID != nil {
			rc.ReviewGithubID = new(int64(*v.PullRequestReview.FullDatabaseID))
		}
		if v.ReplyTo != nil && v.ReplyTo.FullDatabaseID != nil {
			rc.InReplyToGithubID = new(int64(*v.ReplyTo.FullDatabaseID))
		}
		if v.Commit != nil {
			rc.CommitSha = &v.Commit.Oid
		}
		b.reviewComments = append(b.reviewComments, rc)
	}
	b.continueConnection(c.PageInfo, FetchConnectionArgs{Connection: ConnThreadComments, NodeID: threadID})
}

func (b *batch) addRelease(n node[gqlRelease]) {
	v := n.V
	// databaseId is nullable in the schema; a release without one can't be keyed.
	if v.DatabaseID == nil {
		return
	}
	r := sqlc.UpsertReleaseParams{
		GithubID: *v.DatabaseID, GithubNodeID: v.ID, RepositoryID: b.repoID, TagName: v.TagName,
		Name: emptyToNil(v.Name), Body: emptyToNil(v.Description),
		IsDraft: v.IsDraft, IsPrerelease: v.IsPrerelease, IsLatest: v.IsLatest, AuthorLogin: login(v.Author),
		ReactionCounts: b.reactions(v.ReactionGroups), AssetCount: v.ReleaseAssets.TotalCount,
		GithubCreatedAt: v.CreatedAt, GithubUpdatedAt: v.UpdatedAt, GithubPublishedAt: v.PublishedAt,
		RawPayload: b.strip(n.Raw),
	}
	if v.TagCommit != nil {
		r.TagCommitSha = &v.TagCommit.Oid
	}
	b.releases = append(b.releases, r)
}

// releaseAssetBatches packs releases into FetchReleaseAssets batches of at
// most releaseAssetBatchSize assets, counting each release's first page.
// Releases without assets are skipped.
func releaseAssetBatches(repoID int64, users bool, releases []node[gqlRelease]) []river.InsertManyParams {
	var jobs []river.InsertManyParams
	var ids []string
	assets := 0
	flush := func() {
		if len(ids) > 0 {
			jobs = append(jobs, jobkit.Job(FetchReleaseAssetsArgs{RepositoryID: repoID, NodeIDs: ids, Users: users}))
		}
		ids, assets = nil, 0
	}
	for _, n := range releases {
		count := min(int(n.V.ReleaseAssets.TotalCount), nestedPageSize)
		if count == 0 {
			continue
		}
		if assets+count > releaseAssetBatchSize {
			flush()
		}
		ids = append(ids, n.V.ID)
		assets += count
	}
	flush()
	return jobs
}

func (b *batch) addReleaseAssets(releaseID string, releaseGithubID int64, c conn[node[gqlReleaseAsset]]) {
	for _, n := range c.Nodes {
		v := n.V
		b.releaseAssets = append(b.releaseAssets, sqlc.UpsertReleaseAssetParams{
			GithubNodeID: v.ID, RepositoryID: b.repoID, ReleaseGithubID: releaseGithubID,
			Name: v.Name, ContentType: v.ContentType, SizeBytes: v.Size, DownloadCount: v.DownloadCount,
			DownloadUrl: v.DownloadURL, Digest: v.Digest, UploaderLogin: login(v.UploadedBy),
			GithubCreatedAt: v.CreatedAt, GithubUpdatedAt: v.UpdatedAt, RawPayload: n.Raw,
		})
	}
	b.continueConnection(c.PageInfo, FetchConnectionArgs{Connection: ConnReleaseAssets, NodeID: releaseID})
}

// continueConnection enqueues the next page of a nested connection that
// didn't fit in this response. It sets the repository, cursor and users of args.
func (b *batch) continueConnection(pi gqlPageInfo, args FetchConnectionArgs) {
	if !pi.HasNextPage || pi.EndCursor == "" {
		return
	}
	args.RepositoryID, args.Cursor, args.Users = b.repoID, pi.EndCursor, b.users
	b.jobs = append(b.jobs, jobkit.Job(args))
}

// strip removes nested connections from a node's raw JSON.
func (b *batch) strip(raw json.RawMessage) json.RawMessage {
	out, err := stripKeys(raw, nestedConnections...)
	b.fail(err)
	return out
}

// stripKeys removes keys from a JSON object.
func stripKeys(raw json.RawMessage, keys ...string) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw, err
	}
	for _, k := range keys {
		delete(m, k)
	}
	return json.Marshal(m)
}

// reactionKeys maps GraphQL reaction contents to the REST names used in
// reaction_counts.
var reactionKeys = map[string]string{
	"THUMBS_UP": "+1", "THUMBS_DOWN": "-1", "LAUGH": "laugh", "HOORAY": "hooray",
	"CONFUSED": "confused", "HEART": "heart", "ROCKET": "rocket", "EYES": "eyes",
}

// reactions returns the non-zero reaction counts as a JSON object.
func (b *batch) reactions(groups []gqlReactionGroup) json.RawMessage {
	m := map[string]int32{}
	for _, g := range groups {
		if g.Reactors.TotalCount == 0 {
			continue
		}
		key, ok := reactionKeys[g.Content]
		if !ok {
			key = strings.ToLower(g.Content)
		}
		m[key] = g.Reactors.TotalCount
	}
	out, err := json.Marshal(m)
	b.fail(err)
	return out
}

func (b *batch) fail(err error) {
	if err != nil && b.err == nil {
		b.err = err
	}
}

// write stores every accumulated row. Parents are written before children so
// readers in other transactions never see comments without their issue.
func (b *batch) write(ctx context.Context, q *sqlc.Queries) error {
	if b.err != nil {
		return b.err
	}
	for _, run := range []func() error{
		func() error { return execBatch(ctx, q.UpsertIssue, b.issues) },
		func() error { return execBatch(ctx, q.UpsertPullRequest, b.pullRequests) },
		func() error { return execBatch(ctx, q.TrimPullRequestCommits, b.commitTrims) },
		func() error { return execBatch(ctx, q.UpsertPullRequestCommit, b.commits) },
		func() error { return execBatch(ctx, q.UpsertPullRequestReview, b.reviews) },
		func() error { return execBatch(ctx, q.UpsertPullRequestReviewComment, b.reviewComments) },
		func() error { return execBatch(ctx, q.UpsertIssueComment, b.comments) },
		func() error { return execBatch(ctx, q.InsertIssueEvent, b.events) },
		func() error { return execBatch(ctx, q.UpsertRelease, b.releases) },
		func() error { return execBatch(ctx, q.UpsertReleaseAsset, b.releaseAssets) },
	} {
		if err := run(); err != nil {
			return err
		}
	}
	return nil
}

// logins returns every login in the accumulated rows, possibly repeated.
func (b *batch) logins() []string {
	var out []string
	add := func(ls ...*string) {
		for _, l := range ls {
			if l != nil {
				out = append(out, *l)
			}
		}
	}
	for _, r := range b.issues {
		add(r.AuthorLogin)
		out = append(out, r.AssigneeLogins...)
	}
	for _, r := range b.pullRequests {
		add(r.MergedByLogin)
		out = append(out, r.RequestedReviewerLogins...)
	}
	for _, r := range b.reviews {
		add(r.ReviewerLogin)
	}
	for _, r := range b.reviewComments {
		add(r.AuthorLogin)
	}
	for _, r := range b.comments {
		add(r.AuthorLogin)
	}
	for _, r := range b.events {
		add(r.ActorLogin)
	}
	for _, r := range b.releases {
		add(r.AuthorLogin)
	}
	for _, r := range b.releaseAssets {
		add(r.UploaderLogin)
	}
	return out
}

// commitBatch holds GitHub's view of a batch of commits: one github_commits
// row per commit found, and the full set of pull requests that introduced
// each of them into the repository.
type commitBatch struct {
	repoID  int64
	commits []sqlc.UpsertCommitParams
	// Parallel arrays of (sha, pull request number) links.
	prShas    []string
	prNumbers []int32
}

// commitBatchFrom maps the repository object of a queryFetchCommits response,
// where the commit for shas[i] is aliased c<i>.
func commitBatchFrom(repoID int64, repo map[string]json.RawMessage, shas []string) (*commitBatch, error) {
	var ghRepoID int64
	if err := json.Unmarshal(repo["databaseId"], &ghRepoID); err != nil {
		return nil, fmt.Errorf("decode repository databaseId: %w", err)
	}
	b := &commitBatch{repoID: repoID}
	for i, sha := range shas {
		var n *node[gqlCommit]
		if err := json.Unmarshal(repo["c"+strconv.Itoa(i)], &n); err != nil {
			return nil, fmt.Errorf("decode commit %s: %w", sha, err)
		}
		// null when GitHub doesn't have the commit (e.g. history rewritten
		// since the mirror was fetched).
		if n == nil || n.V.Oid == "" {
			continue
		}
		if err := b.addCommit(ghRepoID, *n); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// addCommit maps one commit. ghRepoID is the repository's GitHub database ID:
// associatedPullRequests also lists pull requests of other repositories in
// the fork network, which are not this repository's.
func (b *commitBatch) addCommit(ghRepoID int64, n node[gqlCommit]) error {
	v := n.V
	raw, err := stripKeys(n.Raw, "associatedPullRequests")
	if err != nil {
		return err
	}
	c := sqlc.UpsertCommitParams{
		Sha: v.Oid, GithubNodeID: v.ID, IsSignatureVerified: v.Signature != nil && v.Signature.IsValid,
		RawPayload: raw,
	}
	if v.Author != nil {
		c.AuthorLogin = login(v.Author.User)
	}
	if v.Committer != nil {
		c.CommitterLogin = login(v.Committer.User)
	}
	b.commits = append(b.commits, c)
	for _, pr := range v.AssociatedPullRequests.Nodes {
		if pr.BaseRepository != nil && pr.BaseRepository.DatabaseID == ghRepoID {
			b.prShas = append(b.prShas, v.Oid)
			b.prNumbers = append(b.prNumbers, pr.Number)
		}
	}
	return nil
}

func (b *commitBatch) logins() []string {
	var out []string
	for _, c := range b.commits {
		for _, l := range []*string{c.AuthorLogin, c.CommitterLogin} {
			if l != nil {
				out = append(out, *l)
			}
		}
	}
	return out
}

// write stores the commits and replaces their pull request links.
func (b *commitBatch) write(ctx context.Context, q *sqlc.Queries) error {
	if len(b.commits) == 0 {
		return nil
	}
	if err := execBatch(ctx, q.UpsertCommit, b.commits); err != nil {
		return err
	}
	fetched := make([]string, len(b.commits))
	for i, c := range b.commits {
		fetched[i] = c.Sha
	}
	if err := q.DeleteStaleCommitPullRequests(ctx, sqlc.DeleteStaleCommitPullRequestsParams{
		RepositoryID: b.repoID, FetchedShas: fetched, Shas: b.prShas, PullRequestNumbers: b.prNumbers,
	}); err != nil {
		return err
	}
	if len(b.prShas) == 0 {
		return nil
	}
	return q.InsertCommitPullRequests(ctx, sqlc.InsertCommitPullRequestsParams{
		RepositoryID: b.repoID, Shas: b.prShas, PullRequestNumbers: b.prNumbers,
	})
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

// conversationState maps GraphQL's OPEN/CLOSED/MERGED to open/closed; merged
// pull requests are closed with is_merged set.
func conversationState(s string) string {
	if s == "OPEN" {
		return "open"
	}
	return "closed"
}

// login returns an actor's login as the REST API spells it. GraphQL drops the
// "[bot]" suffix of bot logins, which then collide with real accounts
// ("dependabot" is also an organization), so it is restored.
func login(a *gqlActor) *string {
	if a == nil {
		return nil
	}
	if a.Typename == "Bot" {
		return new(a.Login + botSuffix)
	}
	return &a.Login
}

const botSuffix = "[bot]"

func emptyToNil(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

// gqlOwner is a user or organization as queryFetchUsers selects it.
type gqlOwner struct {
	Typename    string     `json:"__typename"`
	ID          string     `json:"id"`
	DatabaseID  *int64     `json:"databaseId"`
	Login       string     `json:"login"`
	Name        *string    `json:"name"`
	Company     *string    `json:"company"`
	Location    *string    `json:"location"`
	Email       *string    `json:"email"`
	WebsiteURL  *string    `json:"websiteUrl"`
	IsSiteAdmin bool       `json:"isSiteAdmin"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	Followers   *conn[any] `json:"followers"` // users only
	Following   *conn[any] `json:"following"`
	Repos       conn[any]  `json:"repositories"`
}

// restUser is a REST /users/{login} response, used for bots.
type restUser struct {
	ID          int64     `json:"id"`
	NodeID      string    `json:"node_id"`
	Login       string    `json:"login"`
	Type        string    `json:"type"`
	Name        *string   `json:"name"`
	Company     *string   `json:"company"`
	Location    *string   `json:"location"`
	Email       *string   `json:"email"`
	Blog        *string   `json:"blog"`
	SiteAdmin   bool      `json:"site_admin"`
	Followers   int32     `json:"followers"`
	Following   int32     `json:"following"`
	PublicRepos int32     `json:"public_repos"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// usersFrom maps a queryFetchUsers response, where the account for logins[i]
// is aliased u<i>. Logins that don't resolve (renamed or deleted accounts,
// mannequins) are skipped.
func usersFrom(data map[string]json.RawMessage, logins []string) ([]sqlc.UpsertUserParams, error) {
	rows, _, err := usersFromWithMissing(data, logins)
	return rows, err
}

// usersFromWithMissing maps a queryFetchUsers response and also returns the
// logins that resolved to null so they can be negative-cached.
func usersFromWithMissing(data map[string]json.RawMessage, logins []string) ([]sqlc.UpsertUserParams, []string, error) {
	var rows []sqlc.UpsertUserParams
	var missing []string
	for i, l := range logins {
		var n *node[gqlOwner]
		if err := json.Unmarshal(data["u"+strconv.Itoa(i)], &n); err != nil {
			return nil, nil, fmt.Errorf("decode account %s: %w", l, err)
		}
		if n == nil || n.V.DatabaseID == nil {
			missing = append(missing, l)
			continue
		}
		v := n.V
		row := sqlc.UpsertUserParams{
			GithubID: *v.DatabaseID, GithubNodeID: v.ID, Login: v.Login, AccountType: v.Typename,
			Name: emptyToNil(v.Name), Company: emptyToNil(v.Company), Location: emptyToNil(v.Location),
			Email: emptyToNil(v.Email), BlogUrl: emptyToNil(v.WebsiteURL), IsSiteAdmin: v.IsSiteAdmin,
			PublicRepositoryCount: v.Repos.TotalCount,
			GithubCreatedAt:       v.CreatedAt, GithubUpdatedAt: v.UpdatedAt, RawPayload: n.Raw,
		}
		if v.Followers != nil {
			row.FollowerCount = &v.Followers.TotalCount
		}
		if v.Following != nil {
			row.FollowingCount = &v.Following.TotalCount
		}
		rows = append(rows, row)
	}
	return rows, missing, nil
}

// botRow maps a bot looked up by login. The row keeps that login, which is
// how GraphQL data refers to the bot: REST can report another one (it calls
// copilot-pull-request-reviewer[bot] "Copilot"), which stays in raw_payload.
func botRow(login string, u node[restUser]) sqlc.UpsertUserParams {
	v := u.V
	return sqlc.UpsertUserParams{
		GithubID: v.ID, GithubNodeID: v.NodeID, Login: login, AccountType: v.Type,
		Name: emptyToNil(v.Name), Company: emptyToNil(v.Company), Location: emptyToNil(v.Location),
		Email: emptyToNil(v.Email), BlogUrl: emptyToNil(v.Blog), IsSiteAdmin: v.SiteAdmin,
		FollowerCount: &v.Followers, FollowingCount: &v.Following, PublicRepositoryCount: v.PublicRepos,
		GithubCreatedAt: v.CreatedAt, GithubUpdatedAt: v.UpdatedAt, RawPayload: u.Raw,
	}
}

// writeUsers stores profiles, first taking their logins away from any stale
// row of another account (see DeleteUserLoginConflicts), and clears any
// negative-cache entries for the resolved logins.
func writeUsers(ctx context.Context, q *sqlc.Queries, rows []sqlc.UpsertUserParams) error {
	if len(rows) == 0 {
		return nil
	}
	conflicts := make([]sqlc.DeleteUserLoginConflictsParams, len(rows))
	resolvedLower := make([]string, len(rows))
	for i, r := range rows {
		conflicts[i] = sqlc.DeleteUserLoginConflictsParams{Login: r.Login, GithubID: r.GithubID}
		resolvedLower[i] = strings.ToLower(r.Login)
	}
	if err := execBatch(ctx, q.DeleteUserLoginConflicts, conflicts); err != nil {
		return err
	}
	if err := execBatch(ctx, q.UpsertUser, rows); err != nil {
		return err
	}
	return q.DeleteMissingUsers(ctx, resolvedLower)
}

func drainUsersJob(collectionID int64) river.InsertManyParams {
	args := DrainUsersArgs{CollectionID: collectionID}
	opts := args.InsertOpts()
	opts.ScheduledAt = time.Now().Add(drainUsersDelay)
	return river.InsertManyParams{Args: args, InsertOpts: &opts}
}

// userJobs fetches the given logins: users and organizations in FetchUsers
// batches, bots one FetchBot job each.
func userJobs(logins []string) []river.InsertManyParams {
	var jobs []river.InsertManyParams
	var accounts []string
	for _, l := range logins {
		if strings.HasSuffix(l, botSuffix) {
			jobs = append(jobs, jobkit.Job(FetchBotArgs{Login: l}))
		} else {
			accounts = append(accounts, l)
		}
	}
	for chunk := range slices.Chunk(accounts, userBatchSize) {
		jobs = append(jobs, jobkit.Job(FetchUsersArgs{Logins: chunk}))
	}
	return jobs
}

// unminedUserJobs records unseen logins in the per-collection deduplicated
// github_pending_users queue, immediately claims full 100-account batches as
// FetchUsers jobs, and schedules a DrainUsers job whenever any partial
// remainder exists (even if added == 0, so pending rows are never stranded).
// Bots bypass the 100-item queue because each requires its own REST request.
func unminedUserJobs(ctx context.Context, q *sqlc.Queries, collectionID int64, logins []string) ([]river.InsertManyParams, error) {
	if len(logins) == 0 {
		return nil, nil
	}
	var accounts, bots []string
	for _, l := range logins {
		if strings.HasSuffix(l, botSuffix) {
			bots = append(bots, l)
		} else {
			accounts = append(accounts, l)
		}
	}
	var jobs []river.InsertManyParams
	if len(bots) > 0 {
		missingBots, err := q.ListUnminedLogins(ctx, bots)
		if err != nil {
			return nil, err
		}
		for _, b := range missingBots {
			jobs = append(jobs, jobkit.Job(FetchBotArgs{Login: b}))
		}
	}
	if len(accounts) == 0 {
		return jobs, nil
	}
	if _, err := q.EnqueuePendingUsers(ctx, sqlc.EnqueuePendingUsersParams{
		CollectionID: collectionID,
		Logins:       accounts,
	}); err != nil {
		return nil, err
	}
	pending, err := q.CountPendingUsers(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	for pending >= userBatchSize {
		claimed, err := q.ClaimPendingUsers(ctx, sqlc.ClaimPendingUsersParams{
			CollectionID: collectionID,
			BatchLimit:   userBatchSize,
		})
		if err != nil {
			return nil, err
		}
		if len(claimed) == 0 {
			break
		}
		jobs = append(jobs, jobkit.Job(FetchUsersArgs{Logins: claimed}))
		pending -= int64(len(claimed))
	}
	if pending > 0 {
		jobs = append(jobs, drainUsersJob(collectionID))
	}
	return jobs, nil
}

package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"raise/internal/apperr"
	"raise/internal/httpapi"
	"raise/internal/platform/gitlab/sqlc"
)

type GitLabProject struct {
	RepositoryID            int64           `json:"repository_id"`
	GitlabID                int64           `json:"gitlab_id"`
	PathWithNamespace       string          `json:"path_with_namespace"`
	Description             *string         `json:"description"`
	DefaultBranch           *string         `json:"default_branch"`
	Visibility              string          `json:"visibility"`
	LanguagePercentages     json.RawMessage `json:"language_percentages" doc:"Share of each language in the repository, in percent"`
	TopicNames              []string        `json:"topic_names"`
	IsArchived              bool            `json:"is_archived"`
	IsFork                  bool            `json:"is_fork"`
	ParentPathWithNamespace *string         `json:"parent_path_with_namespace"`
	StarCount               int32           `json:"star_count"`
	ForkCount               int32           `json:"fork_count"`
	OpenIssueCount          *int32          `json:"open_issue_count" doc:"Null when issues are disabled"`
	OpenMergeRequestCount   *int32          `json:"open_merge_request_count" doc:"Null when merge requests are disabled"`
	GitlabCreatedAt         time.Time       `json:"gitlab_created_at"`
	GitlabUpdatedAt         time.Time       `json:"gitlab_updated_at"`
	GitlabLastActivityAt    *time.Time      `json:"gitlab_last_activity_at"`
	FirstMinedAt            time.Time       `json:"first_mined_at"`
	LastMinedAt             time.Time       `json:"last_mined_at"`
}

// GitLabNote is a comment, diff comment or system note.
type GitLabNote struct {
	GitlabID           int64     `json:"gitlab_id"`
	DiscussionGitlabID *string   `json:"discussion_gitlab_id"`
	AuthorUsername     *string   `json:"author_username"`
	Body               string    `json:"body"`
	IsSystem           bool      `json:"is_system"`
	SystemAction       *string   `json:"system_action" doc:"What a system note records: assignee, closed, cross_reference, approved, …"`
	IsInternal         bool      `json:"is_internal"`
	IsResolved         *bool     `json:"is_resolved" doc:"Null when the note isn't resolvable"`
	DiffPath           *string   `json:"diff_path"`
	DiffOldLine        *int32    `json:"diff_old_line" doc:"Line in the old version of the file"`
	DiffLine           *int32    `json:"diff_line" doc:"Line in the new version of the file"`
	GitlabCreatedAt    time.Time `json:"gitlab_created_at"`
	GitlabUpdatedAt    time.Time `json:"gitlab_updated_at"`
	FirstMinedAt       time.Time `json:"first_mined_at"`
	LastMinedAt        time.Time `json:"last_mined_at"`
}

type GitLabIssue struct {
	Number            int32      `json:"number"`
	GitlabID          int64      `json:"gitlab_id"`
	Title             string     `json:"title"`
	Description       *string    `json:"description"`
	State             string     `json:"state"`
	IssueType         string     `json:"issue_type" doc:"issue, incident, task, …"`
	AuthorUsername    *string    `json:"author_username"`
	LabelNames        []string   `json:"label_names"`
	AssigneeUsernames []string   `json:"assignee_usernames"`
	MilestoneTitle    *string    `json:"milestone_title"`
	CommentCount      int32      `json:"comment_count"`
	UpvoteCount       int32      `json:"upvote_count"`
	DownvoteCount     int32      `json:"downvote_count"`
	IsConfidential    bool       `json:"is_confidential"`
	GitlabCreatedAt   time.Time  `json:"gitlab_created_at"`
	GitlabUpdatedAt   time.Time  `json:"gitlab_updated_at"`
	GitlabClosedAt    *time.Time `json:"gitlab_closed_at"`
	FirstMinedAt      time.Time  `json:"first_mined_at"`
	LastMinedAt       time.Time  `json:"last_mined_at"`
}

type GitLabIssueDetail struct {
	GitLabIssue
	Notes []GitLabNote `json:"notes"`
}

type GitLabMergeRequest struct {
	Number                  int32      `json:"number"`
	GitlabID                int64      `json:"gitlab_id"`
	Title                   string     `json:"title"`
	Description             *string    `json:"description"`
	State                   string     `json:"state"`
	IsDraft                 bool       `json:"is_draft"`
	AuthorUsername          *string    `json:"author_username"`
	MergedByUsername        *string    `json:"merged_by_username"`
	LabelNames              []string   `json:"label_names"`
	AssigneeUsernames       []string   `json:"assignee_usernames"`
	ReviewerUsernames       []string   `json:"reviewer_usernames"`
	ApproverUsernames       []string   `json:"approver_usernames"`
	MilestoneTitle          *string    `json:"milestone_title"`
	SourceBranch            string     `json:"source_branch"`
	SourcePathWithNamespace *string    `json:"source_path_with_namespace" doc:"Null when the source project was deleted or isn't readable"`
	TargetBranch            string     `json:"target_branch"`
	HeadSha                 *string    `json:"head_sha"`
	MergeCommitSha          *string    `json:"merge_commit_sha"`
	CommitCount             *int32     `json:"commit_count"`
	FilesChanged            *int32     `json:"files_changed"`
	LinesAdded              *int32     `json:"lines_added"`
	LinesDeleted            *int32     `json:"lines_deleted"`
	CommentCount            int32      `json:"comment_count"`
	UpvoteCount             int32      `json:"upvote_count"`
	DownvoteCount           int32      `json:"downvote_count"`
	GitlabCreatedAt         time.Time  `json:"gitlab_created_at"`
	GitlabUpdatedAt         time.Time  `json:"gitlab_updated_at"`
	GitlabMergedAt          *time.Time `json:"gitlab_merged_at"`
	GitlabClosedAt          *time.Time `json:"gitlab_closed_at"`
	FirstMinedAt            time.Time  `json:"first_mined_at"`
	LastMinedAt             time.Time  `json:"last_mined_at"`
}

type GitLabMergeRequestCommit struct {
	Position int32  `json:"position"`
	Sha      string `json:"sha"`
}

type GitLabMergeRequestDetail struct {
	GitLabMergeRequest
	Commits []GitLabMergeRequestCommit `json:"commits" doc:"Newest first"`
	Notes   []GitLabNote               `json:"notes"`
}

type GitLabUser struct {
	Host            string     `json:"host"`
	GitlabID        int64      `json:"gitlab_id"`
	Username        string     `json:"username"`
	Name            string     `json:"name"`
	State           string     `json:"state"`
	IsBot           bool       `json:"is_bot"`
	PublicEmail     *string    `json:"public_email"`
	Location        *string    `json:"location"`
	Organization    *string    `json:"organization"`
	JobTitle        *string    `json:"job_title"`
	GitlabCreatedAt *time.Time `json:"gitlab_created_at"`
	FirstMinedAt    time.Time  `json:"first_mined_at"`
	LastMinedAt     time.Time  `json:"last_mined_at"`
}

type itemPath struct {
	ID     int64 `path:"id"`
	Number int32 `path:"number" doc:"GitLab's iid"`
}

func (p *Platform) registerRoutes(api huma.API) {
	tags := []string{"gitlab"}

	huma.Register(api, huma.Operation{
		OperationID: "gitlab-get-project", Method: http.MethodGet, Path: "/api/gitlab/repositories/{id}",
		Summary: "Get mined GitLab metadata of a repository", Tags: tags,
	}, func(ctx context.Context, in *struct {
		ID int64 `path:"id"`
	}) (*struct{ Body GitLabProject }, error) {
		r, err := p.q.GetProject(ctx, in.ID)
		if err != nil {
			return nil, httpapi.Error(lookupErr(err, "GitLab metadata for repository %d", in.ID))
		}
		return &struct{ Body GitLabProject }{GitLabProject(r)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "gitlab-get-issue", Method: http.MethodGet, Path: "/api/gitlab/repositories/{id}/issues/{number}",
		Summary: "Get a GitLab issue with its comments and system notes", Tags: tags,
	}, func(ctx context.Context, in *itemPath) (*struct{ Body GitLabIssueDetail }, error) {
		r, err := p.q.GetIssue(ctx, sqlc.GetIssueParams{RepositoryID: in.ID, Number: in.Number})
		if err != nil {
			return nil, httpapi.Error(lookupErr(err, "GitLab issue #%d", in.Number))
		}
		notes, err := p.notes(ctx, in.ID, noteableIssue, in.Number)
		if err != nil {
			return nil, httpapi.Error(err)
		}
		return &struct{ Body GitLabIssueDetail }{GitLabIssueDetail{GitLabIssue: GitLabIssue(r), Notes: notes}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "gitlab-get-merge-request", Method: http.MethodGet, Path: "/api/gitlab/repositories/{id}/merge-requests/{number}",
		Summary: "Get a GitLab merge request with its commits, comments and system notes", Tags: tags,
	}, func(ctx context.Context, in *itemPath) (*struct{ Body GitLabMergeRequestDetail }, error) {
		d, err := p.mergeRequestDetail(ctx, in.ID, in.Number)
		if err != nil {
			return nil, httpapi.Error(err)
		}
		return &struct{ Body GitLabMergeRequestDetail }{d}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "gitlab-get-user", Method: http.MethodGet, Path: "/api/gitlab/users/{username}",
		Summary: "Get the mined profile of a GitLab account", Tags: tags,
	}, func(ctx context.Context, in *struct {
		Username string `path:"username" doc:"Case-insensitive"`
		Host     string `query:"host" default:"gitlab.com" doc:"The account's GitLab instance"`
	}) (*struct{ Body GitLabUser }, error) {
		host := strings.ToLower(strings.TrimSpace(in.Host)) // as stored
		u, err := p.q.GetUserByUsername(ctx, sqlc.GetUserByUsernameParams{Host: host, Username: in.Username})
		if err != nil {
			return nil, httpapi.Error(lookupErr(err, "GitLab user %s on %s", in.Username, host))
		}
		return &struct{ Body GitLabUser }{GitLabUser(u)}, nil
	})
}

func (p *Platform) mergeRequestDetail(ctx context.Context, repoID int64, number int32) (GitLabMergeRequestDetail, error) {
	r, err := p.q.GetMergeRequest(ctx, sqlc.GetMergeRequestParams{RepositoryID: repoID, Number: number})
	if err != nil {
		return GitLabMergeRequestDetail{}, lookupErr(err, "GitLab merge request !%d", number)
	}
	commits, err := p.q.ListMergeRequestCommits(ctx, sqlc.ListMergeRequestCommitsParams{RepositoryID: repoID, MergeRequestNumber: number})
	if err != nil {
		return GitLabMergeRequestDetail{}, err
	}
	d := GitLabMergeRequestDetail{GitLabMergeRequest: GitLabMergeRequest(r), Commits: make([]GitLabMergeRequestCommit, len(commits))}
	for i, c := range commits {
		d.Commits[i] = GitLabMergeRequestCommit(c)
	}
	d.Notes, err = p.notes(ctx, repoID, noteableMergeRequest, number)
	return d, err
}

func (p *Platform) notes(ctx context.Context, repoID int64, noteableType string, number int32) ([]GitLabNote, error) {
	rows, err := p.q.ListNotes(ctx, sqlc.ListNotesParams{RepositoryID: repoID, NoteableType: noteableType, NoteableNumber: number})
	if err != nil {
		return nil, err
	}
	out := make([]GitLabNote, len(rows))
	for i, r := range rows {
		out[i] = GitLabNote(r)
	}
	return out, nil
}

func lookupErr(err error, format string, args ...any) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: %s not mined", apperr.ErrNotFound, fmt.Sprintf(format, args...))
	}
	return err
}

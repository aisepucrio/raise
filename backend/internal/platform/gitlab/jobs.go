package gitlab

import (
	"time"

	"github.com/riverqueue/river"

	"raise/internal/jobkit"
)

const queue = "gitlab"

func insertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queue, UniqueOpts: jobkit.UniqueInFlight()}
}

// Project locates a repository on its GitLab instance. It is part of the
// args of every job that queries a project. Path is the full path, with
// nested groups.
type Project struct {
	RepositoryID int64  `json:"repository_id"`
	Host         string `json:"host"`
	Path         string `json:"path"`
	// Users also enqueues profile fetches for the usernames a job stores
	// that have no gitlab_users row yet, in the same transaction. Jobs pass
	// it on to the jobs they fan out.
	Users bool `json:"users,omitempty"`
}

// FetchProjectArgs fetches project metadata (one request).
type FetchProjectArgs struct {
	Project
}

func (FetchProjectArgs) Kind() string                 { return "gitlab.fetch_project" }
func (FetchProjectArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// ListWindow is the args of the listing jobs. Each lists one page of numbers
// after Cursor, in creation order, and fans out fetch batches for that page
// and the job for the next page, in the same transaction. Listing is
// sequential but cheap; the expensive fetches run in parallel.
type ListWindow struct {
	Since        *time.Time `json:"since,omitempty"`
	CreatedSince *time.Time `json:"created_since,omitempty"`
	CreatedUntil *time.Time `json:"created_until,omitempty"`
	Cursor       string     `json:"cursor,omitempty"`
}

type ListIssuesArgs struct {
	Project
	ListWindow
}

func (ListIssuesArgs) Kind() string                 { return "gitlab.list_issues" }
func (ListIssuesArgs) InsertOpts() river.InsertOpts { return insertOpts() }

type ListMergeRequestsArgs struct {
	Project
	ListWindow
}

func (ListMergeRequestsArgs) Kind() string                 { return "gitlab.list_merge_requests" }
func (ListMergeRequestsArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// FetchIssuesArgs fetches a batch of issues by number, with the first page of
// their notes.
type FetchIssuesArgs struct {
	Project
	Numbers []int32 `json:"numbers"`
}

func (FetchIssuesArgs) Kind() string                 { return "gitlab.fetch_issues" }
func (FetchIssuesArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// FetchMergeRequestsArgs fetches a batch of merge requests by number, with
// the first page of their commits and notes.
type FetchMergeRequestsArgs struct {
	Project
	Numbers []int32 `json:"numbers"`
}

func (FetchMergeRequestsArgs) Kind() string                 { return "gitlab.fetch_merge_requests" }
func (FetchMergeRequestsArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// Nested connections that FetchConnection continues.
const (
	ConnIssueNotes          = "issue_notes"
	ConnMergeRequestNotes   = "merge_request_notes"
	ConnMergeRequestCommits = "merge_request_commits"
)

// FetchConnectionArgs fetches the page after Cursor of one nested connection
// of one issue or merge request, when it didn't fit in the parent's batch. It
// chains itself while there are more pages. Offset is the number of items
// before this page (commits store their position). ParentUpdatedAt, only set
// for commits, is the updatedAt of the merge request whose first page this
// continues; the page is dropped if a newer one was stored since.
type FetchConnectionArgs struct {
	Project
	Connection      string    `json:"connection"`
	Number          int32     `json:"number"`
	Cursor          string    `json:"cursor"`
	Offset          int       `json:"offset,omitempty"`
	ParentUpdatedAt time.Time `json:"parent_updated_at,omitzero"`
}

func (FetchConnectionArgs) Kind() string                 { return "gitlab.fetch_connection" }
func (FetchConnectionArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// PlanUsersArgs fans out FetchUsers jobs for every account the repository's
// mined GitLab data refers to, refreshing stale profiles mined before.
type PlanUsersArgs struct {
	RepositoryID int64  `json:"repository_id"`
	Host         string `json:"host"`
}

func (PlanUsersArgs) Kind() string                 { return "gitlab.plan_users" }
func (PlanUsersArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// FetchUsersArgs fetches the profiles of a batch of accounts of one instance.
// Accounts are not tied to a repository.
type FetchUsersArgs struct {
	Host      string   `json:"host"`
	Usernames []string `json:"usernames"`
}

func (FetchUsersArgs) Kind() string                 { return "gitlab.fetch_users" }
func (FetchUsersArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// DrainUsersArgs flushes the remaining partial batch of usernames accumulated
// in gitlab_pending_users into FetchUsers jobs. ByPeriod (2s) with a 5s
// ScheduledAt delay deduplicates concurrent producers within a bucket while
// they always commit before the scheduled drain runs.
type DrainUsersArgs struct {
	CollectionID int64  `json:"collection_id"`
	Host         string `json:"host"`
}

const (
	drainUsersPeriod = 2 * time.Second
	drainUsersDelay  = 5 * time.Second
)

func (DrainUsersArgs) Kind() string { return "gitlab.drain_users" }
func (DrainUsersArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:      queue,
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: drainUsersPeriod},
	}
}

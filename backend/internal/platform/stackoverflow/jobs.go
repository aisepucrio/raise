package stackoverflow

import (
	"time"

	"github.com/riverqueue/river"

	"raise/internal/jobkit"
)

const queue = "stackoverflow"

func insertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queue, UniqueOpts: jobkit.UniqueInFlight()}
}

// PlanTagArgs stores the tag and fans out one ListQuestions chain per year
// of the tag's questions, so long histories are listed in parallel.
type PlanTagArgs struct {
	Tag          string     `json:"tag"`
	CreatedSince *time.Time `json:"created_since,omitempty"`
	CreatedUntil *time.Time `json:"created_until,omitempty"`
	Since        *time.Time `json:"since,omitempty"`
	Users        bool       `json:"users,omitempty"`
}

func (PlanTagArgs) Kind() string                 { return "stackoverflow.plan_tag" }
func (PlanTagArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// ListQuestionsArgs lists one page of the tag's questions created in
// [CreatedSince, CreatedUntil) (nil Until: no end), with all their answers
// and comments, and stores them. Pages are keyset-paged on the sort field:
// creation time, or last activity with Since. After is that field's value
// (Unix seconds) on the previous page's last question; the next page
// starts there. Page is 0 except when more than a page of questions share
// After's second: then it pages through them. In the same transaction, it
// enqueues the ListQuestions job for the next page and, with Users,
// FetchUsers for profiles not yet fetched.
type ListQuestionsArgs struct {
	Tag          string     `json:"tag"`
	CreatedSince time.Time  `json:"created_since"`
	CreatedUntil *time.Time `json:"created_until,omitempty"`
	Since        *time.Time `json:"since,omitempty"`
	After        int64      `json:"after,omitempty"`
	Page         int        `json:"page,omitempty"`
	Users        bool       `json:"users,omitempty"`
}

func (ListQuestionsArgs) Kind() string                 { return "stackoverflow.list_questions" }
func (ListQuestionsArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// FetchUsersArgs fetches the full profiles of up to 100 users.
type FetchUsersArgs struct {
	UserIDs []int64 `json:"user_ids"`
}

func (FetchUsersArgs) Kind() string                 { return "stackoverflow.fetch_users" }
func (FetchUsersArgs) InsertOpts() river.InsertOpts { return insertOpts() }

// DrainUsersArgs flushes any remaining partial (< 100) user IDs accumulated in
// stackoverflow_pending_users for CollectionID into FetchUsers jobs once
// mining settles. ByPeriod (2s) with a 5s ScheduledAt delay ensures concurrent
// producers deduplicate within a bucket while always committing well before the
// scheduled drain runs, using River's default valid ByState set.
type DrainUsersArgs struct {
	CollectionID int64 `json:"collection_id"`
}

const (
	drainUsersPeriod = 2 * time.Second
	drainUsersDelay  = 5 * time.Second
)

func (DrainUsersArgs) Kind() string { return "stackoverflow.drain_users" }
func (DrainUsersArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue: queue,
		UniqueOpts: river.UniqueOpts{
			ByArgs:   true,
			ByPeriod: drainUsersPeriod,
		},
	}
}

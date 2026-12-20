package stackoverflow

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"raise/internal/jobkit"
	"raise/internal/platform/stackoverflow/sqlc"
)

const (
	// pageSize is the questions per page: the API's maximum.
	pageSize = 100
	// userBatchSize is the users per FetchUsers request: the API's maximum
	// number of IDs.
	userBatchSize = 100
	// listWindow is the creation period one ListQuestions chain covers.
	listWindow = 365 * 24 * time.Hour
)

type planTagWorker struct {
	river.WorkerDefaults[PlanTagArgs]
	p *Platform
}

func (w *planTagWorker) Work(ctx context.Context, job *river.Job[PlanTagArgs]) error {
	a := job.Args
	var tags []restTag
	path := "/tags/" + url.PathEscape(a.Tag) + "/info"
	if _, err := w.p.client.Get(ctx, "/tags/{tags}/info", path, url.Values{"filter": {tagFilter}}, &tags); err != nil {
		return err
	}
	if len(tags) == 0 {
		return fmt.Errorf("%w: no Stack Overflow tag %q (a synonym's questions are under its main tag)", jobkit.ErrPermanent, a.Tag)
	}

	// The oldest question in scope bounds the listing windows.
	var first []restQuestion
	q := url.Values{"tagged": {a.Tag}, "sort": {"creation"}, "order": {"asc"}, "pagesize": {"1"}, "filter": {questionFilter}}
	setCreationWindow(q, a.CreatedSince, a.CreatedUntil)
	if _, err := w.p.client.Get(ctx, "/questions", "/questions", q, &first); err != nil {
		return err
	}
	var jobs []river.InsertManyParams
	if len(first) > 0 {
		start := first[0].CreationDate.time()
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
			jobs = append(jobs, jobkit.Job(ListQuestionsArgs{
				Tag: a.Tag, CreatedSince: win.Start, CreatedUntil: win.End, Since: a.Since, Users: a.Users,
			}))
		}
	}
	return pgx.BeginFunc(ctx, w.p.deps.DB, func(tx pgx.Tx) error {
		if err := w.p.q.WithTx(tx).UpsertTag(ctx, tagRow(tags[0])); err != nil {
			return err
		}
		_, err := jobkit.FromJob(ctx, job.JobRow).Enqueue(ctx, tx, jobs...)
		return err
	})
}

// window is a creation period; a nil End is open.
type window struct {
	Start time.Time
	End   *time.Time
}

// listWindows splits [start, until) into listWindow periods. Without until
// the last window is open, so questions asked after planning are listed
// too.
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
		// start is at or after the end: only possible without until (a
		// question asked after now by clock skew), so one open window.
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

// setCreationWindow bounds a /questions request by creation time:
// fromdate is inclusive and todate exclusive, so [since, until) maps
// directly (see ceilUnix).
func setCreationWindow(q url.Values, since, until *time.Time) {
	if since != nil {
		q.Set("fromdate", strconv.FormatInt(ceilUnix(*since), 10))
	}
	if until != nil {
		q.Set("todate", strconv.FormatInt(ceilUnix(*until), 10))
	}
}

// ceilUnix is t in Unix seconds, rounded up. Stack Exchange dates are whole
// seconds, so rounding up keeps both kinds of bound exact: an inclusive
// lower bound of 12:00:00.5 must exclude a post at 12:00:00, and an
// exclusive upper bound of 12:00:00.5 must include it.
func ceilUnix(t time.Time) int64 {
	secs := t.Unix()
	if t.Nanosecond() > 0 {
		secs++
	}
	return secs
}

type listQuestionsWorker struct {
	river.WorkerDefaults[ListQuestionsArgs]
	p *Platform
}

// listQuery is the request for one page: questions of the tag in the
// creation window, sorted ascending by the keyset field from min on (min
// is inclusive). It returns the field and min.
//
// Keyset paging, rather than page numbers, makes the listing immune to
// questions deleted or bumped while it runs: page numbers would shift and
// skip questions, while a bumped question only moves past the cursor
// (sorted by activity), where it is listed again.
func listQuery(a ListQuestionsArgs) (url.Values, string, int64) {
	q := url.Values{
		"tagged": {a.Tag}, "order": {"asc"}, "page": {strconv.Itoa(max(a.Page, 1))}, "pagesize": {strconv.Itoa(pageSize)},
		"filter": {questionFilter},
	}
	setCreationWindow(q, &a.CreatedSince, a.CreatedUntil)
	sort, minimum := "creation", a.After
	if a.Since != nil {
		sort, minimum = "activity", max(a.After, ceilUnix(*a.Since))
	}
	q.Set("sort", sort)
	if minimum > 0 {
		q.Set("min", strconv.FormatInt(minimum, 10))
	}
	return q, sort, minimum
}

// nextPage is the cursor for the page after qs: the sort field of its last
// question, from the first page. min is inclusive, so the next page repeats
// the questions of that second (the upserts converge). When every question
// on the page shares min's second, the cursor can't move, so the next page
// is the following page number within that second instead.
func nextPage(qs []restQuestion, sort string, minimum int64, page int) (int64, int) {
	last := qs[len(qs)-1]
	next := int64(last.CreationDate)
	if sort == "activity" {
		next = int64(last.LastActivityDate)
	}
	if next <= minimum {
		return minimum, max(page, 1) + 1
	}
	return next, 0
}

func (w *listQuestionsWorker) Work(ctx context.Context, job *river.Job[ListQuestionsArgs]) error {
	a := job.Args
	q, sort, minimum := listQuery(a)
	var page []node[restQuestion]
	// Taken before the request: a snapshot is at least as new as this.
	fetchedAt := time.Now()
	hasMore, err := w.p.client.Get(ctx, "/questions", "/questions", q, &page)
	if err != nil {
		return err
	}
	b := newBatch(fetchedAt)
	qs := make([]restQuestion, len(page))
	for i, item := range page {
		b.addQuestion(item)
		qs[i] = item.V
	}
	var jobs []river.InsertManyParams
	if hasMore && len(qs) > 0 {
		next := a
		next.After, next.Page = nextPage(qs, sort, minimum, a.Page)
		jobs = append(jobs, jobkit.Job(next))
	}
	return pgx.BeginFunc(ctx, w.p.deps.DB, func(tx pgx.Tx) error {
		qtx := w.p.q.WithTx(tx)
		if err := b.write(ctx, qtx); err != nil {
			return err
		}
		if a.Users {
			uJobs, err := enqueuePendingUsers(ctx, qtx, jobkit.CollectionID(job.JobRow), b.userIDs())
			if err != nil {
				return err
			}
			jobs = append(jobs, uJobs...)
		}
		_, err := jobkit.FromJob(ctx, job.JobRow).Enqueue(ctx, tx, jobs...)
		return err
	})
}

func drainUsersJob(collectionID int64) river.InsertManyParams {
	args := DrainUsersArgs{CollectionID: collectionID}
	opts := args.InsertOpts()
	opts.ScheduledAt = time.Now().Add(drainUsersDelay)
	return river.InsertManyParams{Args: args, InsertOpts: &opts}
}

// enqueuePendingUsers records unseen user IDs in the per-collection
// stackoverflow_pending_users queue, immediately claims full 100-user batches
// as FetchUsers jobs, and schedules a DrainUsers job whenever any partial
// remainder exists.
func enqueuePendingUsers(ctx context.Context, q *sqlc.Queries, collectionID int64, ids []int64) ([]river.InsertManyParams, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if _, err := q.EnqueuePendingUsers(ctx, sqlc.EnqueuePendingUsersParams{
		CollectionID: collectionID,
		Ids:          ids,
	}); err != nil {
		return nil, err
	}
	pending, err := q.CountPendingUsers(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	var jobs []river.InsertManyParams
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
		jobs = append(jobs, jobkit.Job(FetchUsersArgs{UserIDs: claimed}))
		pending -= int64(len(claimed))
	}
	if pending > 0 {
		jobs = append(jobs, drainUsersJob(collectionID))
	}
	return jobs, nil
}

// userJobs batches ids into FetchUsers jobs.
func userJobs(ids []int64) []river.InsertManyParams {
	var jobs []river.InsertManyParams
	for start := 0; start < len(ids); start += userBatchSize {
		chunk := ids[start:min(start+userBatchSize, len(ids))]
		jobs = append(jobs, jobkit.Job(FetchUsersArgs{UserIDs: chunk}))
	}
	return jobs
}

type drainUsersWorker struct {
	river.WorkerDefaults[DrainUsersArgs]
	p *Platform
}

func (w *drainUsersWorker) Work(ctx context.Context, job *river.Job[DrainUsersArgs]) error {
	return pgx.BeginFunc(ctx, w.p.deps.DB, func(tx pgx.Tx) error {
		q := w.p.q.WithTx(tx)
		var jobs []river.InsertManyParams
		for {
			claimed, err := q.ClaimPendingUsers(ctx, sqlc.ClaimPendingUsersParams{
				CollectionID: job.Args.CollectionID,
				BatchLimit:   userBatchSize,
			})
			if err != nil {
				return err
			}
			if len(claimed) == 0 {
				break
			}
			jobs = append(jobs, jobkit.Job(FetchUsersArgs{UserIDs: claimed}))
		}
		_ = q.PruneOldPendingUsers(ctx)
		_, err := jobkit.FromJob(ctx, job.JobRow).Enqueue(ctx, tx, jobs...)
		return err
	})
}

type fetchUsersWorker struct {
	river.WorkerDefaults[FetchUsersArgs]
	p *Platform
}

func (w *fetchUsersWorker) Work(ctx context.Context, job *river.Job[FetchUsersArgs]) error {
	ids := make([]string, len(job.Args.UserIDs))
	for i, id := range job.Args.UserIDs {
		ids[i] = strconv.FormatInt(id, 10)
	}
	var users []node[restUser]
	q := url.Values{"pagesize": {strconv.Itoa(userBatchSize)}, "filter": {userFilter}}
	// Users deleted since are missing from the response; their cards stay and
	// profile_checked_at is updated so they aren't re-requested for 7 days.
	if _, err := w.p.client.Get(ctx, "/users/{ids}", "/users/"+strings.Join(ids, ";"), q, &users); err != nil {
		return err
	}
	found := make(map[int64]bool, len(users))
	for _, u := range users {
		found[u.V.UserID] = true
	}
	var missing []int64
	for _, id := range job.Args.UserIDs {
		if !found[id] {
			missing = append(missing, id)
		}
	}
	return pgx.BeginFunc(ctx, w.p.deps.DB, func(tx pgx.Tx) error {
		qtx := w.p.q.WithTx(tx)
		if err := writeProfiles(ctx, qtx, users); err != nil {
			return err
		}
		if len(missing) > 0 {
			return qtx.MarkUsersProfileChecked(ctx, missing)
		}
		return nil
	})
}

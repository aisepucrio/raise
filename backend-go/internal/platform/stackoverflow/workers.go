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
		for _, win := range listWindows(start, a.CreatedUntil, time.Now()) {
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
			// Concurrent pages can enqueue the same user before either
			// fetch lands; the upserts converge.
			missing, err := qtx.UsersWithoutProfile(ctx, b.userIDs())
			if err != nil {
				return err
			}
			jobs = append(jobs, userJobs(missing)...)
		}
		_, err := jobkit.FromJob(ctx, job.JobRow).Enqueue(ctx, tx, jobs...)
		return err
	})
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
	// Users deleted since are missing from the response; their cards stay.
	if _, err := w.p.client.Get(ctx, "/users/{ids}", "/users/"+strings.Join(ids, ";"), q, &users); err != nil {
		return err
	}
	rows := make([]sqlc.UpsertUserParams, len(users))
	for i, u := range users {
		rows[i] = userRow(u)
	}
	return execBatch(ctx, w.p.q.UpsertUser, rows)
}

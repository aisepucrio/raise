package gitlab

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"raise/internal/jobkit"
	"raise/internal/platform/gitlab/sqlc"
)

// fetchTimeout covers a slow batch query and its writes.
const fetchTimeout = 3 * time.Minute

type fetchProjectWorker struct {
	river.WorkerDefaults[FetchProjectArgs]
	p *Platform
}

func (w *fetchProjectWorker) Work(ctx context.Context, job *river.Job[FetchProjectArgs]) error {
	a := job.Args
	var out struct {
		Project *node[gqlProject] `json:"project"`
	}
	if err := w.p.client.Query(ctx, a.Host, queryProject, map[string]any{"path": a.Path}, &out); err != nil {
		return err
	}
	if out.Project == nil {
		return notFound(a.Project)
	}
	row, err := projectRow(a.RepositoryID, *out.Project)
	if err != nil {
		return err
	}
	return w.p.q.UpsertProject(ctx, row)
}

// projectItems is a project's issues or merge requests, aliased items in
// every query.
type projectItems[T any] struct {
	Project *struct {
		Items conn[T] `json:"items"`
	} `json:"project"`
}

// queryItems runs a query for a project's issues or merge requests.
func queryItems[T any](ctx context.Context, c *Client, project Project, query string, vars map[string]any) (conn[T], error) {
	vars["path"] = project.Path
	var out projectItems[T]
	if err := c.Query(ctx, project.Host, query, vars, &out); err != nil {
		return conn[T]{}, err
	}
	if out.Project == nil {
		return conn[T]{}, notFound(project)
	}
	return out.Project.Items, nil
}

// fetchBatch runs a batch query for the issues or merge requests in numbers.
func fetchBatch[T any](ctx context.Context, c *Client, project Project, query string, numbers []int32) (conn[node[T]], error) {
	return queryItems[node[T]](ctx, c, project, query, map[string]any{"iids": iids(numbers), "first": len(numbers)})
}

// listedItem is a node of the listing queries.
type listedItem struct {
	IID       iid       `json:"iid"`
	CreatedAt time.Time `json:"createdAt"`
}

// list fetches one listing page. It returns the numbers in the creation
// window and the cursor of the next page, empty on the last.
func (p *Platform) list(ctx context.Context, project Project, w ListWindow, query string) (numbers []int32, next string, err error) {
	vars := map[string]any{"updatedAfter": w.Since, "createdAfter": w.CreatedSince, "createdBefore": w.CreatedUntil}
	if w.Cursor != "" {
		vars["cursor"] = w.Cursor
	}
	page, err := queryItems[listedItem](ctx, p.client, project, query, vars)
	if err != nil {
		return nil, "", err
	}
	for _, n := range page.Nodes {
		// createdBefore is inclusive; CreatedUntil isn't.
		if w.CreatedUntil == nil || n.CreatedAt.Before(*w.CreatedUntil) {
			numbers = append(numbers, int32(n.IID))
		}
	}
	if page.PageInfo.HasNextPage {
		next = page.PageInfo.EndCursor
	}
	return numbers, next, nil
}

type listIssuesWorker struct {
	river.WorkerDefaults[ListIssuesArgs]
	p *Platform
}

func (w *listIssuesWorker) Work(ctx context.Context, job *river.Job[ListIssuesArgs]) error {
	a := job.Args
	numbers, next, err := w.p.list(ctx, a.Project, a.ListWindow, queryListIssues)
	if err != nil {
		return err
	}
	var jobs []river.InsertManyParams
	for chunk := range slices.Chunk(numbers, issueBatchSize) {
		jobs = append(jobs, jobkit.Job(FetchIssuesArgs{Project: a.Project, Numbers: chunk}))
	}
	if next != "" {
		a.Cursor = next
		jobs = append(jobs, jobkit.Job(a))
	}
	return w.p.enqueue(ctx, job.JobRow, nil, jobs)
}

type listMergeRequestsWorker struct {
	river.WorkerDefaults[ListMergeRequestsArgs]
	p *Platform
}

func (w *listMergeRequestsWorker) Work(ctx context.Context, job *river.Job[ListMergeRequestsArgs]) error {
	a := job.Args
	numbers, next, err := w.p.list(ctx, a.Project, a.ListWindow, queryListMergeRequests)
	if err != nil {
		return err
	}
	var jobs []river.InsertManyParams
	for chunk := range slices.Chunk(numbers, mergeRequestBatchSize) {
		jobs = append(jobs, jobkit.Job(FetchMergeRequestsArgs{Project: a.Project, Numbers: chunk}))
	}
	if next != "" {
		a.Cursor = next
		jobs = append(jobs, jobkit.Job(a))
	}
	return w.p.enqueue(ctx, job.JobRow, nil, jobs)
}

type fetchIssuesWorker struct {
	river.WorkerDefaults[FetchIssuesArgs]
	p *Platform
}

func (w *fetchIssuesWorker) Timeout(*river.Job[FetchIssuesArgs]) time.Duration { return fetchTimeout }

func (w *fetchIssuesWorker) Work(ctx context.Context, job *river.Job[FetchIssuesArgs]) error {
	a := job.Args
	// Issues deleted or moved since they were listed are missing.
	page, err := fetchBatch[gqlIssue](ctx, w.p.client, a.Project, queryFetchIssues, a.Numbers)
	if errors.Is(err, ErrQueryTooLarge) && len(a.Numbers) > 1 {
		return w.p.split(ctx, job.JobRow, a.Numbers, func(numbers []int32) river.JobArgs {
			return FetchIssuesArgs{Project: a.Project, Numbers: numbers}
		})
	}
	if err != nil {
		return err
	}
	b := &batch{project: a.Project}
	for _, n := range page.Nodes {
		b.addIssue(n)
	}
	return w.p.enqueue(ctx, job.JobRow, b, b.jobs)
}

type fetchMergeRequestsWorker struct {
	river.WorkerDefaults[FetchMergeRequestsArgs]
	p *Platform
}

func (w *fetchMergeRequestsWorker) Timeout(*river.Job[FetchMergeRequestsArgs]) time.Duration {
	return fetchTimeout
}

func (w *fetchMergeRequestsWorker) Work(ctx context.Context, job *river.Job[FetchMergeRequestsArgs]) error {
	a := job.Args
	page, err := fetchBatch[gqlMergeRequest](ctx, w.p.client, a.Project, queryFetchMergeRequests, a.Numbers)
	if errors.Is(err, ErrQueryTooLarge) && len(a.Numbers) > 1 {
		return w.p.split(ctx, job.JobRow, a.Numbers, func(numbers []int32) river.JobArgs {
			return FetchMergeRequestsArgs{Project: a.Project, Numbers: numbers}
		})
	}
	if err != nil {
		return err
	}
	b := &batch{project: a.Project}
	for _, n := range page.Nodes {
		b.addMergeRequest(n)
	}
	return w.p.enqueue(ctx, job.JobRow, b, b.jobs)
}

type fetchConnectionWorker struct {
	river.WorkerDefaults[FetchConnectionArgs]
	p *Platform
}

func (w *fetchConnectionWorker) Work(ctx context.Context, job *river.Job[FetchConnectionArgs]) error {
	a := job.Args
	query, ok := connectionQueries[a.Connection]
	if !ok {
		return fmt.Errorf("%w: unknown connection %q", jobkit.ErrPermanent, a.Connection)
	}
	type parent struct {
		Notes   conn[node[gqlNote]] `json:"notes"`
		Commits conn[gqlCommitRef]  `json:"commits"`
	}
	page, err := queryItems[parent](ctx, w.p.client, a.Project, query,
		map[string]any{"iids": iids([]int32{a.Number}), "cursor": a.Cursor})
	if err != nil {
		return err
	}
	if len(page.Nodes) == 0 {
		return nil // the parent was deleted since it was listed
	}
	b := &batch{project: a.Project}
	switch a.Connection {
	case ConnIssueNotes:
		b.addNotes(noteableIssue, a.Number, page.Nodes[0].Notes)
	case ConnMergeRequestNotes:
		b.addNotes(noteableMergeRequest, a.Number, page.Nodes[0].Notes)
	case ConnMergeRequestCommits:
		b.addCommits(a.Number, a.ParentUpdatedAt, a.Offset, page.Nodes[0].Commits)
	}
	return w.p.enqueue(ctx, job.JobRow, b, b.jobs)
}

// userFreshnessWindow is how long a mined profile (or negative-cache entry)
// is considered fresh by planUsersWorker before being re-fetched.
const userFreshnessWindow = 7 * 24 * time.Hour

type planUsersWorker struct {
	river.WorkerDefaults[PlanUsersArgs]
	p *Platform
}

func (w *planUsersWorker) Work(ctx context.Context, job *river.Job[PlanUsersArgs]) error {
	a := job.Args
	names, err := w.p.q.ListRepositoryUsernames(ctx, sqlc.ListRepositoryUsernamesParams{
		RepositoryID: a.RepositoryID, Host: a.Host, StaleBefore: time.Now().Add(-userFreshnessWindow),
	})
	if err != nil {
		return err
	}
	var jobs []river.InsertManyParams
	for chunk := range slices.Chunk(names, userBatchSize) {
		jobs = append(jobs, jobkit.Job(FetchUsersArgs{Host: a.Host, Usernames: chunk}))
	}
	return w.p.enqueue(ctx, job.JobRow, nil, jobs)
}

type drainUsersWorker struct {
	river.WorkerDefaults[DrainUsersArgs]
	p *Platform
}

func (w *drainUsersWorker) Work(ctx context.Context, job *river.Job[DrainUsersArgs]) error {
	return pgx.BeginFunc(ctx, w.p.deps.DB, func(tx pgx.Tx) error {
		q := w.p.q.WithTx(tx)
		jobs, _, err := claimUserJobs(ctx, q, job.Args.CollectionID, job.Args.Host, 1)
		if err != nil {
			return err
		}
		if err := q.PruneOldPendingUsers(ctx); err != nil {
			return err
		}
		_, err = jobkit.FromJob(ctx, job.JobRow).Enqueue(ctx, tx, jobs...)
		return err
	})
}

type fetchUsersWorker struct {
	river.WorkerDefaults[FetchUsersArgs]
	p *Platform
}

func (w *fetchUsersWorker) Work(ctx context.Context, job *river.Job[FetchUsersArgs]) error {
	a := job.Args
	var out struct {
		Users conn[node[gqlUser]] `json:"users"`
	}
	if err := w.p.client.Query(ctx, a.Host, queryFetchUsers, map[string]any{"usernames": a.Usernames}, &out); err != nil {
		return err
	}
	rows, missing := userRows(a.Host, out.Users.Nodes, a.Usernames)
	return pgx.BeginFunc(ctx, w.p.deps.DB, func(tx pgx.Tx) error {
		return writeUsers(ctx, w.p.q.WithTx(tx), a.Host, rows, missing)
	})
}

// enqueue writes b (if any) and inserts jobs in one transaction. When b's
// project requests users, it also enqueues fetches for its usernames not yet
// mined.
func (p *Platform) enqueue(ctx context.Context, row *rivertype.JobRow, b *batch, jobs []river.InsertManyParams) error {
	return pgx.BeginFunc(ctx, p.deps.DB, func(tx pgx.Tx) error {
		q := p.q.WithTx(tx)
		if b != nil {
			if err := b.write(ctx, q); err != nil {
				return err
			}
			if b.project.Users {
				users, err := unminedUserJobs(ctx, q, jobkit.CollectionID(row), b.project.Host, b.usernames())
				if err != nil {
					return err
				}
				jobs = append(slices.Clip(jobs), users...)
			}
		}
		_, err := jobkit.FromJob(ctx, row).Enqueue(ctx, tx, jobs...)
		return err
	})
}

// split replaces a batch that was too large for GitLab with two halves.
func (p *Platform) split(ctx context.Context, row *rivertype.JobRow, numbers []int32, args func([]int32) river.JobArgs) error {
	jobkit.RecordBatchSplit(ctx)
	p.deps.Logger.Info("splitting GitLab batch", "kind", row.Kind, "size", len(numbers))
	return p.enqueue(ctx, row, nil, halves(numbers, args))
}

func halves(numbers []int32, args func([]int32) river.JobArgs) []river.InsertManyParams {
	half := len(numbers) / 2
	return []river.InsertManyParams{jobkit.Job(args(numbers[:half])), jobkit.Job(args(numbers[half:]))}
}

func notFound(project Project) error {
	return fmt.Errorf("%w: GitLab project %s on %s not found or not readable with the pooled credentials",
		jobkit.ErrPermanent, project.Path, project.Host)
}

func iids(numbers []int32) []string {
	out := make([]string, len(numbers))
	for i, n := range numbers {
		out[i] = strconv.Itoa(int(n))
	}
	return out
}

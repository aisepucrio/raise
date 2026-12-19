package jobkit

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// UniqueInFlight deduplicates jobs with identical args while one is queued or
// running, but allows the same work to run again once it has completed (River's
// default would block re-runs until completed jobs are cleaned up).
func UniqueInFlight() river.UniqueOpts {
	return river.UniqueOpts{
		ByArgs: true,
		ByState: []rivertype.JobState{
			rivertype.JobStateAvailable,
			rivertype.JobStatePending,
			rivertype.JobStateRetryable,
			rivertype.JobStateRunning,
			rivertype.JobStateScheduled,
		},
	}
}

// UnfinishedJobs counts the jobs, in any queue, that are queued or running
// and whose args contain args (JSON containment), e.g. every job of one
// repository with {"repository_id": 7}. Data that such jobs are writing
// shouldn't be deleted under them. River's tables aren't in the migrations
// sqlc reads, so this query is written here.
func UnfinishedJobs(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, args map[string]any) (int64, error) {
	filter, err := json.Marshal(args)
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.QueryRow(ctx, `SELECT count(*) FROM river_job
		WHERE state IN ('available', 'pending', 'retryable', 'running', 'scheduled') AND args @> $1::jsonb`,
		filter).Scan(&n)
	return n, err
}

// LockScope takes a transaction-scoped advisory lock on one scope of data,
// e.g. LockScope(ctx, tx, "jira_site", url, false). Work that enqueues jobs
// for the scope takes it shared, so collections don't wait for each other;
// deleting the scope's data takes it exclusive and then checks
// UnfinishedJobs in the same transaction. A collection is then either
// committed before that check (so the deletion sees its jobs and refuses) or
// starts after the deletion commits. Take it before locking the scope's rows,
// in the same order everywhere, so the two sides can't deadlock. The key is
// a hash, so an unrelated scope may rarely share it; that only serialises
// them.
func LockScope(ctx context.Context, tx pgx.Tx, scope, key string, exclusive bool) error {
	fn := "pg_advisory_xact_lock_shared"
	if exclusive {
		fn = "pg_advisory_xact_lock"
	}
	_, err := tx.Exec(ctx, `SELECT `+fn+`(hashtextextended($1, 0))`, scope+":"+key)
	return err
}

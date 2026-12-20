package jobkit

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"raise/internal/jobkit/sqlc"
)

type metricsKey struct{}

// jobMetrics collects lightweight per-job performance counters attached to the
// structured job log emitted by Middleware.
type jobMetrics struct {
	mu             sync.Mutex
	apiCalls       int
	apiDuration    time.Duration
	quotaRemaining int
	hasQuota       bool
	splits         int
}

// RecordAPICall records one external API call's latency and optional remaining
// quota on the current job's metrics (no-op outside a job context).
func RecordAPICall(ctx context.Context, d time.Duration, quotaRemaining int, hasQuota bool) {
	m, ok := ctx.Value(metricsKey{}).(*jobMetrics)
	if !ok {
		return
	}
	m.mu.Lock()
	m.apiCalls++
	m.apiDuration += d
	if hasQuota {
		m.quotaRemaining = quotaRemaining
		m.hasQuota = true
	}
	m.mu.Unlock()
}

// RecordBatchSplit records that the current job split its batch after a
// timeout or resource limit.
func RecordBatchSplit(ctx context.Context) {
	m, ok := ctx.Value(metricsKey{}).(*jobMetrics)
	if !ok {
		return
	}
	m.mu.Lock()
	m.splits++
	m.mu.Unlock()
}

func (m *jobMetrics) attrs() []any {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []any
	if m.apiCalls > 0 {
		out = append(out, "api_calls", m.apiCalls, "api_duration_ms", m.apiDuration.Milliseconds())
	}
	if m.hasQuota {
		out = append(out, "quota_remaining", m.quotaRemaining)
	}
	if m.splits > 0 {
		out = append(out, "batch_splits", m.splits)
	}
	return out
}

// Middleware is the worker middleware installed on every job. It maps domain
// errors to River outcomes (snooze/cancel), records collection progress, and
// logs each attempt.
type Middleware struct {
	river.WorkerMiddlewareDefaults
	pool   *pgxpool.Pool
	logger *slog.Logger
}

func NewMiddleware(pool *pgxpool.Pool, logger *slog.Logger) *Middleware {
	return &Middleware{pool: pool, logger: logger}
}

func (m *Middleware) Work(ctx context.Context, job *rivertype.JobRow, doInner func(context.Context) error) error {
	start := time.Now()
	metrics := &jobMetrics{}
	ctx = context.WithValue(ctx, metricsKey{}, metrics)
	jobErr := doInner(ctx)
	err := MapError(jobErr)

	elapsed := time.Since(start)
	attrs := []any{
		"job_id", job.ID,
		"kind", job.Kind,
		"attempt", job.Attempt,
		"duration", elapsed,
		"duration_ms", elapsed.Milliseconds(),
	}
	attrs = append(attrs, metrics.attrs()...)
	log := m.logger.With(attrs...)
	var done, failed int64
	var failedAttempt bool
	switch {
	case err == nil:
		done = 1
		log.Debug("job completed")
	case isSnooze(err):
		var rl *RateLimitedError
		if errors.As(jobErr, &rl) {
			log.Info("job snoozed", "reason", err, "snooze_platform", rl.Platform, "snooze_exact", rl.Exact)
		} else {
			log.Info("job snoozed", "reason", err)
		}
	case isCancel(err) || job.Attempt >= job.MaxAttempts:
		failed, failedAttempt = 1, true
		log.Error("job failed permanently", "error", err)
	default:
		failedAttempt = true
		log.Warn("job failed, will retry", "error", err)
	}

	// Failed attempts (not snoozes, which are routine rate limiting) go to the
	// collection's log, which outlives River's job retention.
	if id := CollectionID(job); id != 0 && failedAttempt {
		lerr := sqlc.New(m.pool).AddJobError(ctx, sqlc.AddJobErrorParams{
			CollectionID: id,
			JobID:        job.ID,
			JobKind:      job.Kind,
			JobArgs:      job.EncodedArgs,
			Attempt:      int32(job.Attempt),
			IsFinal:      failed == 1,
			Error:        truncateError(jobErr, maxErrorLength),
		})
		if lerr != nil {
			// Like progress, the log is best-effort.
			log.Error("record job error", "error", lerr)
		}
	}

	if id := CollectionID(job); id != 0 && done+failed > 0 {
		perr := sqlc.New(m.pool).AddProgress(ctx, sqlc.AddProgressParams{
			CollectionID: id,
			Shard:        int16(rand.IntN(progressShards)),
			JobsDone:     done,
			JobsFailed:   failed,
		})
		if perr != nil {
			// Progress is best-effort; never fail a job because of it.
			log.Error("record progress", "error", perr)
		}
	}
	return err
}

// maxErrorLength bounds a logged error message, in bytes.
const maxErrorLength = 4000

// truncateError returns err's message, cut to at most n bytes on a rune
// boundary.
func truncateError(err error, n int) string {
	msg := err.Error()
	if len(msg) <= n {
		return msg
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(msg[cut]) {
		cut--
	}
	return msg[:cut] + " …"
}

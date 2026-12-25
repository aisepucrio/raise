package git

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"raise/internal/jobkit"
	"raise/internal/platform/git/sqlc"
)

const (
	filterChunk       = 10_000   // SHAs per "which of these are already mined" query
	insertChunk       = 1_000    // jobs per InsertMany call
	diffBatchSize     = 100      // commits per MineDiffBatch job
	diffFlushBytes    = 8 << 20  // flush buffered diffs every ~8 MiB
	syncMirrorTimeout = 30 * time.Minute
	diffBatchTimeout  = 10 * time.Minute
)

type syncMirrorWorker struct {
	river.WorkerDefaults[SyncMirrorArgs]
	p *Platform
}

func (w *syncMirrorWorker) Timeout(*river.Job[SyncMirrorArgs]) time.Duration {
	return syncMirrorTimeout
}

func (w *syncMirrorWorker) Work(ctx context.Context, job *river.Job[SyncMirrorArgs]) error {
	p := w.p
	repo, err := p.GetRepository(ctx, job.Args.RepositoryID)
	if err != nil {
		return fmt.Errorf("%w: %v", jobkit.ErrPermanent, err)
	}
	if err := p.mirrors.Sync(ctx, repo.ID, repo.URL, p.cloneAuth(ctx, repo)); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, p.deps.DB, func(tx pgx.Tx) error {
		if err := p.q.WithTx(tx).MarkMirrorSynced(ctx, repo.ID); err != nil {
			return err
		}
		_, err := jobkit.FromJob(ctx, job.JobRow).Enqueue(ctx, tx, jobkit.Job(PlanCommitsArgs{
			RepositoryID: repo.ID, Enrich: job.Args.Enrich, Diffs: job.Args.Diffs,
		}))
		return err
	})
}

// cloneAuth asks the repository's forges for clone credentials. Failing to get
// any is not fatal: public repositories clone anonymously.
func (p *Platform) cloneAuth(ctx context.Context, repo Repository) *CloneAuth {
	for _, ref := range repo.Remotes {
		e, ok := p.enrichers[ref.Platform]
		if !ok {
			continue
		}
		auth, err := e.CloneAuth(ctx, repo, ref)
		if err != nil {
			p.deps.Logger.Info("cloning without credentials", "repository", repo.URL, "forge", ref.Platform, "reason", err)
			continue
		}
		if auth != nil {
			return auth
		}
	}
	return nil
}

type planCommitsWorker struct {
	river.WorkerDefaults[PlanCommitsArgs]
	p *Platform
}

func (w *planCommitsWorker) Work(ctx context.Context, job *river.Job[PlanCommitsArgs]) error {
	p := w.p
	repoID := job.Args.RepositoryID

	refs, err := p.mirrors.Refs(ctx, repoID)
	if err != nil {
		return err
	}
	all, err := p.mirrors.RevList(ctx, repoID)
	if err != nil {
		return err
	}
	var pending, reused []string
	for chunk := range chunks(all, filterChunk) {
		classified, err := p.q.ClassifyUnlinkedCommits(ctx, sqlc.ClassifyUnlinkedCommitsParams{RepositoryID: repoID, Shas: chunk})
		if err != nil {
			return err
		}
		for _, c := range classified {
			if c.ExistsInCommits {
				reused = append(reused, c.Sha)
			} else {
				pending = append(pending, c.Sha)
			}
		}
	}

	var jobs []river.InsertManyParams
	for batch := range chunks(pending, p.cfg.BatchSize) {
		jobs = append(jobs, jobkit.Job(MineCommitBatchArgs{RepositoryID: repoID, SHAs: batch, Enrich: job.Args.Enrich, Diffs: job.Args.Diffs}))
	}
	if len(reused) > 0 && len(job.Args.Enrich) > 0 {
		repo, err := p.GetRepository(ctx, repoID)
		if err != nil {
			return fmt.Errorf("%w: %v", jobkit.ErrPermanent, err)
		}
		for _, ref := range repo.Remotes {
			e, ok := p.enrichers[ref.Platform]
			req, requested := job.Args.Enrich[ref.Platform]
			if !ok || !requested {
				continue
			}
			for batch := range chunks(reused, p.cfg.BatchSize) {
				jobs = append(jobs, e.OnCommitsMined(repo, ref, req, batch)...)
			}
		}
	}

	names := make([]string, len(refs))
	shas := make([]string, len(refs))
	for i, r := range refs {
		names[i], shas[i] = r.Name, r.SHA
	}

	enq := jobkit.FromJob(ctx, job.JobRow)
	return pgx.BeginFunc(ctx, p.deps.DB, func(tx pgx.Tx) error {
		q := p.q.WithTx(tx)
		// Bulk-link commits already present in global commits (e.g. from a fork)
		// before checking ListCommitsWithoutDiffs so any reused commits missing
		// diffs are also planned.
		for chunk := range chunks(reused, filterChunk) {
			if err := q.LinkCommits(ctx, sqlc.LinkCommitsParams{RepositoryID: repoID, Shas: chunk}); err != nil {
				return err
			}
		}
		txJobs := jobs
		if job.Args.Diffs {
			undiffed, err := q.ListCommitsWithoutDiffs(ctx, repoID)
			if err != nil {
				return err
			}
			txJobs = append(slices.Clip(txJobs), diffJobs(repoID, undiffed)...)
		}
		if err := q.DeleteRefs(ctx, repoID); err != nil {
			return err
		}
		if err := q.InsertRefs(ctx, sqlc.InsertRefsParams{RepositoryID: repoID, Names: names, Shas: shas}); err != nil {
			return err
		}
		for chunk := range chunks(txJobs, insertChunk) {
			if _, err := enq.Enqueue(ctx, tx, chunk...); err != nil {
				return err
			}
		}
		return nil
	})
}

type mineCommitBatchWorker struct {
	river.WorkerDefaults[MineCommitBatchArgs]
	p *Platform
}

func (w *mineCommitBatchWorker) Work(ctx context.Context, job *river.Job[MineCommitBatchArgs]) error {
	p := w.p
	repo, err := p.GetRepository(ctx, job.Args.RepositoryID)
	if err != nil {
		return fmt.Errorf("%w: %v", jobkit.ErrPermanent, err)
	}
	entries, err := p.mirrors.Log(ctx, repo.ID, job.Args.SHAs)
	if err != nil {
		return err
	}
	mined := make([]string, len(entries))
	var withFiles []string
	for i, e := range entries {
		mined[i] = e.SHA
		if len(e.Files) > 0 {
			withFiles = append(withFiles, e.SHA)
		}
	}

	enq := jobkit.FromJob(ctx, job.JobRow)
	return pgx.BeginFunc(ctx, p.deps.DB, func(tx pgx.Tx) error {
		if err := storeBatch(ctx, p.q.WithTx(tx), repo.ID, entries); err != nil {
			return err
		}
		if job.Args.Diffs {
			if _, err := enq.Enqueue(ctx, tx, diffJobs(repo.ID, withFiles)...); err != nil {
				return err
			}
		}
		for _, ref := range repo.Remotes {
			e, ok := p.enrichers[ref.Platform]
			req, requested := job.Args.Enrich[ref.Platform]
			if !ok || !requested {
				continue
			}
			if _, err := enq.Enqueue(ctx, tx, e.OnCommitsMined(repo, ref, req, mined)...); err != nil {
				return err
			}
		}
		return nil
	})
}

type pruneMirrorsWorker struct {
	river.WorkerDefaults[PruneMirrorsArgs]
	p *Platform
}

func (w *pruneMirrorsWorker) Work(ctx context.Context, _ *river.Job[PruneMirrorsArgs]) error {
	p := w.p
	mirrored, err := p.mirrors.MirroredRepositories()
	if err != nil || len(mirrored) == 0 {
		return err
	}
	existing, err := p.q.ListRepositoryIDs(ctx, mirrored)
	if err != nil {
		return err
	}
	for _, id := range mirrored {
		if slices.Contains(existing, id) {
			continue
		}
		if err := p.mirrors.Remove(ctx, id); err != nil {
			return err
		}
		p.deps.Logger.Info("removed the mirror of a deleted repository", "repository_id", id)
	}
	return nil
}

func diffJobs(repoID int64, shas []string) []river.InsertManyParams {
	var jobs []river.InsertManyParams
	for batch := range chunks(shas, diffBatchSize) {
		jobs = append(jobs, jobkit.Job(MineDiffBatchArgs{RepositoryID: repoID, SHAs: batch}))
	}
	return jobs
}

type mineDiffBatchWorker struct {
	river.WorkerDefaults[MineDiffBatchArgs]
	p *Platform
}

func (w *mineDiffBatchWorker) Timeout(*river.Job[MineDiffBatchArgs]) time.Duration {
	return diffBatchTimeout
}

// Work streams git log --patch outside any database transaction and flushes
// buffered commits in short transactions (every ~8 MiB), so slow git
// subprocesses never hold pooled DB connections or long-lived transactions.
func (w *mineDiffBatchWorker) Work(ctx context.Context, job *river.Job[MineDiffBatchArgs]) error {
	p := w.p
	var pending []CommitDiffs
	var pendingBytes int

	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		err := pgx.BeginFunc(ctx, p.deps.DB, func(tx pgx.Tx) error {
			q := p.q.WithTx(tx)
			for _, c := range pending {
				if err := storeDiffs(ctx, q, c); err != nil {
					return err
				}
			}
			return nil
		})
		pending = pending[:0]
		pendingBytes = 0
		return err
	}

	err := p.mirrors.Diffs(ctx, job.Args.RepositoryID, job.Args.SHAs, func(c CommitDiffs) error {
		for _, f := range c.Files {
			if f.Diff != nil {
				pendingBytes += len(*f.Diff)
			}
		}
		pending = append(pending, c)
		if pendingBytes >= diffFlushBytes {
			return flush()
		}
		return nil
	})
	if err != nil {
		return err
	}
	return flush()
}

func chunks[T any](s []T, n int) func(func([]T) bool) {
	return func(yield func([]T) bool) {
		for i := 0; i < len(s); i += n {
			if !yield(s[i:min(i+n, len(s))]) {
				return
			}
		}
	}
}

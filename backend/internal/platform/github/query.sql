-- name: UpsertRepository :exec
INSERT INTO github_repositories (
    repository_id, github_id, github_node_id, full_name, description, homepage_url, default_branch,
    primary_language, language_bytes, topic_names, license_spdx_id, visibility, is_fork, is_archived,
    is_template, parent_full_name, star_count, watcher_count, fork_count, open_issue_count,
    open_pull_request_count, owner_login, owner_type, label_count, release_count, github_created_at,
    github_updated_at, github_pushed_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22,
          $23, $24, $25, $26, $27, $28, $29)
ON CONFLICT (repository_id) DO UPDATE SET
    github_id               = EXCLUDED.github_id,
    github_node_id          = EXCLUDED.github_node_id,
    full_name               = EXCLUDED.full_name,
    description             = EXCLUDED.description,
    homepage_url            = EXCLUDED.homepage_url,
    default_branch          = EXCLUDED.default_branch,
    primary_language        = EXCLUDED.primary_language,
    language_bytes          = EXCLUDED.language_bytes,
    topic_names             = EXCLUDED.topic_names,
    license_spdx_id         = EXCLUDED.license_spdx_id,
    visibility              = EXCLUDED.visibility,
    is_fork                 = EXCLUDED.is_fork,
    is_archived             = EXCLUDED.is_archived,
    is_template             = EXCLUDED.is_template,
    parent_full_name        = EXCLUDED.parent_full_name,
    star_count              = EXCLUDED.star_count,
    watcher_count           = EXCLUDED.watcher_count,
    fork_count              = EXCLUDED.fork_count,
    open_issue_count        = EXCLUDED.open_issue_count,
    open_pull_request_count = EXCLUDED.open_pull_request_count,
    owner_login             = EXCLUDED.owner_login,
    owner_type              = EXCLUDED.owner_type,
    label_count             = EXCLUDED.label_count,
    release_count           = EXCLUDED.release_count,
    github_created_at       = EXCLUDED.github_created_at,
    github_updated_at       = EXCLUDED.github_updated_at,
    github_pushed_at        = EXCLUDED.github_pushed_at,
    raw_payload             = EXCLUDED.raw_payload,
    last_mined_at           = now()
-- Counts (stars, forks) change without updatedAt moving, so equal timestamps update too.
WHERE github_repositories.github_updated_at <= EXCLUDED.github_updated_at;

-- name: UpsertIssue :batchexec
INSERT INTO github_issues (
    repository_id, number, github_id, github_node_id, title, state, state_reason, author_login,
    author_association, label_names, assignee_logins, milestone_title, is_locked, comment_count,
    reaction_counts, is_pull_request, body, github_created_at, github_updated_at, github_closed_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)
ON CONFLICT (repository_id, number) DO UPDATE SET
    github_id          = EXCLUDED.github_id,
    github_node_id     = EXCLUDED.github_node_id,
    title              = EXCLUDED.title,
    state              = EXCLUDED.state,
    state_reason       = EXCLUDED.state_reason,
    author_login       = EXCLUDED.author_login,
    author_association = EXCLUDED.author_association,
    label_names        = EXCLUDED.label_names,
    assignee_logins    = EXCLUDED.assignee_logins,
    milestone_title    = EXCLUDED.milestone_title,
    is_locked          = EXCLUDED.is_locked,
    comment_count      = EXCLUDED.comment_count,
    reaction_counts    = EXCLUDED.reaction_counts,
    is_pull_request    = EXCLUDED.is_pull_request,
    body               = EXCLUDED.body,
    github_created_at  = EXCLUDED.github_created_at,
    github_updated_at  = EXCLUDED.github_updated_at,
    github_closed_at   = EXCLUDED.github_closed_at,
    raw_payload        = EXCLUDED.raw_payload,
    last_mined_at      = now()
-- Never overwrite newer data with an older snapshot (batches can run out of order).
WHERE github_issues.github_updated_at <= EXCLUDED.github_updated_at;

-- name: UpsertPullRequest :batchexec
INSERT INTO github_pull_requests (
    repository_id, number, github_id, github_node_id, state, is_draft, is_merged, author_login,
    merged_by_login, head_ref, head_sha, head_repository_full_name, base_ref, base_sha, merge_commit_sha,
    commit_count, files_changed, lines_added, lines_deleted, comment_count, review_count,
    review_thread_count, requested_reviewer_logins, github_created_at, github_updated_at,
    github_closed_at, github_merged_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20,
          $21, $22, $23, $24, $25, $26, $27, $28)
ON CONFLICT (repository_id, number) DO UPDATE SET
    github_id                 = EXCLUDED.github_id,
    github_node_id            = EXCLUDED.github_node_id,
    state                     = EXCLUDED.state,
    is_draft                  = EXCLUDED.is_draft,
    is_merged                 = EXCLUDED.is_merged,
    author_login              = EXCLUDED.author_login,
    merged_by_login           = EXCLUDED.merged_by_login,
    head_ref                  = EXCLUDED.head_ref,
    head_sha                  = EXCLUDED.head_sha,
    head_repository_full_name = EXCLUDED.head_repository_full_name,
    base_ref                  = EXCLUDED.base_ref,
    base_sha                  = EXCLUDED.base_sha,
    merge_commit_sha          = EXCLUDED.merge_commit_sha,
    commit_count              = EXCLUDED.commit_count,
    files_changed             = EXCLUDED.files_changed,
    lines_added               = EXCLUDED.lines_added,
    lines_deleted             = EXCLUDED.lines_deleted,
    comment_count             = EXCLUDED.comment_count,
    review_count              = EXCLUDED.review_count,
    review_thread_count       = EXCLUDED.review_thread_count,
    requested_reviewer_logins = EXCLUDED.requested_reviewer_logins,
    github_created_at         = EXCLUDED.github_created_at,
    github_updated_at         = EXCLUDED.github_updated_at,
    github_closed_at          = EXCLUDED.github_closed_at,
    github_merged_at          = EXCLUDED.github_merged_at,
    raw_payload               = EXCLUDED.raw_payload,
    last_mined_at             = now()
WHERE github_pull_requests.github_updated_at <= EXCLUDED.github_updated_at;

-- name: UpsertPullRequestCommit :batchexec
-- A force push can change the commit at a position. Skipped when a newer
-- snapshot of the pull request than the one listing these commits is stored.
INSERT INTO github_pull_request_commits (repository_id, pull_request_number, position, sha)
SELECT pr.repository_id, pr.number, sqlc.arg(position)::integer, sqlc.arg(sha)::text
FROM github_pull_requests pr
WHERE pr.repository_id = sqlc.arg(repository_id) AND pr.number = sqlc.arg(pull_request_number)
  AND pr.github_updated_at <= sqlc.arg(pull_request_updated_at)
ON CONFLICT (repository_id, pull_request_number, position) DO UPDATE SET sha = EXCLUDED.sha
WHERE github_pull_request_commits.sha <> EXCLUDED.sha;

-- name: TrimPullRequestCommits :batchexec
-- Drops positions beyond the pull request's current commit count (after a force
-- push), with the same guard as UpsertPullRequestCommit.
DELETE FROM github_pull_request_commits c
USING github_pull_requests pr
WHERE c.repository_id = sqlc.arg(repository_id) AND c.pull_request_number = sqlc.arg(pull_request_number)
  AND c.position >= sqlc.arg(commit_count)::integer
  AND pr.repository_id = c.repository_id AND pr.number = c.pull_request_number
  AND pr.github_updated_at <= sqlc.arg(pull_request_updated_at);

-- name: UpsertPullRequestReview :batchexec
INSERT INTO github_pull_request_reviews (
    github_id, repository_id, pull_request_number, reviewer_login, author_association, state, body,
    commit_sha, github_submitted_at, github_updated_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (github_id) DO UPDATE SET
    repository_id       = EXCLUDED.repository_id,
    pull_request_number = EXCLUDED.pull_request_number,
    reviewer_login      = EXCLUDED.reviewer_login,
    author_association  = EXCLUDED.author_association,
    state               = EXCLUDED.state,
    body                = EXCLUDED.body,
    commit_sha          = EXCLUDED.commit_sha,
    github_submitted_at = EXCLUDED.github_submitted_at,
    github_updated_at   = EXCLUDED.github_updated_at,
    raw_payload         = EXCLUDED.raw_payload,
    last_mined_at       = now()
WHERE github_pull_request_reviews.github_updated_at <= EXCLUDED.github_updated_at;

-- name: UpsertPullRequestReviewComment :batchexec
INSERT INTO github_pull_request_review_comments (
    github_id, repository_id, pull_request_number, review_github_id, in_reply_to_github_id,
    thread_github_node_id, author_login, author_association, path, line, original_line, commit_sha,
    diff_hunk, body, github_created_at, github_updated_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
ON CONFLICT (github_id) DO UPDATE SET
    repository_id         = EXCLUDED.repository_id,
    pull_request_number   = EXCLUDED.pull_request_number,
    review_github_id      = EXCLUDED.review_github_id,
    in_reply_to_github_id = EXCLUDED.in_reply_to_github_id,
    thread_github_node_id = EXCLUDED.thread_github_node_id,
    author_login          = EXCLUDED.author_login,
    author_association    = EXCLUDED.author_association,
    path                  = EXCLUDED.path,
    line                  = EXCLUDED.line,
    original_line         = EXCLUDED.original_line,
    commit_sha            = EXCLUDED.commit_sha,
    diff_hunk             = EXCLUDED.diff_hunk,
    body                  = EXCLUDED.body,
    github_created_at     = EXCLUDED.github_created_at,
    github_updated_at     = EXCLUDED.github_updated_at,
    raw_payload           = EXCLUDED.raw_payload,
    last_mined_at         = now()
WHERE github_pull_request_review_comments.github_updated_at <= EXCLUDED.github_updated_at;

-- name: UpsertIssueComment :batchexec
INSERT INTO github_issue_comments (
    github_id, repository_id, issue_number, author_login, author_association, body, reaction_counts,
    github_created_at, github_updated_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (github_id) DO UPDATE SET
    repository_id      = EXCLUDED.repository_id,
    issue_number       = EXCLUDED.issue_number,
    author_login       = EXCLUDED.author_login,
    author_association = EXCLUDED.author_association,
    body               = EXCLUDED.body,
    reaction_counts    = EXCLUDED.reaction_counts,
    github_created_at  = EXCLUDED.github_created_at,
    github_updated_at  = EXCLUDED.github_updated_at,
    raw_payload        = EXCLUDED.raw_payload,
    last_mined_at      = now()
WHERE github_issue_comments.github_updated_at <= EXCLUDED.github_updated_at;

-- name: InsertIssueEvent :batchexec
INSERT INTO github_issue_events (
    github_node_id, repository_id, issue_number, event_type, actor_login, commit_sha, github_created_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (github_node_id) DO NOTHING;

-- name: GetRepository :one
SELECT repository_id, github_id, github_node_id, full_name, description, homepage_url, default_branch,
       primary_language, language_bytes, topic_names, license_spdx_id, visibility, is_fork, is_archived,
       is_template, parent_full_name, star_count, watcher_count, fork_count, open_issue_count,
       open_pull_request_count, owner_login, owner_type, label_count, release_count,
       github_created_at, github_updated_at, github_pushed_at, first_mined_at, last_mined_at
FROM github_repositories
WHERE repository_id = $1;

-- name: CountContributors :one
-- GraphQL has no contributor count, so it is computed from the mined commits:
-- distinct GitHub logins, plus the emails of authors without one (GitHub
-- counts those as anonymous contributors).
SELECT count(*)::integer AS commit_count,
       count(DISTINCT coalesce(g.author_login, lower(c.author_email)))::integer AS contributor_count
FROM repository_commits rc
JOIN commits c ON c.sha = rc.sha
LEFT JOIN github_commits g ON g.sha = rc.sha
WHERE rc.repository_id = $1;

-- name: GetIssue :one
SELECT repository_id, number, github_id, title, state, state_reason, author_login, author_association,
       label_names, assignee_logins, milestone_title, is_locked, comment_count, reaction_counts,
       is_pull_request, body, github_created_at, github_updated_at, github_closed_at, first_mined_at, last_mined_at
FROM github_issues
WHERE repository_id = $1 AND number = $2;

-- name: ListIssueComments :many
SELECT github_id, issue_number, author_login, author_association, body, reaction_counts,
       github_created_at, github_updated_at, first_mined_at, last_mined_at
FROM github_issue_comments
WHERE repository_id = $1 AND issue_number = $2
ORDER BY github_created_at, github_id;

-- name: ListIssueEvents :many
SELECT github_node_id, issue_number, event_type, actor_login, commit_sha, github_created_at, raw_payload, first_mined_at
FROM github_issue_events
WHERE repository_id = $1 AND issue_number = $2
ORDER BY github_created_at, github_node_id;

-- name: GetPullRequest :one
SELECT p.number, p.github_id, i.title, p.state, p.is_draft, p.is_merged, p.author_login,
       p.merged_by_login, p.head_ref, p.head_sha, p.head_repository_full_name, p.base_ref, p.base_sha,
       p.merge_commit_sha, p.commit_count, p.files_changed, p.lines_added, p.lines_deleted,
       p.comment_count, p.review_count, p.review_thread_count, p.requested_reviewer_logins,
       p.github_created_at, p.github_updated_at, p.github_closed_at, p.github_merged_at,
       p.first_mined_at, p.last_mined_at
FROM github_pull_requests p
JOIN github_issues i ON i.repository_id = p.repository_id AND i.number = p.number
WHERE p.repository_id = $1 AND p.number = $2;

-- name: ListPullRequestCommits :many
SELECT position, sha
FROM github_pull_request_commits
WHERE repository_id = $1 AND pull_request_number = $2
ORDER BY position;

-- name: ListPullRequestReviews :many
SELECT github_id, pull_request_number, reviewer_login, author_association, state, body, commit_sha,
       github_submitted_at, github_updated_at, first_mined_at, last_mined_at
FROM github_pull_request_reviews
WHERE repository_id = $1 AND pull_request_number = $2
ORDER BY github_submitted_at NULLS LAST, github_id;

-- name: ListPullRequestReviewComments :many
SELECT github_id, pull_request_number, review_github_id, in_reply_to_github_id, thread_github_node_id,
       author_login, author_association, path, line, original_line, commit_sha, diff_hunk, body,
       github_created_at, github_updated_at, first_mined_at, last_mined_at
FROM github_pull_request_review_comments
WHERE repository_id = $1 AND pull_request_number = $2
ORDER BY github_created_at, github_id;

-- name: ListUnenrichedCommits :many
-- Mined commits of the repository that have no GitHub view yet.
SELECT rc.sha
FROM repository_commits rc
WHERE rc.repository_id = $1
  AND NOT EXISTS (SELECT 1 FROM github_commits g WHERE g.sha = rc.sha)
ORDER BY rc.sha;

-- name: UpsertCommit :batchexec
-- GitHub's view of a commit has no update timestamp (an email can be linked
-- to an account at any time), so the latest fetch always wins.
INSERT INTO github_commits (sha, github_node_id, author_login, committer_login, is_signature_verified, raw_payload)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (sha) DO UPDATE SET
    github_node_id        = EXCLUDED.github_node_id,
    author_login          = EXCLUDED.author_login,
    committer_login       = EXCLUDED.committer_login,
    is_signature_verified = EXCLUDED.is_signature_verified,
    raw_payload           = EXCLUDED.raw_payload,
    last_mined_at         = now();

-- name: DeleteStaleCommitPullRequests :exec
-- Drops links of the fetched commits that GitHub no longer reports.
DELETE FROM github_commit_pull_requests g
WHERE g.repository_id = sqlc.arg(repository_id)
  AND g.sha = ANY(sqlc.arg(fetched_shas)::text[])
  AND NOT EXISTS (
      SELECT 1
      FROM (SELECT unnest(sqlc.arg(shas)::text[]) AS sha, unnest(sqlc.arg(pull_request_numbers)::integer[]) AS number) n
      WHERE n.sha = g.sha AND n.number = g.pull_request_number
  );

-- name: InsertCommitPullRequests :exec
INSERT INTO github_commit_pull_requests (repository_id, sha, pull_request_number)
SELECT sqlc.arg(repository_id), unnest(sqlc.arg(shas)::text[]), unnest(sqlc.arg(pull_request_numbers)::integer[])
ON CONFLICT DO NOTHING;

-- name: GetCommit :one
SELECT g.sha, g.github_node_id, g.author_login, g.committer_login, g.is_signature_verified,
       g.first_mined_at, g.last_mined_at
FROM github_commits g
JOIN repository_commits rc ON rc.sha = g.sha
WHERE rc.repository_id = $1 AND g.sha = $2;

-- name: ListCommitPullRequestNumbers :many
SELECT pull_request_number
FROM github_commit_pull_requests
WHERE repository_id = $1 AND sha = $2
ORDER BY pull_request_number;

-- name: UpsertRelease :batchexec
-- is_latest, reaction counts and asset counts change without updatedAt moving,
-- so equal timestamps update too.
INSERT INTO github_releases (
    github_id, github_node_id, repository_id, tag_name, name, body, tag_commit_sha, is_draft,
    is_prerelease, is_latest, author_login, reaction_counts, asset_count, github_created_at,
    github_updated_at, github_published_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
ON CONFLICT (github_id) DO UPDATE SET
    github_node_id      = EXCLUDED.github_node_id,
    repository_id       = EXCLUDED.repository_id,
    tag_name            = EXCLUDED.tag_name,
    name                = EXCLUDED.name,
    body                = EXCLUDED.body,
    tag_commit_sha      = EXCLUDED.tag_commit_sha,
    is_draft            = EXCLUDED.is_draft,
    is_prerelease       = EXCLUDED.is_prerelease,
    is_latest           = EXCLUDED.is_latest,
    author_login        = EXCLUDED.author_login,
    reaction_counts     = EXCLUDED.reaction_counts,
    asset_count         = EXCLUDED.asset_count,
    github_created_at   = EXCLUDED.github_created_at,
    github_updated_at   = EXCLUDED.github_updated_at,
    github_published_at = EXCLUDED.github_published_at,
    raw_payload         = EXCLUDED.raw_payload,
    last_mined_at       = now()
WHERE github_releases.github_updated_at <= EXCLUDED.github_updated_at;

-- name: UpsertReleaseAsset :batchexec
-- Download counts change without updatedAt moving, so equal timestamps update too.
INSERT INTO github_release_assets (
    github_node_id, repository_id, release_github_id, name, content_type, size_bytes, download_count,
    download_url, digest, uploader_login, github_created_at, github_updated_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (github_node_id) DO UPDATE SET
    repository_id     = EXCLUDED.repository_id,
    release_github_id = EXCLUDED.release_github_id,
    name              = EXCLUDED.name,
    content_type      = EXCLUDED.content_type,
    size_bytes        = EXCLUDED.size_bytes,
    download_count    = EXCLUDED.download_count,
    download_url      = EXCLUDED.download_url,
    digest            = EXCLUDED.digest,
    uploader_login    = EXCLUDED.uploader_login,
    github_created_at = EXCLUDED.github_created_at,
    github_updated_at = EXCLUDED.github_updated_at,
    raw_payload       = EXCLUDED.raw_payload,
    last_mined_at     = now()
WHERE github_release_assets.github_updated_at <= EXCLUDED.github_updated_at;

-- name: GetRelease :one
SELECT github_id, github_node_id, tag_name, name, body, tag_commit_sha, is_draft, is_prerelease, is_latest,
       author_login, reaction_counts, asset_count, github_created_at, github_updated_at,
       github_published_at, first_mined_at, last_mined_at
FROM github_releases
WHERE repository_id = $1 AND github_id = $2;

-- name: ListReleaseAssets :many
SELECT github_node_id, name, content_type, size_bytes, download_count, download_url, digest,
       uploader_login, github_created_at, github_updated_at, first_mined_at, last_mined_at
FROM github_release_assets
WHERE release_github_id = $1
ORDER BY github_created_at, github_node_id;

-- name: ListRepositoryLogins :many
-- Every account the repository's mined GitHub data refers to that is either
-- unmined or stale (older than stale_before), skipping accounts recently
-- confirmed missing.
SELECT DISTINCT l.login::text AS login
FROM (
    SELECT r.owner_login AS login FROM github_repositories r WHERE r.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT i.author_login FROM github_issues i WHERE i.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT unnest(i.assignee_logins) FROM github_issues i WHERE i.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT p.merged_by_login FROM github_pull_requests p WHERE p.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT unnest(p.requested_reviewer_logins) FROM github_pull_requests p WHERE p.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT rv.reviewer_login FROM github_pull_request_reviews rv WHERE rv.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT rvc.author_login FROM github_pull_request_review_comments rvc WHERE rvc.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT ic.author_login FROM github_issue_comments ic WHERE ic.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT e.actor_login FROM github_issue_events e WHERE e.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT rl.author_login FROM github_releases rl WHERE rl.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT a.uploader_login FROM github_release_assets a WHERE a.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT g.author_login FROM github_commits g JOIN repository_commits rc ON rc.sha = g.sha WHERE rc.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT g.committer_login FROM github_commits g JOIN repository_commits rc ON rc.sha = g.sha WHERE rc.repository_id = sqlc.arg(repository_id)
) l
WHERE l.login IS NOT NULL
  AND NOT EXISTS (
      SELECT 1 FROM github_users u
      WHERE lower(u.login) = lower(l.login)
        AND u.last_mined_at > sqlc.arg(stale_before)::timestamptz
  )
  AND NOT EXISTS (
      SELECT 1 FROM github_missing_users m
      WHERE m.login_lower = lower(l.login)
        AND m.checked_at > sqlc.arg(stale_before)::timestamptz
  )
ORDER BY 1;

-- name: ListUnminedLogins :many
-- The given logins that have no github_users row yet and were not recently
-- confirmed missing.
SELECT DISTINCT l::text AS login
FROM unnest(sqlc.arg(logins)::text[]) l
WHERE NOT EXISTS (SELECT 1 FROM github_users u WHERE lower(u.login) = lower(l))
  AND NOT EXISTS (
      SELECT 1 FROM github_missing_users m
      WHERE m.login_lower = lower(l)
        AND m.checked_at > now() - interval '7 days'
  )
ORDER BY 1;

-- name: EnqueuePendingUsers :execrows
-- Records unseen non-bot logins into the per-collection deduplicated pending
-- set, skipping accounts already in github_users or recently confirmed missing.
INSERT INTO github_pending_users (collection_id, login_lower, login)
SELECT DISTINCT ON (lower(l)) sqlc.arg(collection_id)::bigint, lower(l), l
FROM unnest(sqlc.arg(logins)::text[]) l
WHERE NOT EXISTS (SELECT 1 FROM github_users u WHERE lower(u.login) = lower(l))
  AND NOT EXISTS (
      SELECT 1 FROM github_missing_users m
      WHERE m.login_lower = lower(l)
        AND m.checked_at > now() - interval '7 days'
  )
ORDER BY lower(l), l
ON CONFLICT (collection_id, login_lower) DO NOTHING;

-- name: CountPendingUsers :one
SELECT count(*) FROM github_pending_users
WHERE collection_id = sqlc.arg(collection_id);

-- name: ClaimPendingUsers :many
-- Atomically claims up to batch_limit pending logins for a collection's
-- FetchUsers job.
DELETE FROM github_pending_users p
WHERE p.collection_id = sqlc.arg(collection_id)
  AND p.login_lower IN (
      SELECT s.login_lower FROM github_pending_users s
      WHERE s.collection_id = sqlc.arg(collection_id)
      ORDER BY s.enqueued_at, s.login_lower
      FOR UPDATE SKIP LOCKED
      LIMIT sqlc.arg(batch_limit)::integer
  )
RETURNING p.login;

-- name: PruneOldPendingUsers :exec
-- Cleans up stale pending rows left behind by canceled collections.
DELETE FROM github_pending_users
WHERE enqueued_at < now() - interval '24 hours';

-- name: UpsertMissingUsers :exec
-- Records logins that resolved to null / 404 so subsequent batches and runs
-- skip them until the negative-cache TTL expires.
INSERT INTO github_missing_users (login_lower, checked_at)
SELECT DISTINCT lower(l), now()
FROM unnest(sqlc.arg(logins)::text[]) l
ON CONFLICT (login_lower) DO UPDATE SET checked_at = now();

-- name: DeleteMissingUsers :exec
DELETE FROM github_missing_users
WHERE login_lower = ANY(sqlc.arg(logins_lower)::text[]);

-- name: DeleteUserLoginConflicts :batchexec
-- Logins are unique, but a login freed by a rename can be taken by another
-- account. The stale row loses it; it is re-mined if still referenced.
DELETE FROM github_users
WHERE lower(login) = lower(sqlc.arg(login)) AND github_id <> sqlc.arg(github_id);

-- name: UpsertUser :batchexec
-- Follower counts change without updatedAt moving, so equal timestamps update too.
INSERT INTO github_users (
    github_id, github_node_id, login, account_type, name, company, location, email, blog_url,
    is_site_admin, follower_count, following_count, public_repository_count, github_created_at,
    github_updated_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
ON CONFLICT (github_id) DO UPDATE SET
    github_node_id          = EXCLUDED.github_node_id,
    login                   = EXCLUDED.login,
    account_type            = EXCLUDED.account_type,
    name                    = EXCLUDED.name,
    company                 = EXCLUDED.company,
    location                = EXCLUDED.location,
    email                   = EXCLUDED.email,
    blog_url                = EXCLUDED.blog_url,
    is_site_admin           = EXCLUDED.is_site_admin,
    follower_count          = EXCLUDED.follower_count,
    following_count         = EXCLUDED.following_count,
    public_repository_count = EXCLUDED.public_repository_count,
    github_created_at       = EXCLUDED.github_created_at,
    github_updated_at       = EXCLUDED.github_updated_at,
    raw_payload             = EXCLUDED.raw_payload,
    last_mined_at           = now()
WHERE github_users.github_updated_at <= EXCLUDED.github_updated_at;

-- name: GetUserByLogin :one
SELECT github_id, github_node_id, login, account_type, name, company, location, email, blog_url,
       is_site_admin, follower_count, following_count, public_repository_count, github_created_at,
       github_updated_at, first_mined_at, last_mined_at
FROM github_users
WHERE lower(login) = lower(sqlc.arg(login));

-- Dashboard queries. A NULL repository_id means every repository hosted on
-- GitHub. The since/until window applies to github_created_at, and to
-- authored_at for commits.

-- name: ListDashboardEntities :many
SELECT repository_id, owner, name FROM repository_remotes
WHERE platform = 'github'
  AND (sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
ORDER BY lower(owner), lower(name);

-- name: DashboardRepositories :one
-- Snapshot totals of the mined metadata. The sums are meaningless when
-- repository_count is 0.
SELECT count(*) AS repository_count,
       coalesce(sum(star_count), 0)::bigint AS star_count,
       coalesce(sum(fork_count), 0)::bigint AS fork_count,
       coalesce(sum(watcher_count), 0)::bigint AS watcher_count
FROM github_repositories
WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id);

-- name: DashboardCounts :one
SELECT
    (SELECT count(*) FROM github_issues i
     WHERE NOT i.is_pull_request
       AND (sqlc.narg(repository_id)::bigint IS NULL OR i.repository_id = sqlc.narg(repository_id))
       AND (sqlc.narg(since)::timestamptz IS NULL OR i.github_created_at >= sqlc.narg(since))
       AND (sqlc.narg(until)::timestamptz IS NULL OR i.github_created_at < sqlc.narg(until))) AS issue_count,
    (SELECT count(*) FROM github_issues i
     WHERE NOT i.is_pull_request AND i.state = 'open'
       AND (sqlc.narg(repository_id)::bigint IS NULL OR i.repository_id = sqlc.narg(repository_id))
       AND (sqlc.narg(since)::timestamptz IS NULL OR i.github_created_at >= sqlc.narg(since))
       AND (sqlc.narg(until)::timestamptz IS NULL OR i.github_created_at < sqlc.narg(until))) AS open_issue_count,
    (SELECT count(*) FROM github_pull_requests pr
     WHERE (sqlc.narg(repository_id)::bigint IS NULL OR pr.repository_id = sqlc.narg(repository_id))
       AND (sqlc.narg(since)::timestamptz IS NULL OR pr.github_created_at >= sqlc.narg(since))
       AND (sqlc.narg(until)::timestamptz IS NULL OR pr.github_created_at < sqlc.narg(until))) AS pull_request_count,
    (SELECT count(*) FROM github_pull_requests pr
     WHERE pr.state = 'open'
       AND (sqlc.narg(repository_id)::bigint IS NULL OR pr.repository_id = sqlc.narg(repository_id))
       AND (sqlc.narg(since)::timestamptz IS NULL OR pr.github_created_at >= sqlc.narg(since))
       AND (sqlc.narg(until)::timestamptz IS NULL OR pr.github_created_at < sqlc.narg(until))) AS open_pull_request_count,
    (SELECT count(*) FROM github_pull_requests pr
     WHERE pr.is_merged
       AND (sqlc.narg(repository_id)::bigint IS NULL OR pr.repository_id = sqlc.narg(repository_id))
       AND (sqlc.narg(since)::timestamptz IS NULL OR pr.github_created_at >= sqlc.narg(since))
       AND (sqlc.narg(until)::timestamptz IS NULL OR pr.github_created_at < sqlc.narg(until))) AS merged_pull_request_count,
    (SELECT count(*) FROM github_releases r
     WHERE (sqlc.narg(repository_id)::bigint IS NULL OR r.repository_id = sqlc.narg(repository_id))
       AND (sqlc.narg(since)::timestamptz IS NULL OR r.github_created_at >= sqlc.narg(since))
       AND (sqlc.narg(until)::timestamptz IS NULL OR r.github_created_at < sqlc.narg(until))) AS release_count,
    -- Like CountContributors, over the window and across repositories.
    (SELECT count(DISTINCT coalesce(g.author_login, lower(c.author_email)))
     FROM commits c
     LEFT JOIN github_commits g ON g.sha = c.sha
     WHERE EXISTS (
         SELECT 1 FROM repository_commits rc
         JOIN repository_remotes rr ON rr.repository_id = rc.repository_id AND rr.platform = 'github'
         WHERE rc.sha = c.sha
           AND (sqlc.narg(repository_id)::bigint IS NULL OR rc.repository_id = sqlc.narg(repository_id)))
       AND (sqlc.narg(since)::timestamptz IS NULL OR c.authored_at >= sqlc.narg(since))
       AND (sqlc.narg(until)::timestamptz IS NULL OR c.authored_at < sqlc.narg(until))) AS contributor_count;

-- name: DashboardDateRange :one
-- Bounds of github_created_at over issues (which include pull requests) and
-- releases.
SELECT least(
    (SELECT min(github_created_at) FROM github_issues
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id)),
    (SELECT min(github_created_at) FROM github_releases
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
) AS first_at,
greatest(
    (SELECT max(github_created_at) FROM github_issues
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id)),
    (SELECT max(github_created_at) FROM github_releases
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
) AS last_at;

-- name: DashboardLastMinedAt :one
SELECT greatest(
    (SELECT max(last_mined_at) FROM github_repositories
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id)),
    (SELECT max(last_mined_at) FROM github_issues
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id)),
    (SELECT max(last_mined_at) FROM github_releases
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id)),
    (SELECT max(g.last_mined_at) FROM github_commits g
     JOIN repository_commits rc ON rc.sha = g.sha
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR rc.repository_id = sqlc.narg(repository_id))
) AS last_mined_at;

-- name: DashboardActivity :many
-- Events per interval up to until, one series per event. Everything before since
-- falls in one bucket just before since's (platform.BuildGraphs): it
-- starts the cumulative graphs, and stays out of the per-interval ones even
-- when since is mid-interval.
SELECT 'issues_opened'::text AS series,
       CASE WHEN github_created_at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, github_created_at, 'UTC') END::timestamptz AS bucket,
       count(*) AS value
FROM github_issues
WHERE NOT is_pull_request
  AND (sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
  AND (sqlc.narg(until)::timestamptz IS NULL OR github_created_at < sqlc.narg(until))
GROUP BY 2
UNION ALL
SELECT 'issues_closed', CASE WHEN github_closed_at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, github_closed_at, 'UTC') END::timestamptz, count(*)
FROM github_issues
WHERE NOT is_pull_request AND github_closed_at IS NOT NULL
  AND (sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
  AND (sqlc.narg(until)::timestamptz IS NULL OR github_closed_at < sqlc.narg(until))
GROUP BY 2
UNION ALL
SELECT 'pull_requests_opened', CASE WHEN github_created_at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, github_created_at, 'UTC') END::timestamptz, count(*)
FROM github_pull_requests
WHERE (sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
  AND (sqlc.narg(until)::timestamptz IS NULL OR github_created_at < sqlc.narg(until))
GROUP BY 2
UNION ALL
SELECT 'pull_requests_merged', CASE WHEN github_merged_at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, github_merged_at, 'UTC') END::timestamptz, count(*)
FROM github_pull_requests
WHERE is_merged AND github_merged_at IS NOT NULL
  AND (sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
  AND (sqlc.narg(until)::timestamptz IS NULL OR github_merged_at < sqlc.narg(until))
GROUP BY 2
UNION ALL
SELECT 'releases', CASE WHEN github_created_at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, github_created_at, 'UTC') END::timestamptz, count(*)
FROM github_releases
WHERE (sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
  AND (sqlc.narg(until)::timestamptz IS NULL OR github_created_at < sqlc.narg(until))
GROUP BY 2
ORDER BY 1, 2;

-- Repository data management (admin). Each part is removed on its own; see
-- DataParts in enricher.go.

-- name: RepositoryDataCounts :one
SELECT
    (SELECT count(*) FROM github_repositories r WHERE r.repository_id = sqlc.arg(repository_id)) AS metadata_count,
    (SELECT max(r.last_mined_at) FROM github_repositories r WHERE r.repository_id = sqlc.arg(repository_id)) AS metadata_last_mined_at,
    (SELECT count(*) FROM github_issues i WHERE i.repository_id = sqlc.arg(repository_id) AND NOT i.is_pull_request) AS issue_count,
    (SELECT max(i.last_mined_at) FROM github_issues i WHERE i.repository_id = sqlc.arg(repository_id) AND NOT i.is_pull_request) AS issue_last_mined_at,
    (SELECT count(*) FROM github_pull_requests p WHERE p.repository_id = sqlc.arg(repository_id)) AS pull_request_count,
    (SELECT max(p.last_mined_at) FROM github_pull_requests p WHERE p.repository_id = sqlc.arg(repository_id)) AS pull_request_last_mined_at,
    (SELECT count(*) FROM repository_commits rc JOIN github_commits g ON g.sha = rc.sha
     WHERE rc.repository_id = sqlc.arg(repository_id)) AS commit_count,
    (SELECT count(*) FROM repository_commits rc JOIN github_commits g ON g.sha = rc.sha
     WHERE rc.repository_id = sqlc.arg(repository_id)
       AND EXISTS (SELECT 1 FROM repository_commits o WHERE o.sha = rc.sha AND o.repository_id <> sqlc.arg(repository_id))) AS commit_shared_count,
    (SELECT max(g.last_mined_at) FROM repository_commits rc JOIN github_commits g ON g.sha = rc.sha
     WHERE rc.repository_id = sqlc.arg(repository_id)) AS commit_last_mined_at,
    (SELECT count(*) FROM github_releases r WHERE r.repository_id = sqlc.arg(repository_id)) AS release_count,
    (SELECT max(r.last_mined_at) FROM github_releases r WHERE r.repository_id = sqlc.arg(repository_id)) AS release_last_mined_at;

-- name: DeleteRepositoryMetadata :exec
DELETE FROM github_repositories WHERE repository_id = $1;

-- name: DeleteConversationComments :exec
-- Comments of the repository's issues (is_pull_request false) or of its pull
-- requests (true).
DELETE FROM github_issue_comments c USING github_issues i
WHERE c.repository_id = sqlc.arg(repository_id) AND i.repository_id = c.repository_id
  AND i.number = c.issue_number AND i.is_pull_request = sqlc.arg(is_pull_request);

-- name: DeleteConversationEvents :exec
DELETE FROM github_issue_events e USING github_issues i
WHERE e.repository_id = sqlc.arg(repository_id) AND i.repository_id = e.repository_id
  AND i.number = e.issue_number AND i.is_pull_request = sqlc.arg(is_pull_request);

-- name: DeleteConversations :exec
DELETE FROM github_issues WHERE repository_id = sqlc.arg(repository_id) AND is_pull_request = sqlc.arg(is_pull_request);

-- name: DeletePullRequestCommits :exec
DELETE FROM github_pull_request_commits WHERE repository_id = $1;

-- name: DeletePullRequestReviews :exec
DELETE FROM github_pull_request_reviews WHERE repository_id = $1;

-- name: DeletePullRequestReviewComments :exec
DELETE FROM github_pull_request_review_comments WHERE repository_id = $1;

-- name: DeletePullRequests :exec
DELETE FROM github_pull_requests WHERE repository_id = $1;

-- name: DeleteCommitPullRequests :exec
DELETE FROM github_commit_pull_requests WHERE repository_id = $1;

-- name: DeleteRepositoryGitHubCommits :exec
-- GitHub's view of the repository's commits, except those other
-- repositories (forks) also contain.
DELETE FROM github_commits g USING repository_commits rc
WHERE rc.repository_id = sqlc.arg(repository_id) AND g.sha = rc.sha
  AND NOT EXISTS (SELECT 1 FROM repository_commits o WHERE o.sha = g.sha AND o.repository_id <> sqlc.arg(repository_id));

-- name: DeleteReleaseAssets :exec
DELETE FROM github_release_assets WHERE repository_id = $1;

-- name: DeleteReleases :exec
DELETE FROM github_releases WHERE repository_id = $1;

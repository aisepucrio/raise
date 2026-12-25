-- name: UpsertProject :exec
INSERT INTO gitlab_projects (
    repository_id, gitlab_id, path_with_namespace, description, default_branch, visibility, language_percentages,
    topic_names, is_archived, is_fork, parent_path_with_namespace, star_count, fork_count, open_issue_count,
    open_merge_request_count, gitlab_created_at, gitlab_updated_at, gitlab_last_activity_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
ON CONFLICT (repository_id) DO UPDATE SET
    gitlab_id                  = EXCLUDED.gitlab_id,
    path_with_namespace        = EXCLUDED.path_with_namespace,
    description                = EXCLUDED.description,
    default_branch             = EXCLUDED.default_branch,
    visibility                 = EXCLUDED.visibility,
    language_percentages       = EXCLUDED.language_percentages,
    topic_names                = EXCLUDED.topic_names,
    is_archived                = EXCLUDED.is_archived,
    is_fork                    = EXCLUDED.is_fork,
    parent_path_with_namespace = EXCLUDED.parent_path_with_namespace,
    star_count                 = EXCLUDED.star_count,
    fork_count                 = EXCLUDED.fork_count,
    open_issue_count           = EXCLUDED.open_issue_count,
    open_merge_request_count   = EXCLUDED.open_merge_request_count,
    gitlab_created_at          = EXCLUDED.gitlab_created_at,
    gitlab_updated_at          = EXCLUDED.gitlab_updated_at,
    gitlab_last_activity_at    = EXCLUDED.gitlab_last_activity_at,
    raw_payload                = EXCLUDED.raw_payload,
    last_mined_at              = now()
-- Counts (stars, forks) change without updatedAt moving, so equal timestamps update too.
WHERE gitlab_projects.gitlab_updated_at <= EXCLUDED.gitlab_updated_at;

-- name: UpsertIssue :batchexec
INSERT INTO gitlab_issues (
    repository_id, number, gitlab_id, title, description, state, issue_type, author_username, label_names,
    assignee_usernames, milestone_title, comment_count, upvote_count, downvote_count, is_confidential,
    gitlab_created_at, gitlab_updated_at, gitlab_closed_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
ON CONFLICT (repository_id, number) DO UPDATE SET
    gitlab_id          = EXCLUDED.gitlab_id,
    title              = EXCLUDED.title,
    description        = EXCLUDED.description,
    state              = EXCLUDED.state,
    issue_type         = EXCLUDED.issue_type,
    author_username    = EXCLUDED.author_username,
    label_names        = EXCLUDED.label_names,
    assignee_usernames = EXCLUDED.assignee_usernames,
    milestone_title    = EXCLUDED.milestone_title,
    comment_count      = EXCLUDED.comment_count,
    upvote_count       = EXCLUDED.upvote_count,
    downvote_count     = EXCLUDED.downvote_count,
    is_confidential    = EXCLUDED.is_confidential,
    gitlab_created_at  = EXCLUDED.gitlab_created_at,
    gitlab_updated_at  = EXCLUDED.gitlab_updated_at,
    gitlab_closed_at   = EXCLUDED.gitlab_closed_at,
    raw_payload        = EXCLUDED.raw_payload,
    last_mined_at      = now()
-- Never overwrite newer data with an older snapshot (batches can run out of order).
WHERE gitlab_issues.gitlab_updated_at <= EXCLUDED.gitlab_updated_at;

-- name: UpsertMergeRequest :batchexec
INSERT INTO gitlab_merge_requests (
    repository_id, number, gitlab_id, title, description, state, is_draft, author_username, merged_by_username,
    label_names, assignee_usernames, reviewer_usernames, approver_usernames, milestone_title, source_branch,
    source_path_with_namespace, target_branch, head_sha, merge_commit_sha, commit_count, files_changed,
    lines_added, lines_deleted, comment_count, upvote_count, downvote_count, gitlab_created_at,
    gitlab_updated_at, gitlab_merged_at, gitlab_closed_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20,
          $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31)
ON CONFLICT (repository_id, number) DO UPDATE SET
    gitlab_id                  = EXCLUDED.gitlab_id,
    title                      = EXCLUDED.title,
    description                = EXCLUDED.description,
    state                      = EXCLUDED.state,
    is_draft                   = EXCLUDED.is_draft,
    author_username            = EXCLUDED.author_username,
    merged_by_username         = EXCLUDED.merged_by_username,
    label_names                = EXCLUDED.label_names,
    assignee_usernames         = EXCLUDED.assignee_usernames,
    reviewer_usernames         = EXCLUDED.reviewer_usernames,
    approver_usernames         = EXCLUDED.approver_usernames,
    milestone_title            = EXCLUDED.milestone_title,
    source_branch              = EXCLUDED.source_branch,
    source_path_with_namespace = EXCLUDED.source_path_with_namespace,
    target_branch              = EXCLUDED.target_branch,
    head_sha                   = EXCLUDED.head_sha,
    merge_commit_sha           = EXCLUDED.merge_commit_sha,
    commit_count               = EXCLUDED.commit_count,
    files_changed              = EXCLUDED.files_changed,
    lines_added                = EXCLUDED.lines_added,
    lines_deleted              = EXCLUDED.lines_deleted,
    comment_count              = EXCLUDED.comment_count,
    upvote_count               = EXCLUDED.upvote_count,
    downvote_count             = EXCLUDED.downvote_count,
    gitlab_created_at          = EXCLUDED.gitlab_created_at,
    gitlab_updated_at          = EXCLUDED.gitlab_updated_at,
    gitlab_merged_at           = EXCLUDED.gitlab_merged_at,
    gitlab_closed_at           = EXCLUDED.gitlab_closed_at,
    raw_payload                = EXCLUDED.raw_payload,
    last_mined_at              = now()
WHERE gitlab_merge_requests.gitlab_updated_at <= EXCLUDED.gitlab_updated_at;

-- name: UpsertMergeRequestCommit :batchexec
-- A push changes the commit at a position. Skipped when a newer snapshot of the
-- merge request than the one listing these commits is stored.
INSERT INTO gitlab_merge_request_commits (repository_id, merge_request_number, position, sha)
SELECT mr.repository_id, mr.number, sqlc.arg(position)::integer, sqlc.arg(sha)::text
FROM gitlab_merge_requests mr
WHERE mr.repository_id = sqlc.arg(repository_id) AND mr.number = sqlc.arg(merge_request_number)
  AND mr.gitlab_updated_at <= sqlc.arg(merge_request_updated_at)
ON CONFLICT (repository_id, merge_request_number, position) DO UPDATE SET sha = EXCLUDED.sha
WHERE gitlab_merge_request_commits.sha <> EXCLUDED.sha;

-- name: TrimMergeRequestCommits :batchexec
-- Drops positions beyond the merge request's last commit (after a force push),
-- with the same guard as UpsertMergeRequestCommit.
DELETE FROM gitlab_merge_request_commits c
USING gitlab_merge_requests mr
WHERE c.repository_id = sqlc.arg(repository_id) AND c.merge_request_number = sqlc.arg(merge_request_number)
  AND c.position >= sqlc.arg(commit_count)::integer
  AND mr.repository_id = c.repository_id AND mr.number = c.merge_request_number
  AND mr.gitlab_updated_at <= sqlc.arg(merge_request_updated_at);

-- name: UpsertNote :batchexec
INSERT INTO gitlab_notes (
    repository_id, gitlab_id, noteable_type, noteable_number, discussion_gitlab_id, author_username, body,
    is_system, system_action, is_internal, is_resolved, diff_path, diff_old_line, diff_line, gitlab_created_at,
    gitlab_updated_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
ON CONFLICT (repository_id, gitlab_id) DO UPDATE SET
    noteable_type        = EXCLUDED.noteable_type,
    noteable_number      = EXCLUDED.noteable_number,
    discussion_gitlab_id = EXCLUDED.discussion_gitlab_id,
    author_username      = EXCLUDED.author_username,
    body                 = EXCLUDED.body,
    is_system            = EXCLUDED.is_system,
    system_action        = EXCLUDED.system_action,
    is_internal          = EXCLUDED.is_internal,
    is_resolved          = EXCLUDED.is_resolved,
    diff_path            = EXCLUDED.diff_path,
    diff_old_line        = EXCLUDED.diff_old_line,
    diff_line            = EXCLUDED.diff_line,
    gitlab_created_at    = EXCLUDED.gitlab_created_at,
    gitlab_updated_at    = EXCLUDED.gitlab_updated_at,
    raw_payload          = EXCLUDED.raw_payload,
    last_mined_at        = now()
WHERE gitlab_notes.gitlab_updated_at <= EXCLUDED.gitlab_updated_at;

-- name: GetProject :one
SELECT repository_id, gitlab_id, path_with_namespace, description, default_branch, visibility,
       language_percentages, topic_names, is_archived, is_fork, parent_path_with_namespace, star_count, fork_count,
       open_issue_count, open_merge_request_count, gitlab_created_at, gitlab_updated_at, gitlab_last_activity_at,
       first_mined_at, last_mined_at
FROM gitlab_projects
WHERE repository_id = $1;

-- name: GetIssue :one
SELECT number, gitlab_id, title, description, state, issue_type, author_username, label_names, assignee_usernames,
       milestone_title, comment_count, upvote_count, downvote_count, is_confidential, gitlab_created_at,
       gitlab_updated_at, gitlab_closed_at, first_mined_at, last_mined_at
FROM gitlab_issues
WHERE repository_id = $1 AND number = $2;

-- name: GetMergeRequest :one
SELECT number, gitlab_id, title, description, state, is_draft, author_username, merged_by_username, label_names,
       assignee_usernames, reviewer_usernames, approver_usernames, milestone_title, source_branch,
       source_path_with_namespace, target_branch, head_sha, merge_commit_sha, commit_count, files_changed,
       lines_added, lines_deleted, comment_count, upvote_count, downvote_count, gitlab_created_at,
       gitlab_updated_at, gitlab_merged_at, gitlab_closed_at, first_mined_at, last_mined_at
FROM gitlab_merge_requests
WHERE repository_id = $1 AND number = $2;

-- name: ListMergeRequestCommits :many
SELECT position, sha
FROM gitlab_merge_request_commits
WHERE repository_id = $1 AND merge_request_number = $2
ORDER BY position;

-- name: ListNotes :many
SELECT gitlab_id, discussion_gitlab_id, author_username, body, is_system, system_action, is_internal, is_resolved,
       diff_path, diff_old_line, diff_line, gitlab_created_at, gitlab_updated_at, first_mined_at, last_mined_at
FROM gitlab_notes
WHERE repository_id = $1 AND noteable_type = $2 AND noteable_number = $3
ORDER BY gitlab_created_at, gitlab_id;

-- name: GetUserByUsername :one
SELECT host, gitlab_id, username, name, state, is_bot, public_email, location, organization, job_title,
       gitlab_created_at, first_mined_at, last_mined_at
FROM gitlab_users
WHERE host = sqlc.arg(host) AND lower(username) = lower(sqlc.arg(username));

-- name: ListRepositoryUsernames :many
-- Every account the repository's mined GitLab data refers to that is either
-- unmined or stale (older than stale_before), skipping accounts recently
-- confirmed missing.
SELECT DISTINCT lower(l.username)::text AS username
FROM (
    SELECT i.author_username AS username FROM gitlab_issues i WHERE i.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT unnest(i.assignee_usernames) FROM gitlab_issues i WHERE i.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT m.author_username FROM gitlab_merge_requests m WHERE m.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT m.merged_by_username FROM gitlab_merge_requests m WHERE m.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT unnest(m.assignee_usernames || m.reviewer_usernames || m.approver_usernames)
              FROM gitlab_merge_requests m WHERE m.repository_id = sqlc.arg(repository_id)
    UNION ALL SELECT n.author_username FROM gitlab_notes n WHERE n.repository_id = sqlc.arg(repository_id)
) l
WHERE l.username IS NOT NULL
  AND NOT EXISTS (
      SELECT 1 FROM gitlab_users u
      WHERE u.host = sqlc.arg(host) AND lower(u.username) = lower(l.username)
        AND u.last_mined_at > sqlc.arg(stale_before)::timestamptz
  )
  AND NOT EXISTS (
      SELECT 1 FROM gitlab_missing_users m
      WHERE m.host = sqlc.arg(host) AND m.username_lower = lower(l.username)
        AND m.checked_at > sqlc.arg(stale_before)::timestamptz
  )
ORDER BY 1;

-- name: EnqueuePendingUsers :execrows
-- Records unseen usernames into the per-collection deduplicated pending set,
-- skipping accounts already in gitlab_users or recently confirmed missing.
INSERT INTO gitlab_pending_users (collection_id, host, username_lower)
SELECT DISTINCT sqlc.arg(collection_id)::bigint, sqlc.arg(host)::text, lower(l)
FROM unnest(sqlc.arg(usernames)::text[]) l
WHERE NOT EXISTS (SELECT 1 FROM gitlab_users u WHERE u.host = sqlc.arg(host)::text AND lower(u.username) = lower(l))
  AND NOT EXISTS (
      SELECT 1 FROM gitlab_missing_users m
      WHERE m.host = sqlc.arg(host)::text AND m.username_lower = lower(l)
        AND m.checked_at > now() - interval '7 days'
  )
ORDER BY 3
ON CONFLICT (collection_id, host, username_lower) DO NOTHING;

-- name: CountPendingUsers :one
SELECT count(*) FROM gitlab_pending_users
WHERE collection_id = sqlc.arg(collection_id) AND host = sqlc.arg(host);

-- name: ClaimPendingUsers :many
-- Atomically claims up to batch_limit pending usernames for a collection's
-- FetchUsers job.
DELETE FROM gitlab_pending_users p
WHERE p.collection_id = sqlc.arg(collection_id) AND p.host = sqlc.arg(host)
  AND p.username_lower IN (
      SELECT s.username_lower FROM gitlab_pending_users s
      WHERE s.collection_id = sqlc.arg(collection_id) AND s.host = sqlc.arg(host)
      ORDER BY s.enqueued_at, s.username_lower
      FOR UPDATE SKIP LOCKED
      LIMIT sqlc.arg(batch_limit)::integer
  )
RETURNING p.username_lower;

-- name: PruneOldPendingUsers :exec
-- Cleans up stale pending rows left behind by canceled collections.
DELETE FROM gitlab_pending_users
WHERE enqueued_at < now() - interval '24 hours';

-- name: UpsertMissingUsers :exec
-- Records usernames GitLab returned no account for, so subsequent batches
-- and runs skip them until the negative-cache TTL expires.
INSERT INTO gitlab_missing_users (host, username_lower, checked_at)
SELECT DISTINCT sqlc.arg(host)::text, lower(l), now()
FROM unnest(sqlc.arg(usernames)::text[]) l
ORDER BY 2
ON CONFLICT (host, username_lower) DO UPDATE SET checked_at = now();

-- name: DeleteMissingUsers :exec
DELETE FROM gitlab_missing_users
WHERE host = sqlc.arg(host) AND username_lower = ANY(sqlc.arg(usernames_lower)::text[]);

-- name: DeleteUsernameConflicts :batchexec
-- Usernames are unique, but one freed by a rename can be taken by another
-- account. The stale row loses it; it is re-mined if still referenced.
DELETE FROM gitlab_users
WHERE host = sqlc.arg(host) AND lower(username) = lower(sqlc.arg(username)) AND gitlab_id <> sqlc.arg(gitlab_id);

-- name: UpsertUser :batchexec
-- Profiles have no update timestamp, so the latest fetch always wins.
INSERT INTO gitlab_users (
    host, gitlab_id, username, name, state, is_bot, public_email, location, organization, job_title,
    gitlab_created_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (host, gitlab_id) DO UPDATE SET
    username          = EXCLUDED.username,
    name              = EXCLUDED.name,
    state             = EXCLUDED.state,
    is_bot            = EXCLUDED.is_bot,
    public_email      = EXCLUDED.public_email,
    location          = EXCLUDED.location,
    organization      = EXCLUDED.organization,
    job_title         = EXCLUDED.job_title,
    gitlab_created_at = EXCLUDED.gitlab_created_at,
    raw_payload       = EXCLUDED.raw_payload,
    last_mined_at     = now();

-- Dashboard queries. A NULL repository_id means every repository hosted on
-- GitLab. The since/until window applies to gitlab_created_at.

-- name: ListDashboardEntities :many
SELECT repository_id, owner, name FROM repository_remotes
WHERE platform = 'gitlab'
  AND (sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
ORDER BY lower(owner), lower(name);

-- name: DashboardProjects :one
-- Snapshot totals of the mined metadata. The sums are meaningless when
-- project_count is 0.
SELECT count(*) AS project_count,
       coalesce(sum(star_count), 0)::bigint AS star_count,
       coalesce(sum(fork_count), 0)::bigint AS fork_count
FROM gitlab_projects
WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id);

-- name: DashboardCounts :one
WITH issues AS (
    SELECT state FROM gitlab_issues
    WHERE (sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
      AND (sqlc.narg(since)::timestamptz IS NULL OR gitlab_created_at >= sqlc.narg(since))
      AND (sqlc.narg(until)::timestamptz IS NULL OR gitlab_created_at < sqlc.narg(until))
), merge_requests AS (
    SELECT state FROM gitlab_merge_requests
    WHERE (sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
      AND (sqlc.narg(since)::timestamptz IS NULL OR gitlab_created_at >= sqlc.narg(since))
      AND (sqlc.narg(until)::timestamptz IS NULL OR gitlab_created_at < sqlc.narg(until))
)
SELECT
    (SELECT count(*) FROM issues) AS issue_count,
    (SELECT count(*) FROM issues WHERE state = 'opened') AS open_issue_count,
    (SELECT count(*) FROM merge_requests) AS merge_request_count,
    (SELECT count(*) FROM merge_requests WHERE state = 'opened') AS open_merge_request_count,
    (SELECT count(*) FROM merge_requests WHERE state = 'merged') AS merged_merge_request_count,
    (SELECT count(*) FROM gitlab_notes
     WHERE NOT is_system
       AND (sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
       AND (sqlc.narg(since)::timestamptz IS NULL OR gitlab_created_at >= sqlc.narg(since))
       AND (sqlc.narg(until)::timestamptz IS NULL OR gitlab_created_at < sqlc.narg(until))) AS comment_count;

-- name: DashboardDateRange :one
-- Bounds of gitlab_created_at over issues and merge requests.
SELECT least(
    (SELECT min(gitlab_created_at) FROM gitlab_issues
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id)),
    (SELECT min(gitlab_created_at) FROM gitlab_merge_requests
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
) AS first_at,
greatest(
    (SELECT max(gitlab_created_at) FROM gitlab_issues
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id)),
    (SELECT max(gitlab_created_at) FROM gitlab_merge_requests
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
) AS last_at;

-- name: DashboardLastMinedAt :one
SELECT greatest(
    (SELECT max(last_mined_at) FROM gitlab_projects
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id)),
    (SELECT max(last_mined_at) FROM gitlab_issues
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id)),
    (SELECT max(last_mined_at) FROM gitlab_merge_requests
     WHERE sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
) AS last_mined_at;

-- name: DashboardActivity :many
-- Events per interval up to until, one series per event. Everything before since
-- falls in one bucket just before since's (platform.BuildGraphs): it
-- starts the cumulative graphs, and stays out of the per-interval ones even
-- when since is mid-interval.
SELECT series::text AS series,
       CASE WHEN at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, at, 'UTC') END::timestamptz AS bucket,
       count(*) AS value
FROM (
    SELECT 'issues_opened' AS series, repository_id, gitlab_created_at AS at FROM gitlab_issues
    UNION ALL SELECT 'issues_closed', repository_id, gitlab_closed_at FROM gitlab_issues
    UNION ALL SELECT 'merge_requests_opened', repository_id, gitlab_created_at FROM gitlab_merge_requests
    UNION ALL SELECT 'merge_requests_merged', repository_id, gitlab_merged_at FROM gitlab_merge_requests
) e
WHERE at IS NOT NULL
  AND (sqlc.narg(repository_id)::bigint IS NULL OR repository_id = sqlc.narg(repository_id))
  AND (sqlc.narg(until)::timestamptz IS NULL OR at < sqlc.narg(until))
GROUP BY 1, 2
ORDER BY 1, 2;

-- Repository data management (admin). Each part is removed on its own; see
-- RepositoryData in enricher.go.

-- name: RepositoryDataCounts :one
SELECT
    (SELECT count(*) FROM gitlab_projects p WHERE p.repository_id = sqlc.arg(repository_id)) AS metadata_count,
    (SELECT max(p.last_mined_at) FROM gitlab_projects p WHERE p.repository_id = sqlc.arg(repository_id)) AS metadata_last_mined_at,
    (SELECT count(*) FROM gitlab_issues i WHERE i.repository_id = sqlc.arg(repository_id)) AS issue_count,
    (SELECT max(i.last_mined_at) FROM gitlab_issues i WHERE i.repository_id = sqlc.arg(repository_id)) AS issue_last_mined_at,
    (SELECT count(*) FROM gitlab_merge_requests m WHERE m.repository_id = sqlc.arg(repository_id)) AS merge_request_count,
    (SELECT max(m.last_mined_at) FROM gitlab_merge_requests m WHERE m.repository_id = sqlc.arg(repository_id)) AS merge_request_last_mined_at;

-- name: DeleteProject :exec
DELETE FROM gitlab_projects WHERE repository_id = $1;

-- name: DeleteNotes :exec
DELETE FROM gitlab_notes WHERE repository_id = $1 AND noteable_type = $2;

-- name: DeleteIssues :exec
DELETE FROM gitlab_issues WHERE repository_id = $1;

-- name: DeleteMergeRequestCommits :exec
DELETE FROM gitlab_merge_request_commits WHERE repository_id = $1;

-- name: DeleteMergeRequests :exec
DELETE FROM gitlab_merge_requests WHERE repository_id = $1;

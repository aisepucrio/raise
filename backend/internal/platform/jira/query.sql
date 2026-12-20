-- name: UpsertSite :one
INSERT INTO jira_sites (base_url) VALUES ($1)
ON CONFLICT (base_url) DO UPDATE SET base_url = EXCLUDED.base_url
RETURNING id;

-- name: UpsertProject :exec
-- Projects have no update timestamp: the latest snapshot wins.
INSERT INTO jira_projects (
    site_id, jira_id, key, name, description, project_type, is_team_managed, lead_account_id, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (site_id, jira_id) DO UPDATE SET
    key             = EXCLUDED.key,
    name            = EXCLUDED.name,
    description     = EXCLUDED.description,
    project_type    = EXCLUDED.project_type,
    is_team_managed = EXCLUDED.is_team_managed,
    lead_account_id = EXCLUDED.lead_account_id,
    raw_payload     = EXCLUDED.raw_payload,
    last_mined_at   = now();

-- name: UpsertUser :batchexec
-- Users are embedded in issues, comments and changelogs, which don't all
-- carry every field, so known values are never replaced by NULL.
INSERT INTO jira_users (site_id, account_id, display_name, email_address, account_type, time_zone, is_active, raw_payload)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (site_id, account_id) DO UPDATE SET
    display_name  = coalesce(EXCLUDED.display_name, jira_users.display_name),
    email_address = coalesce(EXCLUDED.email_address, jira_users.email_address),
    account_type  = coalesce(EXCLUDED.account_type, jira_users.account_type),
    time_zone     = coalesce(EXCLUDED.time_zone, jira_users.time_zone),
    is_active     = coalesce(EXCLUDED.is_active, jira_users.is_active),
    raw_payload   = EXCLUDED.raw_payload,
    last_mined_at = now();

-- name: UpsertSprint :batchexec
INSERT INTO jira_sprints (
    site_id, jira_id, board_jira_id, name, goal, state, jira_starts_at, jira_ends_at, jira_completed_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (site_id, jira_id) DO UPDATE SET
    board_jira_id     = EXCLUDED.board_jira_id,
    name              = EXCLUDED.name,
    goal              = EXCLUDED.goal,
    state             = EXCLUDED.state,
    jira_starts_at    = EXCLUDED.jira_starts_at,
    jira_ends_at      = EXCLUDED.jira_ends_at,
    jira_completed_at = EXCLUDED.jira_completed_at,
    raw_payload       = EXCLUDED.raw_payload,
    last_mined_at     = now();

-- name: UpsertIssue :batchexec
INSERT INTO jira_issues (
    site_id, jira_id, key, project_jira_id, issue_type_name, is_subtask, parent_jira_id, summary,
    description_adf, description_text, status_name, status_category, priority_name, resolution_name,
    creator_account_id, reporter_account_id, assignee_account_id, label_names, component_names,
    fix_version_names, due_date, original_estimate_seconds, remaining_estimate_seconds, time_spent_seconds,
    comment_count, vote_count, watch_count, jira_created_at, jira_updated_at, jira_resolved_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22,
          $23, $24, $25, $26, $27, $28, $29, $30, $31)
ON CONFLICT (site_id, jira_id) DO UPDATE SET
    key                        = EXCLUDED.key,
    project_jira_id            = EXCLUDED.project_jira_id,
    issue_type_name            = EXCLUDED.issue_type_name,
    is_subtask                 = EXCLUDED.is_subtask,
    parent_jira_id             = EXCLUDED.parent_jira_id,
    summary                    = EXCLUDED.summary,
    description_adf            = EXCLUDED.description_adf,
    description_text           = EXCLUDED.description_text,
    status_name                = EXCLUDED.status_name,
    status_category            = EXCLUDED.status_category,
    priority_name              = EXCLUDED.priority_name,
    resolution_name            = EXCLUDED.resolution_name,
    creator_account_id         = EXCLUDED.creator_account_id,
    reporter_account_id        = EXCLUDED.reporter_account_id,
    assignee_account_id        = EXCLUDED.assignee_account_id,
    label_names                = EXCLUDED.label_names,
    component_names            = EXCLUDED.component_names,
    fix_version_names          = EXCLUDED.fix_version_names,
    due_date                   = EXCLUDED.due_date,
    original_estimate_seconds  = EXCLUDED.original_estimate_seconds,
    remaining_estimate_seconds = EXCLUDED.remaining_estimate_seconds,
    time_spent_seconds         = EXCLUDED.time_spent_seconds,
    comment_count              = EXCLUDED.comment_count,
    vote_count                 = EXCLUDED.vote_count,
    watch_count                = EXCLUDED.watch_count,
    jira_created_at            = EXCLUDED.jira_created_at,
    jira_updated_at            = EXCLUDED.jira_updated_at,
    jira_resolved_at           = EXCLUDED.jira_resolved_at,
    raw_payload                = EXCLUDED.raw_payload,
    last_mined_at              = now()
-- Never overwrite newer data with an older snapshot (batches can run out of order).
WHERE jira_issues.jira_updated_at <= EXCLUDED.jira_updated_at;

-- name: UpsertComment :batchexec
INSERT INTO jira_issue_comments (
    site_id, jira_id, issue_jira_id, author_account_id, update_author_account_id, body_adf, body_text,
    jira_created_at, jira_updated_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (site_id, jira_id) DO UPDATE SET
    issue_jira_id            = EXCLUDED.issue_jira_id,
    author_account_id        = EXCLUDED.author_account_id,
    update_author_account_id = EXCLUDED.update_author_account_id,
    body_adf                 = EXCLUDED.body_adf,
    body_text                = EXCLUDED.body_text,
    jira_created_at          = EXCLUDED.jira_created_at,
    jira_updated_at          = EXCLUDED.jira_updated_at,
    raw_payload              = EXCLUDED.raw_payload,
    last_mined_at            = now()
WHERE jira_issue_comments.jira_updated_at <= EXCLUDED.jira_updated_at;

-- name: UpsertWorklog :batchexec
INSERT INTO jira_worklogs (
    site_id, jira_id, issue_jira_id, author_account_id, time_spent_seconds, comment_text,
    jira_started_at, jira_created_at, jira_updated_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (site_id, jira_id) DO UPDATE SET
    issue_jira_id      = EXCLUDED.issue_jira_id,
    author_account_id  = EXCLUDED.author_account_id,
    time_spent_seconds = EXCLUDED.time_spent_seconds,
    comment_text       = EXCLUDED.comment_text,
    jira_started_at    = EXCLUDED.jira_started_at,
    jira_created_at    = EXCLUDED.jira_created_at,
    jira_updated_at    = EXCLUDED.jira_updated_at,
    raw_payload        = EXCLUDED.raw_payload,
    last_mined_at      = now()
WHERE jira_worklogs.jira_updated_at <= EXCLUDED.jira_updated_at;

-- name: UpsertLink :batchexec
-- Both issues of a link list it, with the same ID. Written only while the
-- snapshot of the issue that lists it is the stored one, so an older
-- snapshot can't bring back a link a newer one removed.
INSERT INTO jira_issue_links (site_id, jira_id, link_type_name, outward_issue_jira_id, inward_issue_jira_id)
SELECT sqlc.arg(site_id), sqlc.arg(jira_id), sqlc.arg(link_type_name),
       sqlc.arg(outward_issue_jira_id), sqlc.arg(inward_issue_jira_id)
WHERE EXISTS (SELECT 1 FROM jira_issues i
              WHERE i.site_id = sqlc.arg(site_id) AND i.jira_id = sqlc.arg(issue_jira_id)
                AND i.jira_updated_at = sqlc.arg(jira_updated_at))
ON CONFLICT (site_id, jira_id) DO UPDATE SET
    link_type_name        = EXCLUDED.link_type_name,
    outward_issue_jira_id = EXCLUDED.outward_issue_jira_id,
    inward_issue_jira_id  = EXCLUDED.inward_issue_jira_id,
    last_mined_at         = now();

-- name: DeleteStaleLinks :batchexec
-- Removes the issue's links that its snapshot no longer lists, unless a newer
-- snapshot of the issue is already stored.
DELETE FROM jira_issue_links l
WHERE l.site_id = sqlc.arg(site_id)
  AND (l.outward_issue_jira_id = sqlc.arg(issue_jira_id) OR l.inward_issue_jira_id = sqlc.arg(issue_jira_id))
  AND NOT (l.jira_id = ANY (sqlc.arg(keep)::text[]))
  AND EXISTS (SELECT 1 FROM jira_issues i
              WHERE i.site_id = l.site_id AND i.jira_id = sqlc.arg(issue_jira_id)
                AND i.jira_updated_at = sqlc.arg(jira_updated_at));

-- name: InsertIssueSprint :batchexec
-- Guarded by the issue's snapshot, like UpsertLink.
INSERT INTO jira_issue_sprints (site_id, issue_jira_id, sprint_jira_id)
SELECT sqlc.arg(site_id), sqlc.arg(issue_jira_id), sqlc.arg(sprint_jira_id)
WHERE EXISTS (SELECT 1 FROM jira_issues i
              WHERE i.site_id = sqlc.arg(site_id) AND i.jira_id = sqlc.arg(issue_jira_id)
                AND i.jira_updated_at = sqlc.arg(jira_updated_at))
ON CONFLICT DO NOTHING;

-- name: DeleteStaleIssueSprints :batchexec
-- Like DeleteStaleLinks, for the sprints the issue is in.
DELETE FROM jira_issue_sprints s
WHERE s.site_id = sqlc.arg(site_id) AND s.issue_jira_id = sqlc.arg(issue_jira_id)
  AND NOT (s.sprint_jira_id = ANY (sqlc.arg(keep)::text[]))
  AND EXISTS (SELECT 1 FROM jira_issues i
              WHERE i.site_id = s.site_id AND i.jira_id = s.issue_jira_id
                AND i.jira_updated_at = sqlc.arg(jira_updated_at));

-- name: InsertChange :batchexec
INSERT INTO jira_issue_changes (site_id, jira_id, issue_jira_id, author_account_id, jira_created_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT DO NOTHING;

-- name: InsertChangeItem :batchexec
INSERT INTO jira_issue_change_items (
    site_id, change_jira_id, position, field_name, field_id, field_type, from_value, to_value, from_display, to_display
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT DO NOTHING;

-- name: ReplaceIssueCommits :exec
-- Stores the complete set of the issue's development-panel commits.
WITH wanted AS (
    SELECT unnest(sqlc.arg(shas)::text[]) AS sha, unnest(sqlc.arg(repository_urls)::text[]) AS repository_url
), gone AS (
    DELETE FROM jira_issue_commits c
    WHERE c.site_id = sqlc.arg(site_id)::bigint AND c.issue_jira_id = sqlc.arg(issue_jira_id)::text
      AND NOT EXISTS (SELECT 1 FROM wanted w WHERE w.sha = c.sha AND w.repository_url = c.repository_url)
)
INSERT INTO jira_issue_commits (site_id, issue_jira_id, sha, repository_url)
SELECT sqlc.arg(site_id)::bigint, sqlc.arg(issue_jira_id)::text, w.sha, w.repository_url
FROM wanted w
ON CONFLICT DO NOTHING;

-- name: DeleteIssueCommits :batchexec
-- Clears the commits of an issue whose snapshot says it has none, unless a
-- newer snapshot of the issue is already stored.
DELETE FROM jira_issue_commits c
WHERE c.site_id = sqlc.arg(site_id) AND c.issue_jira_id = sqlc.arg(issue_jira_id)
  AND EXISTS (SELECT 1 FROM jira_issues i
              WHERE i.site_id = c.site_id AND i.jira_id = c.issue_jira_id
                AND i.jira_updated_at = sqlc.arg(jira_updated_at));

-- name: ListDashboardEntities :many
-- Projects with their site, optionally one of them.
SELECT p.site_id, p.jira_id, p.key, p.name, s.base_url
FROM jira_projects p JOIN jira_sites s ON s.id = p.site_id
WHERE (sqlc.narg(site_id)::bigint IS NULL OR (p.site_id = sqlc.narg(site_id) AND p.jira_id = sqlc.narg(jira_id)::text))
ORDER BY s.base_url, p.key;

-- name: DashboardCounts :one
-- Issues created in the window, and the comments on them created in it.
SELECT
    count(*) AS issue_count,
    count(*) FILTER (WHERE i.status_category IS DISTINCT FROM 'done') AS open_issue_count,
    count(*) FILTER (WHERE i.jira_resolved_at IS NOT NULL) AS resolved_issue_count,
    count(DISTINCT i.reporter_account_id) AS reporter_count,
    coalesce(sum(i.time_spent_seconds), 0)::bigint AS time_spent_seconds,
    (SELECT count(*) FROM jira_issue_comments c
     JOIN jira_issues ci ON ci.site_id = c.site_id AND ci.jira_id = c.issue_jira_id
     WHERE (sqlc.narg(site_id)::bigint IS NULL
            OR (ci.site_id = sqlc.narg(site_id) AND ci.project_jira_id = sqlc.narg(project_jira_id)::text))
       AND (sqlc.narg(since)::timestamptz IS NULL OR c.jira_created_at >= sqlc.narg(since))
       AND (sqlc.narg(until)::timestamptz IS NULL OR c.jira_created_at < sqlc.narg(until))) AS comment_count
FROM jira_issues i
WHERE (sqlc.narg(site_id)::bigint IS NULL
       OR (i.site_id = sqlc.narg(site_id) AND i.project_jira_id = sqlc.narg(project_jira_id)::text))
  AND (sqlc.narg(since)::timestamptz IS NULL OR i.jira_created_at >= sqlc.narg(since))
  AND (sqlc.narg(until)::timestamptz IS NULL OR i.jira_created_at < sqlc.narg(until));

-- name: DashboardDateRange :one
SELECT least(min(jira_created_at), NULL) AS first_at, greatest(max(jira_created_at), NULL) AS last_at
FROM jira_issues
WHERE sqlc.narg(site_id)::bigint IS NULL
   OR (site_id = sqlc.narg(site_id) AND project_jira_id = sqlc.narg(project_jira_id)::text);

-- name: DashboardLastMinedAt :one
SELECT greatest(
    (SELECT max(last_mined_at) FROM jira_projects
     WHERE sqlc.narg(site_id)::bigint IS NULL
        OR (site_id = sqlc.narg(site_id) AND jira_id = sqlc.narg(project_jira_id)::text)),
    (SELECT max(last_mined_at) FROM jira_issues
     WHERE sqlc.narg(site_id)::bigint IS NULL
        OR (site_id = sqlc.narg(site_id) AND project_jira_id = sqlc.narg(project_jira_id)::text))
) AS last_mined_at;

-- name: DashboardActivity :many
-- Events per interval up to until, one series per event. Everything before since
-- falls in one bucket just before since's (platform.BuildGraphs): it
-- starts the cumulative graphs, and stays out of the per-interval ones even
-- when since is mid-interval.
SELECT 'issues_created'::text AS series,
       CASE WHEN jira_created_at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, jira_created_at, 'UTC') END::timestamptz AS bucket,
       count(*) AS value
FROM jira_issues
WHERE (sqlc.narg(site_id)::bigint IS NULL
       OR (site_id = sqlc.narg(site_id) AND project_jira_id = sqlc.narg(project_jira_id)::text))
  AND (sqlc.narg(until)::timestamptz IS NULL OR jira_created_at < sqlc.narg(until))
GROUP BY 2
UNION ALL
SELECT 'issues_resolved', CASE WHEN jira_resolved_at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, jira_resolved_at, 'UTC') END::timestamptz, count(*)
FROM jira_issues
WHERE jira_resolved_at IS NOT NULL
  AND (sqlc.narg(site_id)::bigint IS NULL
       OR (site_id = sqlc.narg(site_id) AND project_jira_id = sqlc.narg(project_jira_id)::text))
  AND (sqlc.narg(until)::timestamptz IS NULL OR jira_resolved_at < sqlc.narg(until))
GROUP BY 2
UNION ALL
SELECT 'comments', CASE WHEN c.jira_created_at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, c.jira_created_at, 'UTC') END::timestamptz, count(*)
FROM jira_issue_comments c
JOIN jira_issues i ON i.site_id = c.site_id AND i.jira_id = c.issue_jira_id
WHERE (sqlc.narg(site_id)::bigint IS NULL
       OR (i.site_id = sqlc.narg(site_id) AND i.project_jira_id = sqlc.narg(project_jira_id)::text))
  AND (sqlc.narg(until)::timestamptz IS NULL OR c.jira_created_at < sqlc.narg(until))
GROUP BY 2;

-- name: GetProject :one
SELECT p.site_id, s.base_url, p.jira_id, p.key, p.name, p.first_mined_at, p.last_mined_at
FROM jira_projects p JOIN jira_sites s ON s.id = p.site_id
WHERE p.site_id = sqlc.arg(site_id) AND p.jira_id = sqlc.arg(jira_id);

-- name: GetSiteURL :one
SELECT base_url FROM jira_sites WHERE id = $1;

-- name: ProjectDataCounts :one
-- What was mined for a project, part by part. Rows nested in issues belong
-- to the project of their issue. A link or sprint is shared when an issue of
-- another project also has it.
WITH issues AS (
    SELECT jira_id, last_mined_at FROM jira_issues
    WHERE site_id = sqlc.arg(site_id) AND project_jira_id = sqlc.arg(project_jira_id)::text
), links AS (
    SELECT l.jira_id, l.last_mined_at,
           EXISTS (SELECT 1 FROM jira_issues o
                   WHERE o.site_id = l.site_id AND o.jira_id IN (l.outward_issue_jira_id, l.inward_issue_jira_id)
                     AND o.project_jira_id <> sqlc.arg(project_jira_id)::text) AS shared
    FROM jira_issue_links l
    WHERE l.site_id = sqlc.arg(site_id)
      AND (l.outward_issue_jira_id IN (SELECT jira_id FROM issues) OR l.inward_issue_jira_id IN (SELECT jira_id FROM issues))
), sprints AS (
    SELECT s.sprint_jira_id, max(s.first_mined_at) AS last_mined_at,
           EXISTS (SELECT 1 FROM jira_issue_sprints o
                   JOIN jira_issues oi ON oi.site_id = o.site_id AND oi.jira_id = o.issue_jira_id
                   WHERE o.site_id = sqlc.arg(site_id) AND o.sprint_jira_id = s.sprint_jira_id
                     AND oi.project_jira_id <> sqlc.arg(project_jira_id)::text) AS shared
    FROM jira_issue_sprints s
    WHERE s.site_id = sqlc.arg(site_id) AND s.issue_jira_id IN (SELECT jira_id FROM issues)
    GROUP BY s.sprint_jira_id
)
SELECT
    (SELECT count(*) FROM issues) AS issue_count,
    (SELECT max(last_mined_at) FROM issues) AS issue_last_mined_at,
    (SELECT count(*) FROM jira_issue_comments c
     WHERE c.site_id = sqlc.arg(site_id) AND c.issue_jira_id IN (SELECT jira_id FROM issues)) AS comment_count,
    (SELECT max(c.last_mined_at) FROM jira_issue_comments c
     WHERE c.site_id = sqlc.arg(site_id) AND c.issue_jira_id IN (SELECT jira_id FROM issues)) AS comment_last_mined_at,
    (SELECT count(*) FROM jira_issue_changes c
     WHERE c.site_id = sqlc.arg(site_id) AND c.issue_jira_id IN (SELECT jira_id FROM issues)) AS change_count,
    (SELECT max(c.first_mined_at) FROM jira_issue_changes c
     WHERE c.site_id = sqlc.arg(site_id) AND c.issue_jira_id IN (SELECT jira_id FROM issues)) AS change_last_mined_at,
    (SELECT count(*) FROM jira_worklogs w
     WHERE w.site_id = sqlc.arg(site_id) AND w.issue_jira_id IN (SELECT jira_id FROM issues)) AS worklog_count,
    (SELECT max(w.last_mined_at) FROM jira_worklogs w
     WHERE w.site_id = sqlc.arg(site_id) AND w.issue_jira_id IN (SELECT jira_id FROM issues)) AS worklog_last_mined_at,
    (SELECT count(*) FROM links) AS link_count,
    (SELECT count(*) FROM links WHERE shared) AS link_shared_count,
    (SELECT max(last_mined_at) FROM links) AS link_last_mined_at,
    (SELECT count(*) FROM sprints) AS sprint_count,
    (SELECT count(*) FROM sprints WHERE shared) AS sprint_shared_count,
    (SELECT max(last_mined_at) FROM sprints) AS sprint_last_mined_at,
    (SELECT count(*) FROM jira_issue_commits c
     WHERE c.site_id = sqlc.arg(site_id) AND c.issue_jira_id IN (SELECT jira_id FROM issues)) AS commit_count,
    (SELECT max(c.first_mined_at) FROM jira_issue_commits c
     WHERE c.site_id = sqlc.arg(site_id) AND c.issue_jira_id IN (SELECT jira_id FROM issues)) AS commit_last_mined_at;

-- name: DeleteProjectComments :exec
DELETE FROM jira_issue_comments c USING jira_issues i
WHERE c.site_id = sqlc.arg(site_id) AND i.site_id = c.site_id AND i.jira_id = c.issue_jira_id
  AND i.project_jira_id = sqlc.arg(project_jira_id)::text;

-- name: DeleteProjectChangeItems :exec
DELETE FROM jira_issue_change_items ci USING jira_issue_changes c, jira_issues i
WHERE ci.site_id = sqlc.arg(site_id) AND c.site_id = ci.site_id AND c.jira_id = ci.change_jira_id
  AND i.site_id = c.site_id AND i.jira_id = c.issue_jira_id AND i.project_jira_id = sqlc.arg(project_jira_id)::text;

-- name: DeleteProjectChanges :exec
DELETE FROM jira_issue_changes c USING jira_issues i
WHERE c.site_id = sqlc.arg(site_id) AND i.site_id = c.site_id AND i.jira_id = c.issue_jira_id
  AND i.project_jira_id = sqlc.arg(project_jira_id)::text;

-- name: DeleteProjectWorklogs :exec
DELETE FROM jira_worklogs w USING jira_issues i
WHERE w.site_id = sqlc.arg(site_id) AND i.site_id = w.site_id AND i.jira_id = w.issue_jira_id
  AND i.project_jira_id = sqlc.arg(project_jira_id)::text;

-- name: DeleteProjectLinks :exec
-- Links of the project's issues, except those an issue of another project
-- also has, which are kept for it.
DELETE FROM jira_issue_links l
WHERE l.site_id = sqlc.arg(site_id)
  AND EXISTS (SELECT 1 FROM jira_issues i
              WHERE i.site_id = l.site_id AND i.jira_id IN (l.outward_issue_jira_id, l.inward_issue_jira_id)
                AND i.project_jira_id = sqlc.arg(project_jira_id)::text)
  AND NOT EXISTS (SELECT 1 FROM jira_issues o
                  WHERE o.site_id = l.site_id AND o.jira_id IN (l.outward_issue_jira_id, l.inward_issue_jira_id)
                    AND o.project_jira_id <> sqlc.arg(project_jira_id)::text);

-- name: DeleteProjectIssueSprints :many
-- The project's issues' sprint memberships; returns the sprints they were
-- in, for DeleteUnusedSprints.
DELETE FROM jira_issue_sprints s USING jira_issues i
WHERE s.site_id = sqlc.arg(site_id) AND i.site_id = s.site_id AND i.jira_id = s.issue_jira_id
  AND i.project_jira_id = sqlc.arg(project_jira_id)::text
RETURNING s.sprint_jira_id;

-- name: DeleteUnusedSprints :exec
-- Of the given sprints, those no issue is in any more. Run as a separate
-- statement after DeleteProjectIssueSprints, so it sees that deletion.
DELETE FROM jira_sprints sp
WHERE sp.site_id = sqlc.arg(site_id) AND sp.jira_id = ANY (sqlc.arg(sprint_jira_ids)::text[])
  AND NOT EXISTS (SELECT 1 FROM jira_issue_sprints o WHERE o.site_id = sp.site_id AND o.sprint_jira_id = sp.jira_id);

-- name: DeleteProjectCommits :exec
DELETE FROM jira_issue_commits c USING jira_issues i
WHERE c.site_id = sqlc.arg(site_id) AND i.site_id = c.site_id AND i.jira_id = c.issue_jira_id
  AND i.project_jira_id = sqlc.arg(project_jira_id)::text;

-- name: DeleteProjectIssues :exec
DELETE FROM jira_issues WHERE site_id = sqlc.arg(site_id) AND project_jira_id = sqlc.arg(project_jira_id)::text;

-- name: DeleteProject :exec
DELETE FROM jira_projects WHERE site_id = sqlc.arg(site_id) AND jira_id = sqlc.arg(jira_id);

-- name: DeleteSite :exec
-- Every Jira table cascades from its site.
DELETE FROM jira_sites WHERE id = $1;

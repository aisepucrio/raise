-- name: UpsertTag :exec
-- Tags have no update timestamp: the latest snapshot wins.
INSERT INTO stackoverflow_tags (
    name, question_count, has_synonyms, is_moderator_only, is_required, synonym_names, stackoverflow_last_activity_at
) VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (name) DO UPDATE SET
    question_count                 = EXCLUDED.question_count,
    has_synonyms                   = EXCLUDED.has_synonyms,
    is_moderator_only              = EXCLUDED.is_moderator_only,
    is_required                    = EXCLUDED.is_required,
    synonym_names                  = EXCLUDED.synonym_names,
    stackoverflow_last_activity_at = EXCLUDED.stackoverflow_last_activity_at,
    last_mined_at                  = now();

-- name: UpsertUserCard :batchexec
-- A user card embedded in a post refreshes the fields it carries and never
-- clears the ones only a full profile has. It replaces raw_payload only
-- until the profile is fetched.
INSERT INTO stackoverflow_users (
    stackoverflow_id, network_account_id, display_name, user_type, profile_url, reputation, accept_rate, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (stackoverflow_id) DO UPDATE SET
    network_account_id = coalesce(EXCLUDED.network_account_id, stackoverflow_users.network_account_id),
    display_name       = coalesce(EXCLUDED.display_name, stackoverflow_users.display_name),
    user_type          = EXCLUDED.user_type,
    profile_url        = coalesce(EXCLUDED.profile_url, stackoverflow_users.profile_url),
    reputation         = coalesce(EXCLUDED.reputation, stackoverflow_users.reputation),
    accept_rate        = EXCLUDED.accept_rate,
    raw_payload        = CASE WHEN stackoverflow_users.stackoverflow_created_at IS NULL
                              THEN EXCLUDED.raw_payload ELSE stackoverflow_users.raw_payload END,
    last_mined_at      = now();

-- name: UpdateUserProfile :batchexec
-- A full profile: the latest snapshot wins. It only updates: profiles are
-- fetched for users already stored from a card, and a user deleted since
-- (with the last post that referred to it, handlers.go) stays deleted.
UPDATE stackoverflow_users SET
    network_account_id             = $2,
    display_name                   = $3,
    user_type                      = $4,
    location                       = $5,
    website_url                    = $6,
    profile_url                    = $7,
    about_me                       = $8,
    reputation                     = $9,
    accept_rate                    = $10,
    question_count                 = $11,
    answer_count                   = $12,
    view_count                     = $13,
    up_vote_count                  = $14,
    down_vote_count                = $15,
    gold_badge_count               = $16,
    silver_badge_count             = $17,
    bronze_badge_count             = $18,
    is_employee                    = $19,
    stackoverflow_created_at       = $20,
    stackoverflow_last_accessed_at = $21,
    stackoverflow_last_modified_at = $22,
    profile_checked_at             = now(),
    raw_payload                    = $23,
    last_mined_at                  = now()
WHERE stackoverflow_id = $1;

-- name: UsersWithoutProfile :many
-- Of ids, the users whose full profile hasn't been fetched and wasn't
-- recently checked (negative cache for deleted users).
SELECT stackoverflow_id FROM stackoverflow_users
WHERE stackoverflow_id = ANY(@ids::bigint[])
  AND stackoverflow_created_at IS NULL
  AND (profile_checked_at IS NULL OR profile_checked_at <= now() - interval '7 days')
ORDER BY stackoverflow_id;

-- name: EnqueuePendingUsers :execrows
-- Records unseen user IDs without a profile into the per-collection
-- deduplicated pending queue in ID order (avoiding lock-order deadlocks),
-- skipping users recently checked (7-day negative cache).
INSERT INTO stackoverflow_pending_users (collection_id, stackoverflow_id)
SELECT sqlc.arg(collection_id)::bigint, u.stackoverflow_id
FROM stackoverflow_users u
WHERE u.stackoverflow_id = ANY(@ids::bigint[])
  AND u.stackoverflow_created_at IS NULL
  AND (u.profile_checked_at IS NULL OR u.profile_checked_at <= now() - interval '7 days')
ORDER BY u.stackoverflow_id
ON CONFLICT (collection_id, stackoverflow_id) DO NOTHING;

-- name: CountPendingUsers :one
SELECT count(*) FROM stackoverflow_pending_users
WHERE collection_id = sqlc.arg(collection_id);

-- name: ClaimPendingUsers :many
-- Atomically claims up to batch_limit pending user IDs for a collection's
-- FetchUsers job.
DELETE FROM stackoverflow_pending_users p
WHERE p.collection_id = sqlc.arg(collection_id)
  AND p.stackoverflow_id IN (
      SELECT s.stackoverflow_id FROM stackoverflow_pending_users s
      WHERE s.collection_id = sqlc.arg(collection_id)
      ORDER BY s.enqueued_at, s.stackoverflow_id
      FOR UPDATE SKIP LOCKED
      LIMIT sqlc.arg(batch_limit)::integer
  )
RETURNING p.stackoverflow_id;

-- name: PruneOldPendingUsers :exec
-- Cleans up stale pending rows left behind by canceled collections.
DELETE FROM stackoverflow_pending_users
WHERE enqueued_at < now() - interval '24 hours';

-- name: MarkUsersProfileChecked :exec
-- Records that a profile lookup was attempted (negative cache for deleted users).
UPDATE stackoverflow_users
SET profile_checked_at = now()
WHERE stackoverflow_id = ANY(@ids::bigint[]);

-- name: UpsertQuestion :batchone
-- last_mined_at is when the snapshot was requested. A snapshot replaces the
-- stored one unless it is older: by last activity, then, at equal activity
-- (comments, votes, deleted or accepted answers don't change it), by when
-- it was requested. It returns the ID only when the snapshot was stored, and
-- only then are its answers and comments written (store.go), so a late job
-- can't bring back what a newer snapshot removed.
INSERT INTO stackoverflow_questions (
    stackoverflow_id, owner_stackoverflow_id, title, body_html, body_markdown, link, tag_names, score,
    up_vote_count, down_vote_count, view_count, favorite_count, answer_count, comment_count, is_answered,
    accepted_answer_stackoverflow_id, closed_reason, content_license, stackoverflow_created_at,
    stackoverflow_last_activity_at, stackoverflow_last_edited_at, stackoverflow_closed_at, raw_payload,
    last_mined_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23,
          $24)
ON CONFLICT (stackoverflow_id) DO UPDATE SET
    owner_stackoverflow_id           = EXCLUDED.owner_stackoverflow_id,
    title                            = EXCLUDED.title,
    body_html                        = EXCLUDED.body_html,
    body_markdown                    = EXCLUDED.body_markdown,
    link                             = EXCLUDED.link,
    tag_names                        = EXCLUDED.tag_names,
    score                            = EXCLUDED.score,
    up_vote_count                    = EXCLUDED.up_vote_count,
    down_vote_count                  = EXCLUDED.down_vote_count,
    view_count                       = EXCLUDED.view_count,
    favorite_count                   = EXCLUDED.favorite_count,
    answer_count                     = EXCLUDED.answer_count,
    comment_count                    = EXCLUDED.comment_count,
    is_answered                      = EXCLUDED.is_answered,
    accepted_answer_stackoverflow_id = EXCLUDED.accepted_answer_stackoverflow_id,
    closed_reason                    = EXCLUDED.closed_reason,
    content_license                  = EXCLUDED.content_license,
    stackoverflow_created_at         = EXCLUDED.stackoverflow_created_at,
    stackoverflow_last_activity_at   = EXCLUDED.stackoverflow_last_activity_at,
    stackoverflow_last_edited_at     = EXCLUDED.stackoverflow_last_edited_at,
    stackoverflow_closed_at          = EXCLUDED.stackoverflow_closed_at,
    raw_payload                      = EXCLUDED.raw_payload,
    last_mined_at                    = EXCLUDED.last_mined_at
WHERE (stackoverflow_questions.stackoverflow_last_activity_at, stackoverflow_questions.last_mined_at)
   <= (EXCLUDED.stackoverflow_last_activity_at, EXCLUDED.last_mined_at)
RETURNING stackoverflow_id;

-- name: UpsertAnswer :batchexec
-- Written only with a question snapshot that was stored (UpsertQuestion),
-- which is then the newest, so it overwrites.
INSERT INTO stackoverflow_answers (
    stackoverflow_id, question_stackoverflow_id, owner_stackoverflow_id, body_html, body_markdown, link, score,
    up_vote_count, down_vote_count, comment_count, is_accepted, content_license, stackoverflow_created_at,
    stackoverflow_last_activity_at, stackoverflow_last_edited_at, raw_payload, last_mined_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
ON CONFLICT (stackoverflow_id) DO UPDATE SET
    question_stackoverflow_id      = EXCLUDED.question_stackoverflow_id,
    owner_stackoverflow_id         = EXCLUDED.owner_stackoverflow_id,
    body_html                      = EXCLUDED.body_html,
    body_markdown                  = EXCLUDED.body_markdown,
    link                           = EXCLUDED.link,
    score                          = EXCLUDED.score,
    up_vote_count                  = EXCLUDED.up_vote_count,
    down_vote_count                = EXCLUDED.down_vote_count,
    comment_count                  = EXCLUDED.comment_count,
    is_accepted                    = EXCLUDED.is_accepted,
    content_license                = EXCLUDED.content_license,
    stackoverflow_created_at       = EXCLUDED.stackoverflow_created_at,
    stackoverflow_last_activity_at = EXCLUDED.stackoverflow_last_activity_at,
    stackoverflow_last_edited_at   = EXCLUDED.stackoverflow_last_edited_at,
    raw_payload                    = EXCLUDED.raw_payload,
    last_mined_at                  = EXCLUDED.last_mined_at;

-- name: UpsertComment :batchexec
-- Written only with a question snapshot that was stored, like answers.
INSERT INTO stackoverflow_comments (
    stackoverflow_id, question_stackoverflow_id, post_type, post_stackoverflow_id, owner_stackoverflow_id,
    reply_to_stackoverflow_id, body_html, body_markdown, score, is_edited, content_license,
    stackoverflow_created_at, raw_payload, last_mined_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
ON CONFLICT (stackoverflow_id) DO UPDATE SET
    question_stackoverflow_id = EXCLUDED.question_stackoverflow_id,
    post_type                 = EXCLUDED.post_type,
    post_stackoverflow_id     = EXCLUDED.post_stackoverflow_id,
    owner_stackoverflow_id    = EXCLUDED.owner_stackoverflow_id,
    reply_to_stackoverflow_id = EXCLUDED.reply_to_stackoverflow_id,
    body_html                 = EXCLUDED.body_html,
    body_markdown             = EXCLUDED.body_markdown,
    score                     = EXCLUDED.score,
    is_edited                 = EXCLUDED.is_edited,
    content_license           = EXCLUDED.content_license,
    stackoverflow_created_at  = EXCLUDED.stackoverflow_created_at,
    raw_payload               = EXCLUDED.raw_payload,
    last_mined_at             = EXCLUDED.last_mined_at;

-- name: DeleteStaleAnswers :batchexec
-- A question's response lists all its answers, so answers it no longer
-- lists were deleted. Run only with a question snapshot that was stored.
DELETE FROM stackoverflow_answers
WHERE question_stackoverflow_id = @question_id AND stackoverflow_id <> ALL(@keep_ids::bigint[]);

-- name: DeleteStaleComments :batchexec
-- The same for the comments under a question and its answers.
DELETE FROM stackoverflow_comments
WHERE question_stackoverflow_id = @question_id AND stackoverflow_id <> ALL(@keep_ids::bigint[]);

-- Dashboard (dashboard.go). The entity is a tag: its questions are those
-- whose tag_names contain it, and answers and comments are their
-- question's. The window applies to each row's own stackoverflow_created_at.

-- name: ListDashboardEntities :many
-- Collected tags, optionally one of them.
SELECT name FROM stackoverflow_tags
WHERE sqlc.narg(name)::text IS NULL OR name = sqlc.narg(name)
ORDER BY name;

-- name: DashboardCounts :one
-- Questions created in the window, and the answers and comments under the
-- tag's questions created in it. Participants are the distinct users who
-- asked, answered or commented in the window.
WITH questions AS (
    SELECT stackoverflow_id, owner_stackoverflow_id, is_answered, stackoverflow_created_at
    FROM stackoverflow_questions
    WHERE sqlc.narg(tag)::text IS NULL OR tag_names @> ARRAY[sqlc.narg(tag)::text]
), windowed_questions AS (
    SELECT * FROM questions
    WHERE (sqlc.narg(since)::timestamptz IS NULL OR stackoverflow_created_at >= sqlc.narg(since))
      AND (sqlc.narg(until)::timestamptz IS NULL OR stackoverflow_created_at < sqlc.narg(until))
), answers AS (
    SELECT owner_stackoverflow_id, is_accepted FROM stackoverflow_answers
    WHERE (sqlc.narg(tag)::text IS NULL OR question_stackoverflow_id IN (SELECT stackoverflow_id FROM questions))
      AND (sqlc.narg(since)::timestamptz IS NULL OR stackoverflow_created_at >= sqlc.narg(since))
      AND (sqlc.narg(until)::timestamptz IS NULL OR stackoverflow_created_at < sqlc.narg(until))
), comments AS (
    SELECT owner_stackoverflow_id FROM stackoverflow_comments
    WHERE (sqlc.narg(tag)::text IS NULL OR question_stackoverflow_id IN (SELECT stackoverflow_id FROM questions))
      AND (sqlc.narg(since)::timestamptz IS NULL OR stackoverflow_created_at >= sqlc.narg(since))
      AND (sqlc.narg(until)::timestamptz IS NULL OR stackoverflow_created_at < sqlc.narg(until))
)
SELECT
    (SELECT count(*) FROM windowed_questions) AS question_count,
    (SELECT count(*) FROM windowed_questions WHERE is_answered) AS answered_question_count,
    (SELECT count(*) FROM answers) AS answer_count,
    (SELECT count(*) FROM answers WHERE is_accepted) AS accepted_answer_count,
    (SELECT count(*) FROM comments) AS comment_count,
    (SELECT count(*) FROM (
        SELECT owner_stackoverflow_id FROM windowed_questions
        UNION SELECT owner_stackoverflow_id FROM answers
        UNION SELECT owner_stackoverflow_id FROM comments
    ) u WHERE owner_stackoverflow_id IS NOT NULL) AS participant_count;

-- name: DashboardDateRange :one
SELECT least(min(stackoverflow_created_at), NULL) AS first_at, greatest(max(stackoverflow_created_at), NULL) AS last_at
FROM stackoverflow_questions
WHERE sqlc.narg(tag)::text IS NULL OR tag_names @> ARRAY[sqlc.narg(tag)::text];

-- name: DashboardLastMinedAt :one
SELECT greatest(
    (SELECT max(last_mined_at) FROM stackoverflow_tags
     WHERE sqlc.narg(tag)::text IS NULL OR name = sqlc.narg(tag)),
    (SELECT max(last_mined_at) FROM stackoverflow_questions
     WHERE sqlc.narg(tag)::text IS NULL OR tag_names @> ARRAY[sqlc.narg(tag)::text])
) AS last_mined_at;

-- name: DashboardActivity :many
-- Posts per interval up to until, one series per kind. Everything before since
-- falls in one bucket just before since's (platform.BuildGraphs): it
-- starts the cumulative graphs, and stays out of the per-interval ones even
-- when since is mid-interval.
WITH questions AS (
    SELECT stackoverflow_id, stackoverflow_created_at FROM stackoverflow_questions
    WHERE sqlc.narg(tag)::text IS NULL OR tag_names @> ARRAY[sqlc.narg(tag)::text]
)
SELECT 'questions'::text AS series,
       CASE WHEN stackoverflow_created_at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, stackoverflow_created_at, 'UTC') END::timestamptz AS bucket,
       count(*) AS value
FROM questions
WHERE sqlc.narg(until)::timestamptz IS NULL OR stackoverflow_created_at < sqlc.narg(until)
GROUP BY 2
UNION ALL
SELECT 'answers', CASE WHEN stackoverflow_created_at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, stackoverflow_created_at, 'UTC') END::timestamptz, count(*)
FROM stackoverflow_answers
WHERE (sqlc.narg(tag)::text IS NULL OR question_stackoverflow_id IN (SELECT stackoverflow_id FROM questions))
  AND (sqlc.narg(until)::timestamptz IS NULL OR stackoverflow_created_at < sqlc.narg(until))
GROUP BY 2
UNION ALL
SELECT 'comments', CASE WHEN stackoverflow_created_at < sqlc.narg(since)::timestamptz
            THEN date_trunc(sqlc.arg(interval)::text, sqlc.narg(since)::timestamptz, 'UTC') - interval '1 microsecond'
            ELSE date_trunc(sqlc.arg(interval)::text, stackoverflow_created_at, 'UTC') END::timestamptz, count(*)
FROM stackoverflow_comments
WHERE (sqlc.narg(tag)::text IS NULL OR question_stackoverflow_id IN (SELECT stackoverflow_id FROM questions))
  AND (sqlc.narg(until)::timestamptz IS NULL OR stackoverflow_created_at < sqlc.narg(until))
GROUP BY 2;

-- Removing data (handlers.go). A tag's questions are shared when they also
-- carry another collected tag (a row of stackoverflow_tags): removing the
-- tag's data keeps them, with everything under them, for that tag.

-- name: GetTag :one
SELECT name, question_count, first_mined_at, last_mined_at FROM stackoverflow_tags WHERE name = $1;

-- name: TagDataCounts :one
-- What was mined for a tag, part by part, with how much of it is shared.
WITH others AS (
    SELECT coalesce(array_agg(name), '{}')::text[] AS names FROM stackoverflow_tags WHERE name <> sqlc.arg(tag)::text
), questions AS (
    SELECT q.stackoverflow_id, q.last_mined_at, q.tag_names && (SELECT names FROM others) AS shared
    FROM stackoverflow_questions q
    WHERE q.tag_names @> ARRAY[sqlc.arg(tag)::text]
), answers AS (
    SELECT a.last_mined_at, q.shared FROM stackoverflow_answers a
    JOIN questions q ON q.stackoverflow_id = a.question_stackoverflow_id
), comments AS (
    SELECT c.last_mined_at, q.shared FROM stackoverflow_comments c
    JOIN questions q ON q.stackoverflow_id = c.question_stackoverflow_id
)
SELECT
    (SELECT count(*) FROM questions) AS question_count,
    (SELECT count(*) FROM questions WHERE shared) AS question_shared_count,
    (SELECT max(last_mined_at) FROM questions) AS question_last_mined_at,
    (SELECT count(*) FROM answers) AS answer_count,
    (SELECT count(*) FROM answers WHERE shared) AS answer_shared_count,
    (SELECT max(last_mined_at) FROM answers) AS answer_last_mined_at,
    (SELECT count(*) FROM comments) AS comment_count,
    (SELECT count(*) FROM comments WHERE shared) AS comment_shared_count,
    (SELECT max(last_mined_at) FROM comments) AS comment_last_mined_at;

-- Removing runs these in one transaction, each a statement of its own: in
-- READ COMMITTED every statement sees what committed before it started.

-- name: LockUnsharedTagQuestions :many
-- Locks the tag's questions that no other collected tag has, in ID order.
-- A question a collection of another tag has meanwhile rewritten with
-- that tag is rechecked once its writer commits, and skipped.
SELECT stackoverflow_id FROM stackoverflow_questions
WHERE tag_names @> ARRAY[sqlc.arg(tag)::text]
  AND NOT tag_names && (SELECT coalesce(array_agg(name), '{}')::text[] FROM stackoverflow_tags
                        WHERE name <> sqlc.arg(tag)::text)
ORDER BY stackoverflow_id
FOR UPDATE;

-- name: UnsharedQuestionIDs :many
-- Of the locked questions, those still unshared. The recheck is a new
-- statement so it sees tags collected after the lock was requested, which
-- the lock's recheck doesn't (its tag list is from when it started).
SELECT stackoverflow_id FROM stackoverflow_questions
WHERE stackoverflow_id = ANY(@question_ids::bigint[])
  AND tag_names @> ARRAY[sqlc.arg(tag)::text]
  AND NOT tag_names && (SELECT coalesce(array_agg(name), '{}')::text[] FROM stackoverflow_tags
                        WHERE name <> sqlc.arg(tag)::text)
ORDER BY stackoverflow_id;

-- The deletes return the users the deleted rows referred to: the only ones
-- that can have lost their last reference.

-- name: DeleteQuestions :many
DELETE FROM stackoverflow_questions WHERE stackoverflow_id = ANY(@question_ids::bigint[])
RETURNING owner_stackoverflow_id AS user_id;

-- name: DeleteQuestionAnswers :many
-- The answers under the questions, with the comments on them.
WITH answers AS (
    DELETE FROM stackoverflow_answers WHERE question_stackoverflow_id = ANY(@question_ids::bigint[])
    RETURNING owner_stackoverflow_id
), comments AS (
    DELETE FROM stackoverflow_comments
    WHERE question_stackoverflow_id = ANY(@question_ids::bigint[]) AND post_type = 'answer'
    RETURNING owner_stackoverflow_id, reply_to_stackoverflow_id
)
SELECT owner_stackoverflow_id AS user_id FROM answers
UNION SELECT owner_stackoverflow_id FROM comments
UNION SELECT reply_to_stackoverflow_id FROM comments;

-- name: DeleteQuestionComments :many
-- Every comment under the questions, on them or on their answers.
WITH comments AS (
    DELETE FROM stackoverflow_comments WHERE question_stackoverflow_id = ANY(@question_ids::bigint[])
    RETURNING owner_stackoverflow_id, reply_to_stackoverflow_id
)
SELECT owner_stackoverflow_id AS user_id FROM comments
UNION SELECT reply_to_stackoverflow_id FROM comments;

-- name: LockUsers :exec
-- Locks the users in ID order, the order collections write them in. Once
-- locked, a collection that refers to one of them again waits, and
-- recreates it after a deletion commits.
SELECT stackoverflow_id FROM stackoverflow_users
WHERE stackoverflow_id = ANY(@user_ids::bigint[])
ORDER BY stackoverflow_id
FOR UPDATE;

-- name: DeleteUnreferencedUsers :exec
-- Of the locked users, those no remaining post refers to, as question,
-- answer or comment owner or as comment reply target. Run after LockUsers,
-- in a new statement, it sees posts committed while it waited for the
-- locks. Each check is a probe of its own owner index.
DELETE FROM stackoverflow_users u
WHERE u.stackoverflow_id = ANY(@user_ids::bigint[])
  AND NOT EXISTS (SELECT 1 FROM stackoverflow_questions q WHERE q.owner_stackoverflow_id = u.stackoverflow_id)
  AND NOT EXISTS (SELECT 1 FROM stackoverflow_answers a WHERE a.owner_stackoverflow_id = u.stackoverflow_id)
  AND NOT EXISTS (SELECT 1 FROM stackoverflow_comments c WHERE c.owner_stackoverflow_id = u.stackoverflow_id)
  AND NOT EXISTS (SELECT 1 FROM stackoverflow_comments c WHERE c.reply_to_stackoverflow_id = u.stackoverflow_id);

-- name: DeleteTag :exec
DELETE FROM stackoverflow_tags WHERE name = $1;

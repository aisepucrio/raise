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

-- name: UpsertUser :batchexec
-- A full profile: the latest snapshot wins.
INSERT INTO stackoverflow_users (
    stackoverflow_id, network_account_id, display_name, user_type, location, website_url, profile_url, about_me,
    reputation, accept_rate, question_count, answer_count, view_count, up_vote_count, down_vote_count,
    gold_badge_count, silver_badge_count, bronze_badge_count, is_employee, stackoverflow_created_at,
    stackoverflow_last_accessed_at, stackoverflow_last_modified_at, raw_payload
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23)
ON CONFLICT (stackoverflow_id) DO UPDATE SET
    network_account_id             = EXCLUDED.network_account_id,
    display_name                   = EXCLUDED.display_name,
    user_type                      = EXCLUDED.user_type,
    location                       = EXCLUDED.location,
    website_url                    = EXCLUDED.website_url,
    profile_url                    = EXCLUDED.profile_url,
    about_me                       = EXCLUDED.about_me,
    reputation                     = EXCLUDED.reputation,
    accept_rate                    = EXCLUDED.accept_rate,
    question_count                 = EXCLUDED.question_count,
    answer_count                   = EXCLUDED.answer_count,
    view_count                     = EXCLUDED.view_count,
    up_vote_count                  = EXCLUDED.up_vote_count,
    down_vote_count                = EXCLUDED.down_vote_count,
    gold_badge_count               = EXCLUDED.gold_badge_count,
    silver_badge_count             = EXCLUDED.silver_badge_count,
    bronze_badge_count             = EXCLUDED.bronze_badge_count,
    is_employee                    = EXCLUDED.is_employee,
    stackoverflow_created_at       = EXCLUDED.stackoverflow_created_at,
    stackoverflow_last_accessed_at = EXCLUDED.stackoverflow_last_accessed_at,
    stackoverflow_last_modified_at = EXCLUDED.stackoverflow_last_modified_at,
    raw_payload                    = EXCLUDED.raw_payload,
    last_mined_at                  = now();

-- name: UsersWithoutProfile :many
-- Of ids, the users whose full profile hasn't been fetched.
SELECT stackoverflow_id FROM stackoverflow_users
WHERE stackoverflow_id = ANY(@ids::bigint[]) AND stackoverflow_created_at IS NULL
ORDER BY stackoverflow_id;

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

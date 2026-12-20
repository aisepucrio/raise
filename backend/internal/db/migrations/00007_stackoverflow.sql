-- +goose Up
-- Stack Overflow posts and users are keyed by their numeric Stack Exchange
-- IDs. References to other rows (*_stackoverflow_id) are deliberately not
-- foreign keys: the referenced row may not have been mined.
CREATE TABLE stackoverflow_tags (
    name                           text        PRIMARY KEY,
    question_count                 integer     NOT NULL,
    has_synonyms                   boolean     NOT NULL,
    is_moderator_only              boolean     NOT NULL,
    is_required                    boolean     NOT NULL,
    synonym_names                  text[]      NOT NULL,
    stackoverflow_last_activity_at timestamptz,
    first_mined_at                 timestamptz NOT NULL DEFAULT now(),
    last_mined_at                  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE stackoverflow_questions (
    stackoverflow_id                 bigint      PRIMARY KEY,
    owner_stackoverflow_id           bigint,
    title                            text        NOT NULL,
    body_html                        text        NOT NULL,
    body_markdown                    text        NOT NULL,
    link                             text        NOT NULL,
    tag_names                        text[]      NOT NULL,
    score                            integer     NOT NULL,
    up_vote_count                    integer     NOT NULL,
    down_vote_count                  integer     NOT NULL,
    view_count                       integer     NOT NULL,
    favorite_count                   integer     NOT NULL,
    answer_count                     integer     NOT NULL,
    comment_count                    integer     NOT NULL,
    is_answered                      boolean     NOT NULL,
    accepted_answer_stackoverflow_id bigint,
    closed_reason                    text,
    content_license                  text,
    stackoverflow_created_at         timestamptz NOT NULL,
    stackoverflow_last_activity_at   timestamptz NOT NULL,
    stackoverflow_last_edited_at     timestamptz,
    stackoverflow_closed_at          timestamptz,
    raw_payload                      jsonb       NOT NULL, -- the question minus answers and comments
    first_mined_at                   timestamptz NOT NULL DEFAULT now(),
    last_mined_at                    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON stackoverflow_questions USING gin (tag_names);
CREATE INDEX ON stackoverflow_questions (stackoverflow_created_at);
-- The owner and reply-target indexes find whether any post still refers to
-- a user when posts are removed (DeleteUnreferencedUsers).
CREATE INDEX ON stackoverflow_questions (owner_stackoverflow_id);

CREATE TABLE stackoverflow_answers (
    stackoverflow_id               bigint      PRIMARY KEY,
    question_stackoverflow_id      bigint      NOT NULL,
    owner_stackoverflow_id         bigint,
    body_html                      text        NOT NULL,
    body_markdown                  text        NOT NULL,
    link                           text        NOT NULL,
    score                          integer     NOT NULL,
    up_vote_count                  integer     NOT NULL,
    down_vote_count                integer     NOT NULL,
    comment_count                  integer     NOT NULL,
    is_accepted                    boolean     NOT NULL,
    content_license                text,
    stackoverflow_created_at       timestamptz NOT NULL,
    stackoverflow_last_activity_at timestamptz NOT NULL,
    stackoverflow_last_edited_at   timestamptz,
    raw_payload                    jsonb       NOT NULL, -- the answer minus comments
    first_mined_at                 timestamptz NOT NULL DEFAULT now(),
    last_mined_at                  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON stackoverflow_answers (question_stackoverflow_id);
CREATE INDEX ON stackoverflow_answers (owner_stackoverflow_id);

-- Comments on questions and answers. question_stackoverflow_id is the
-- question the comment is under, also for comments on answers.
CREATE TABLE stackoverflow_comments (
    stackoverflow_id          bigint      PRIMARY KEY,
    question_stackoverflow_id bigint      NOT NULL,
    post_type                 text        NOT NULL,
    post_stackoverflow_id     bigint      NOT NULL,
    owner_stackoverflow_id    bigint,
    reply_to_stackoverflow_id bigint,
    body_html                 text        NOT NULL,
    body_markdown             text        NOT NULL,
    score                     integer     NOT NULL,
    is_edited                 boolean     NOT NULL,
    content_license           text,
    stackoverflow_created_at  timestamptz NOT NULL,
    raw_payload               jsonb       NOT NULL,
    first_mined_at            timestamptz NOT NULL DEFAULT now(),
    last_mined_at             timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON stackoverflow_comments (question_stackoverflow_id);
CREATE INDEX ON stackoverflow_comments (post_stackoverflow_id);
CREATE INDEX ON stackoverflow_comments (owner_stackoverflow_id);
CREATE INDEX ON stackoverflow_comments (reply_to_stackoverflow_id);

-- Users come from the user cards embedded in posts, which carry a few
-- fields, and, with users: true, from full profiles. A NULL
-- stackoverflow_created_at marks a user whose profile wasn't fetched.
CREATE TABLE stackoverflow_users (
    stackoverflow_id               bigint      PRIMARY KEY,
    network_account_id             bigint,
    display_name                   text,
    user_type                      text        NOT NULL,
    location                       text,
    website_url                    text,
    profile_url                    text,
    about_me                       text,
    reputation                     integer,
    accept_rate                    integer,
    question_count                 integer,
    answer_count                   integer,
    view_count                     integer,
    up_vote_count                  integer,
    down_vote_count                integer,
    gold_badge_count               integer,
    silver_badge_count             integer,
    bronze_badge_count             integer,
    is_employee                    boolean,
    stackoverflow_created_at       timestamptz,
    stackoverflow_last_accessed_at timestamptz,
    stackoverflow_last_modified_at timestamptz,
    profile_checked_at             timestamptz,
    raw_payload                    jsonb       NOT NULL, -- the full profile, or the latest card until it is fetched
    first_mined_at                 timestamptz NOT NULL DEFAULT now(),
    last_mined_at                  timestamptz NOT NULL DEFAULT now()
);

-- Deduplicated per-collection queue of Stack Overflow user IDs awaiting full
-- profile lookup, drained in full 100-user batches by stackoverflow.drain_users.
CREATE TABLE stackoverflow_pending_users (
    collection_id    bigint      NOT NULL,
    stackoverflow_id bigint      NOT NULL,
    enqueued_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (collection_id, stackoverflow_id)
);

-- +goose Down
DROP TABLE stackoverflow_pending_users;
DROP TABLE stackoverflow_users;
DROP TABLE stackoverflow_comments;
DROP TABLE stackoverflow_answers;
DROP TABLE stackoverflow_questions;
DROP TABLE stackoverflow_tags;

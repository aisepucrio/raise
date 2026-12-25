-- +goose Up
-- gitlab_* IDs are unique per GitLab instance only, so every table is keyed
-- by repository (which is on one instance) or by host.
CREATE TABLE gitlab_projects (
    repository_id              bigint      PRIMARY KEY REFERENCES repositories (id) ON DELETE CASCADE,
    gitlab_id                  bigint      NOT NULL,
    path_with_namespace        text        NOT NULL,
    description                text,
    default_branch             text,
    visibility                 text        NOT NULL,
    language_percentages       jsonb       NOT NULL,
    topic_names                text[]      NOT NULL,
    is_archived                boolean     NOT NULL,
    is_fork                    boolean     NOT NULL,
    parent_path_with_namespace text,
    star_count                 integer     NOT NULL,
    fork_count                 integer     NOT NULL,
    open_issue_count           integer, -- NULL when issues are disabled
    open_merge_request_count   integer, -- NULL when merge requests are disabled
    gitlab_created_at          timestamptz NOT NULL,
    gitlab_updated_at          timestamptz NOT NULL,
    gitlab_last_activity_at    timestamptz,
    raw_payload                jsonb       NOT NULL,
    first_mined_at             timestamptz NOT NULL DEFAULT now(),
    last_mined_at              timestamptz NOT NULL DEFAULT now()
);

-- number is GitLab's iid. Issues and merge requests have separate number
-- spaces, unlike GitHub's.
CREATE TABLE gitlab_issues (
    repository_id      bigint      NOT NULL REFERENCES repositories (id) ON DELETE CASCADE,
    number             integer     NOT NULL,
    gitlab_id          bigint      NOT NULL,
    title              text        NOT NULL,
    description        text,
    state              text        NOT NULL,
    issue_type         text        NOT NULL,
    author_username    text,
    label_names        text[]      NOT NULL,
    assignee_usernames text[]      NOT NULL,
    milestone_title    text,
    comment_count      integer     NOT NULL,
    upvote_count       integer     NOT NULL,
    downvote_count     integer     NOT NULL,
    is_confidential    boolean     NOT NULL,
    gitlab_created_at  timestamptz NOT NULL,
    gitlab_updated_at  timestamptz NOT NULL,
    gitlab_closed_at   timestamptz,
    raw_payload        jsonb       NOT NULL,
    first_mined_at     timestamptz NOT NULL DEFAULT now(),
    last_mined_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (repository_id, number)
);

CREATE TABLE gitlab_merge_requests (
    repository_id                bigint      NOT NULL REFERENCES repositories (id) ON DELETE CASCADE,
    number                       integer     NOT NULL,
    gitlab_id                    bigint      NOT NULL,
    title                        text        NOT NULL,
    description                  text,
    state                        text        NOT NULL,
    is_draft                     boolean     NOT NULL,
    author_username              text,
    merged_by_username           text,
    label_names                  text[]      NOT NULL,
    assignee_usernames           text[]      NOT NULL,
    reviewer_usernames           text[]      NOT NULL,
    approver_usernames           text[]      NOT NULL,
    milestone_title              text,
    source_branch                text        NOT NULL,
    source_path_with_namespace   text, -- NULL when the source project was deleted or isn't readable
    target_branch                text        NOT NULL,
    head_sha                     text,
    merge_commit_sha             text,
    commit_count                 integer,
    files_changed                integer,
    lines_added                  integer,
    lines_deleted                integer,
    comment_count                integer     NOT NULL,
    upvote_count                 integer     NOT NULL,
    downvote_count               integer     NOT NULL,
    gitlab_created_at            timestamptz NOT NULL,
    gitlab_updated_at            timestamptz NOT NULL,
    gitlab_merged_at             timestamptz,
    gitlab_closed_at             timestamptz,
    raw_payload                  jsonb       NOT NULL,
    first_mined_at               timestamptz NOT NULL DEFAULT now(),
    last_mined_at                timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (repository_id, number)
);

-- position 0 is the newest commit, the order GitLab lists them in. sha is not
-- a foreign key: commits from forks may not be in the mirror.
CREATE TABLE gitlab_merge_request_commits (
    repository_id        bigint      NOT NULL REFERENCES repositories (id) ON DELETE CASCADE,
    merge_request_number integer     NOT NULL,
    position             integer     NOT NULL,
    sha                  text        NOT NULL,
    first_mined_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (repository_id, merge_request_number, position)
);

-- Comments, diff comments and system notes (GitLab's activity log) of issues
-- and merge requests.
CREATE TABLE gitlab_notes (
    repository_id        bigint      NOT NULL REFERENCES repositories (id) ON DELETE CASCADE,
    gitlab_id            bigint      NOT NULL,
    noteable_type        text        NOT NULL,
    noteable_number      integer     NOT NULL,
    discussion_gitlab_id text,
    author_username      text,
    body                 text        NOT NULL,
    is_system            boolean     NOT NULL,
    system_action        text,
    is_internal          boolean     NOT NULL,
    is_resolved          boolean, -- NULL when the note isn't resolvable
    diff_path            text,
    diff_old_line        integer,
    diff_line            integer,
    gitlab_created_at    timestamptz NOT NULL,
    gitlab_updated_at    timestamptz NOT NULL,
    raw_payload          jsonb       NOT NULL,
    first_mined_at       timestamptz NOT NULL DEFAULT now(),
    last_mined_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (repository_id, gitlab_id)
);
CREATE INDEX ON gitlab_notes (repository_id, noteable_type, noteable_number);

-- Profiles of the accounts that *_username columns refer to, on the
-- repository's host.
CREATE TABLE gitlab_users (
    host              text        NOT NULL,
    gitlab_id         bigint      NOT NULL,
    username          text        NOT NULL,
    name              text        NOT NULL,
    state             text        NOT NULL,
    is_bot            boolean     NOT NULL,
    public_email      text,
    location          text,
    organization      text,
    job_title         text,
    gitlab_created_at timestamptz,
    raw_payload       jsonb       NOT NULL,
    first_mined_at    timestamptz NOT NULL DEFAULT now(),
    last_mined_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (host, gitlab_id)
);
-- GitLab usernames are case-insensitive.
CREATE UNIQUE INDEX gitlab_users_username_key ON gitlab_users (host, lower(username));

-- Deduplicated per-collection queue of usernames awaiting profile lookup,
-- drained in full 100-account batches by gitlab.drain_users.
CREATE TABLE gitlab_pending_users (
    collection_id  bigint      NOT NULL,
    host           text        NOT NULL,
    username_lower text        NOT NULL,
    enqueued_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (collection_id, host, username_lower)
);

-- Negative cache of usernames without a readable account, preventing repeated
-- lookups within the TTL.
CREATE TABLE gitlab_missing_users (
    host           text        NOT NULL,
    username_lower text        NOT NULL,
    checked_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (host, username_lower)
);

-- +goose Down
DROP TABLE gitlab_missing_users;
DROP TABLE gitlab_pending_users;
DROP TABLE gitlab_users;
DROP TABLE gitlab_notes;
DROP TABLE gitlab_merge_request_commits;
DROP TABLE gitlab_merge_requests;
DROP TABLE gitlab_issues;
DROP TABLE gitlab_projects;

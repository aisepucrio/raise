-- +goose Up
-- Every Jira table is scoped by site; Jira's own IDs are numeric strings.
-- References to other Jira rows (*_jira_id) are deliberately not foreign
-- keys: the referenced row may not have been mined.
CREATE TABLE jira_sites (
    id         bigserial   PRIMARY KEY,
    base_url   text        NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE jira_projects (
    site_id         bigint      NOT NULL REFERENCES jira_sites (id) ON DELETE CASCADE,
    jira_id         text        NOT NULL,
    key             text        NOT NULL,
    name            text        NOT NULL,
    description     text,
    project_type    text,
    is_team_managed boolean     NOT NULL,
    lead_account_id text,
    raw_payload     jsonb       NOT NULL,
    first_mined_at  timestamptz NOT NULL DEFAULT now(),
    last_mined_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, jira_id)
);

CREATE TABLE jira_issues (
    site_id                    bigint      NOT NULL REFERENCES jira_sites (id) ON DELETE CASCADE,
    jira_id                    text        NOT NULL,
    key                        text        NOT NULL,
    project_jira_id            text        NOT NULL,
    issue_type_name            text        NOT NULL,
    is_subtask                 boolean     NOT NULL,
    parent_jira_id             text,
    summary                    text        NOT NULL,
    description_adf            jsonb,
    description_text           text,
    status_name                text        NOT NULL,
    status_category            text,
    priority_name              text,
    resolution_name            text,
    creator_account_id         text,
    reporter_account_id        text,
    assignee_account_id        text,
    label_names                text[]      NOT NULL,
    component_names            text[]      NOT NULL,
    fix_version_names          text[]      NOT NULL,
    due_date                   date,
    original_estimate_seconds  bigint,
    remaining_estimate_seconds bigint,
    time_spent_seconds         bigint,
    comment_count              integer     NOT NULL,
    vote_count                 integer     NOT NULL,
    watch_count                integer     NOT NULL,
    jira_created_at            timestamptz NOT NULL,
    jira_updated_at            timestamptz NOT NULL,
    jira_resolved_at           timestamptz,
    raw_payload                jsonb       NOT NULL, -- the issue minus comments and worklogs
    first_mined_at             timestamptz NOT NULL DEFAULT now(),
    last_mined_at              timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, jira_id)
);
-- Not unique: a moved issue changes key, and a stale row may still hold the old one.
CREATE INDEX ON jira_issues (site_id, key);
CREATE INDEX ON jira_issues (site_id, project_jira_id, jira_created_at);

CREATE TABLE jira_issue_comments (
    site_id                  bigint      NOT NULL REFERENCES jira_sites (id) ON DELETE CASCADE,
    jira_id                  text        NOT NULL,
    issue_jira_id            text        NOT NULL,
    author_account_id        text,
    update_author_account_id text,
    body_adf                 jsonb,
    body_text                text,
    jira_created_at          timestamptz NOT NULL,
    jira_updated_at          timestamptz NOT NULL,
    raw_payload              jsonb       NOT NULL,
    first_mined_at           timestamptz NOT NULL DEFAULT now(),
    last_mined_at            timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, jira_id)
);
CREATE INDEX ON jira_issue_comments (site_id, issue_jira_id);

-- The changelog: immutable, one row per change and one per field it changed.
CREATE TABLE jira_issue_changes (
    site_id           bigint      NOT NULL REFERENCES jira_sites (id) ON DELETE CASCADE,
    jira_id           text        NOT NULL,
    issue_jira_id     text        NOT NULL,
    author_account_id text,
    jira_created_at   timestamptz NOT NULL,
    first_mined_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, jira_id)
);
CREATE INDEX ON jira_issue_changes (site_id, issue_jira_id);

CREATE TABLE jira_issue_change_items (
    site_id        bigint  NOT NULL REFERENCES jira_sites (id) ON DELETE CASCADE,
    change_jira_id text    NOT NULL,
    position       integer NOT NULL,
    field_name     text    NOT NULL,
    field_id       text,
    field_type     text,
    from_value     text,
    to_value       text,
    from_display   text,
    to_display     text,
    PRIMARY KEY (site_id, change_jira_id, position)
);

CREATE TABLE jira_issue_links (
    site_id               bigint      NOT NULL REFERENCES jira_sites (id) ON DELETE CASCADE,
    jira_id               text        NOT NULL,
    link_type_name        text        NOT NULL,
    outward_issue_jira_id text        NOT NULL,
    inward_issue_jira_id  text        NOT NULL,
    first_mined_at        timestamptz NOT NULL DEFAULT now(),
    last_mined_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, jira_id)
);
CREATE INDEX ON jira_issue_links (site_id, outward_issue_jira_id);
CREATE INDEX ON jira_issue_links (site_id, inward_issue_jira_id);

CREATE TABLE jira_sprints (
    site_id           bigint      NOT NULL REFERENCES jira_sites (id) ON DELETE CASCADE,
    jira_id           text        NOT NULL,
    board_jira_id     text,
    name              text        NOT NULL,
    goal              text,
    state             text        NOT NULL,
    jira_starts_at    timestamptz,
    jira_ends_at      timestamptz,
    jira_completed_at timestamptz,
    raw_payload       jsonb       NOT NULL,
    first_mined_at    timestamptz NOT NULL DEFAULT now(),
    last_mined_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, jira_id)
);

CREATE TABLE jira_issue_sprints (
    site_id        bigint      NOT NULL REFERENCES jira_sites (id) ON DELETE CASCADE,
    issue_jira_id  text        NOT NULL,
    sprint_jira_id text        NOT NULL,
    first_mined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, issue_jira_id, sprint_jira_id)
);
CREATE INDEX ON jira_issue_sprints (site_id, sprint_jira_id);

CREATE TABLE jira_worklogs (
    site_id            bigint      NOT NULL REFERENCES jira_sites (id) ON DELETE CASCADE,
    jira_id            text        NOT NULL,
    issue_jira_id      text        NOT NULL,
    author_account_id  text,
    time_spent_seconds bigint      NOT NULL,
    comment_text       text,
    jira_started_at    timestamptz NOT NULL,
    jira_created_at    timestamptz NOT NULL,
    jira_updated_at    timestamptz NOT NULL,
    raw_payload        jsonb       NOT NULL,
    first_mined_at     timestamptz NOT NULL DEFAULT now(),
    last_mined_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, jira_id)
);
CREATE INDEX ON jira_worklogs (site_id, issue_jira_id);

-- Commits linked to issues through Jira's development panel.
CREATE TABLE jira_issue_commits (
    site_id        bigint      NOT NULL REFERENCES jira_sites (id) ON DELETE CASCADE,
    issue_jira_id  text        NOT NULL,
    sha            text        NOT NULL,
    repository_url text        NOT NULL,
    first_mined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, issue_jira_id, sha, repository_url)
);
CREATE INDEX ON jira_issue_commits (sha);

CREATE TABLE jira_users (
    site_id        bigint      NOT NULL REFERENCES jira_sites (id) ON DELETE CASCADE,
    account_id     text        NOT NULL,
    display_name   text,
    email_address  text,
    account_type   text,
    time_zone      text,
    is_active      boolean,
    raw_payload    jsonb       NOT NULL,
    first_mined_at timestamptz NOT NULL DEFAULT now(),
    last_mined_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, account_id)
);

-- +goose Down
DROP TABLE jira_users;
DROP TABLE jira_issue_commits;
DROP TABLE jira_worklogs;
DROP TABLE jira_issue_sprints;
DROP TABLE jira_sprints;
DROP TABLE jira_issue_links;
DROP TABLE jira_issue_change_items;
DROP TABLE jira_issue_changes;
DROP TABLE jira_issue_comments;
DROP TABLE jira_issues;
DROP TABLE jira_projects;
DROP TABLE jira_sites;

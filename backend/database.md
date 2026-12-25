# Raise database schema

This document describes every table in Raise's PostgreSQL database: the ones
that exist today and any that are **planned**. It is the reference for anyone querying the data (researchers using SQL or
exports) and for anyone adding tables.

- The source of truth for implemented tables is
  [`internal/db/migrations/`](internal/db/migrations). This document must be
  kept in sync with it.
- Planned tables are a design, not a contract. Refine them when you implement
  them, then move them to the implemented sections.
- For how the code uses these tables, see [architecture.md](architecture.md).

**Status legend:** ✅ implemented (with its migration file) · 📝 planned

**Contents**

1. [Naming conventions](#naming-conventions)
2. [Overview](#overview)
3. [Accounts and access](#accounts-and-access)
4. [Credentials](#credentials)
5. [Collections](#collections)
6. [Git](#git)
7. [GitHub](#github)
8. [GitLab](#gitlab)
9. [Jira](#jira)
10. [Stack Overflow](#stack-overflow)
11. [Tables managed by libraries](#tables-managed-by-libraries)
12. [Example queries](#example-queries)
13. [Changing the schema](#changing-the-schema)

---

## Naming conventions

Raise mixes two kinds of data: records about **our own system** (users,
collections, credentials) and data **mined from platforms** (commits, issues,
questions). Column names make it obvious which world a value comes from.

### Tables

- Names are plural, in `snake_case`.
- Platform-specific tables are prefixed with the platform: `github_issues`,
  `jira_issue_comments`, `stackoverflow_questions`.
- Git tables have no prefix (`commits`, `repositories`), because git is the base
  that forges build on.
- Join tables are named after both sides: `repository_commits`,
  `jira_issue_sprints`.

### Timestamps

All timestamps are `timestamptz` and end in `_at`. Calendar dates with no time
of day are `date` and end in `_date`.

| Name | Meaning |
|---|---|
| `created_at`, `updated_at` | When **our** row was created or changed. Only used on tables describing our own system (`users`, `collections`, …), never for platform data. |
| `first_mined_at` | When Raise first fetched this record from the platform. |
| `last_mined_at` | When Raise last fetched it. It is refreshed on every re-mine, even if nothing changed. |
| `<platform>_created_at`, `<platform>_updated_at`, `<platform>_closed_at`, … | The platform's own timestamps, e.g. `github_created_at` is when the issue was opened on GitHub. |
| `authored_at`, `committed_at` | Git's own commit timestamps. They are unambiguous, so they carry no prefix. |
| other `*_at` | A specific event, named after it: `last_used_at`, `revoked_at`, `finished_at`. |

### Identifiers

| Pattern | Meaning |
|---|---|
| `id` | Our own surrogate key (`bigserial`). |
| `<table>_id` (e.g. `repository_id`, `collection_id`) | Foreign key to one of **our** tables. |
| `user_id`, `created_by` | Always refer to **our** `users` table, never to a platform's users. |
| `<platform>_id` | The identifier the platform assigned to this row (`github_id`, `jira_id`, `stackoverflow_id`). |
| `<role>_<platform>_id` | Reference to another platform entity by the platform's identifier, e.g. `issue_jira_id`, `owner_stackoverflow_id`. These are deliberately **not** foreign keys: a referenced row may not have been mined. |
| `number` | Repository-scoped issue, PR or MR number as shown in the UI (`#123`). For GitLab this is the `iid`. |
| `key` | Human-readable Jira key (`PROJ-123`). |
| `<role>_login` / `<role>_username` / `<role>_account_id` | A person on GitHub, GitLab or Jira, identified the way that platform does: `author_login`, `assignee_username`, `reporter_account_id`. Logins and usernames are as they were when mined, since users can rename themselves. |
| `sha`, `<role>_sha`, `<role>_shas` | Full 40-character git object IDs: `sha`, `commit_sha`, `parent_shas`. |

### Other columns

| Pattern | Meaning |
|---|---|
| `is_*`, `has_*` | Booleans: `is_pull_request`, `is_disabled`, `has_synonyms`. |
| `*_count` | Counts reported by the platform: `comment_count`, `star_count`. |
| `lines_added`, `lines_deleted` | Line changes (never `additions`/`deletions`). `NULL` for binary files. |
| `*_names`, `*_logins`, `*_usernames`, `*_shas` | `text[]` arrays of plain values: `label_names`, `assignee_logins`. |
| `*_seconds`, `*_percent` | Units are part of the name: `time_spent_seconds`, `similarity_percent`. |
| `raw_payload` | `jsonb` with the full API response for the record, so fields that aren't modelled as columns are never lost. |
| `body` / `body_html` / `body_markdown` / `body_text` | Text content, with the format named when it matters. |
| `state`, `status`, `change_type`, … | Lower-case text values, constrained with `CHECK` where the set is ours. Platform-defined values are stored as the platform returns them, except GitHub's GraphQL enumerations (see [GitHub](#github)). |

### Write semantics for mined data

Every mining job is idempotent, so all writes are upserts on the natural key:

- **Immutable records** (commits, commit files) are inserted once
  (`ON CONFLICT DO NOTHING`). They only have `first_mined_at`.
- **Mutable records** (issues, pull requests, questions, …) are updated, but
  only when the incoming `<platform>_updated_at` is not older than the stored
  one. That way an out-of-order page can never overwrite newer data. They have
  both `first_mined_at` and `last_mined_at`.

---

## Overview

```mermaid
erDiagram
    users ||--o{ api_keys : owns
    users ||--o{ collections : starts
    users ||--o{ credentials : adds
    credentials ||--o{ credential_quotas : "rate limits"
    collections ||--o{ collection_progress : "sharded counters"
    collections ||--o{ collection_job_errors : "failed attempts"

    repositories ||--o{ repository_remotes : "hosted on"
    repositories ||--o{ repository_refs : "branches/tags"
    repositories ||--o{ repository_commits : contains
    commits ||--o{ repository_commits : "appears in"
    commits ||--o{ commit_files : changes
    commit_files ||--o| commit_file_diffs : "diff of"

    repositories ||--o| github_repositories : "enriched by"
    repositories ||--o{ github_issues : "enriched by"
    github_issues ||--o| github_pull_requests : "is a"
    github_issues ||--o{ github_issue_comments : has
    github_issues ||--o{ github_issue_events : has
    github_pull_requests ||--o{ github_pull_request_commits : contains
    github_pull_requests ||--o{ github_pull_request_reviews : has
    github_pull_requests ||--o{ github_pull_request_review_comments : has
    commits ||--o| github_commits : "enriched by"
    repositories ||--o{ github_commit_pull_requests : "enriched by"
    repositories ||--o{ github_releases : "enriched by"
    github_releases ||--o{ github_release_assets : has
    github_users ||--o{ github_issues : "referenced by *_login"
    repositories ||--o| gitlab_projects : "enriched by"
    repositories ||--o{ gitlab_issues : "enriched by"
    repositories ||--o{ gitlab_merge_requests : "enriched by"
    gitlab_issues ||--o{ gitlab_notes : has
    gitlab_merge_requests ||--o{ gitlab_notes : has
    gitlab_merge_requests ||--o{ gitlab_merge_request_commits : contains
    jira_sites ||--o{ jira_projects : hosts
    jira_projects ||--o{ jira_issues : "project_jira_id"
    jira_issues ||--o{ jira_issue_comments : has
    jira_issues ||--o{ jira_issue_changes : has
    jira_issue_changes ||--o{ jira_issue_change_items : has
    jira_issues ||--o{ jira_issue_commits : "linked to"
    jira_issues ||--o{ jira_worklogs : has
    jira_issues ||--o{ jira_issue_links : "linked to"
    jira_issues ||--o{ jira_issue_sprints : "in"
    jira_sprints ||--o{ jira_issue_sprints : contains
    jira_sites ||--o{ jira_users : "referenced by *_account_id"
    stackoverflow_tags ||--o{ stackoverflow_questions : "tag_names"
    stackoverflow_questions ||--o{ stackoverflow_answers : has
    stackoverflow_questions ||--o{ stackoverflow_comments : "under"
    stackoverflow_users ||--o{ stackoverflow_questions : "owner_stackoverflow_id"
```

Mined data falls into two groups:

- **Repository-centric data:** git tables, plus the forge tables (`github_*`,
  `gitlab_*`) keyed by `repository_id`. Forges never write to git's tables;
  join them to analyse across sources.
- **Standalone sources:** Jira (scoped by `jira_sites`) and Stack Overflow.
  They don't reference repositories, except through explicit link tables such
  as `jira_issue_commits`.

---

## Accounts and access

### `users` ✅

Migration: `00001_auth.sql`. Holds local accounts; there is no self-signup.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `id` | `bigserial` | | Primary key |
| `username` | `text` | | Unique, case-insensitive (`lower(username)` index) |
| `password_hash` | `text` | | argon2id hash in PHC format |
| `role` | `text` | | `viewer`, `researcher` or `admin` |
| `is_disabled` | `boolean` | | Disabled users can't log in; their sessions and API keys stop working |
| `session_version` | `integer` | | Starts at 1; incremented with every new password. Sessions store the value from login and stop resolving once it changes |
| `created_at` | `timestamptz` | | |
| `updated_at` | `timestamptz` | | |

### `api_keys` ✅

Migration: `00001_auth.sql`. Personal API keys for scripted access. Only a
SHA-256 hash of each token is stored.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `id` | `bigserial` | | Primary key |
| `user_id` | `bigint` | | → `users.id` (cascade delete) |
| `label` | `text` | | User-chosen name, e.g. "analysis notebook" |
| `token_prefix` | `text` | | First characters of the token (`rk_abc123`), for recognising keys in the UI |
| `token_hash` | `bytea` | | SHA-256 of the full token; unique |
| `created_at` | `timestamptz` | | |
| `last_used_at` | `timestamptz` | ✓ | |
| `expires_at` | `timestamptz` | ✓ | `NULL` means the key never expires |
| `revoked_at` | `timestamptz` | ✓ | Set when the key is revoked |

### `sessions` ✅

Migration: `00001_auth.sql`. Owned by the `scs` session library, which fixes
the column names: `token`, `data` (gob-encoded), `expiry`. Don't query it from
application code.

---

## Credentials

### `credentials` ✅

Migration: `00002_credentials.sql`. Platform API credentials shared by the
whole lab.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `id` | `bigserial` | | Primary key |
| `platform` | `text` | | `github`, `gitlab`, `jira`, `stackoverflow` |
| `kind` | `text` | | Credential kind defined by the platform, e.g. `personal_access_token` |
| `label` | `text` | | Admin-chosen name |
| `public_fields` | `jsonb` | | Non-secret fields, e.g. `{"base_url": "...", "email": "..."}` |
| `secret_hints` | `jsonb` | | Last characters of each secret field, for display (`{"token": "…a1b2"}`) |
| `secret_ciphertext` | `bytea` | | AES-256-GCM encrypted JSON of the secret fields |
| `secret_nonce` | `bytea` | | GCM nonce |
| `encryption_key_version` | `integer` | | Which `ENCRYPTION_KEYS` entry encrypted the secret |
| `status` | `text` | | `active`, `invalid` (failed a test or got a 401) or `disabled` |
| `last_tested_at` | `timestamptz` | ✓ | |
| `last_test_result` | `jsonb` | ✓ | `{ok, reason, identity, quotas}` from the platform's test procedure |
| `created_by` | `bigint` | ✓ | → `users.id` |
| `created_at` | `timestamptz` | | |
| `deleted_at` | `timestamptz` | ✓ | Soft delete |

### `credential_quotas` ✅

Migration: `00002_credentials.sql`. The rate-limit state most recently observed
for each credential, per bucket.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `credential_id` | `bigint` | | → `credentials.id`; part of the primary key |
| `scope` | `text` | | Rate-limit bucket, e.g. GitHub `core`, `search`, `graphql`; part of the primary key |
| `request_limit` | `integer` | | Requests allowed per window |
| `requests_remaining` | `integer` | | Remaining in the current window (decremented optimistically on lease; reconciled monotonically within the same `resets_at` window) |
| `resets_at` | `timestamptz` | | When the window resets |
| `observed_at` | `timestamptz` | | When these values were last reported by the platform |

### `credential_cooldowns` ✅

Migration: `00002_credentials.sql`. Shared per-account cooldowns scoped by
`(platform, scope, account_key)` (GitHub secondary rate limits, Stack Overflow
throttle violations, Jira per-site 429 backoffs).

| Column | Type | Null | Description |
|---|---|:-:|---|
| `platform` | `text` | | Part of the primary key |
| `scope` | `text` | | Rate-limit bucket (e.g. `graphql`, `api`, Jira site host); part of the primary key |
| `account_key` | `text` | | Trimmed lower-case authenticated identity from `last_test_result`, or `cred:<id>` fallback; part of the primary key |
| `cooldown_until` | `timestamptz` | | When the account may be leased again in this scope |

---

## Collections

### `collections` ✅

Migration: `00003_collections.sql`. A user's request to mine something.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `id` | `bigserial` | | Primary key |
| `platform` | `text` | | Platform that started it (`git`, `jira`, `stackoverflow`) |
| `parameters` | `jsonb` | | Platform-specific request, e.g. `{"repository_id": 1, "commits": true}` |
| `status` | `text` | | `running`, `completed`, `partial` (some jobs failed) or `canceled` |
| `created_by` | `bigint` | ✓ | → `users.id` |
| `created_at` | `timestamptz` | | |
| `finished_at` | `timestamptz` | ✓ | Set when the status leaves `running` |

### `collection_progress` ✅

Migration: `00003_collections.sql`. Job counters, sharded into up to 16 rows
per collection to avoid write contention. **Sum over shards to read.**

| Column | Type | Null | Description |
|---|---|:-:|---|
| `collection_id` | `bigint` | | → `collections.id`; part of the primary key |
| `shard` | `smallint` | | 0–15; part of the primary key |
| `jobs_expected` | `bigint` | | Jobs enqueued for the collection (grows as jobs fan out) |
| `jobs_done` | `bigint` | | Jobs completed |
| `jobs_failed` | `bigint` | | Jobs cancelled or out of retries |

### `collection_job_errors` ✅

Migration: `00003_collections.sql`. One row per failed attempt of a
collection's jobs, written by the job middleware (`jobkit`) as the attempt
fails. River deletes its own job rows after a retention period (by default a
day for finished jobs, a week for failed ones), so this is the collection's
lasting log. Snoozes (rate limiting) are not failures and aren't recorded.
Served by `GET /api/collections/{id}/errors`.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `id` | `bigserial` | | Primary key; also the log's order |
| `collection_id` | `bigint` | | → `collections.id` |
| `job_id` | `bigint` | | River's job ID (`river_job.id`); not a foreign key, since River deletes its rows |
| `job_kind` | `text` | | e.g. `github.fetch_issues` |
| `job_args` | `jsonb` | | The job's arguments: what it was working on |
| `attempt` | `integer` | | 1 for the first attempt |
| `is_final` | `boolean` | | The job was given up (cancelled or out of retries) and counts in `jobs_failed`; otherwise it was retried |
| `error` | `text` | | The error message, cut to 4,000 bytes |
| `created_at` | `timestamptz` | | When the attempt failed |

---

## Git

Git tables are filled by mining a local mirror of each repository.

### `repositories` ✅

Migration: `00004_git.sql`.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `id` | `bigserial` | | Primary key |
| `url` | `text` | | Canonical `https://host/path` URL without `.git`; unique |
| `host` | `text` | | e.g. `github.com` |
| `path` | `text` | | e.g. `spf13/cobra`, or `group/subgroup/project` |
| `mirror_last_synced_at` | `timestamptz` | ✓ | Last successful clone or fetch of the local mirror |
| `created_at` | `timestamptz` | | When the repository was registered in Raise |

### `repository_remotes` ✅

Migration: `00004_git.sql`. Forges hosting a repository, detected from its URL
at registration.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id` | `bigint` | | → `repositories.id`; part of the primary key |
| `platform` | `text` | | `github` or `gitlab`; part of the primary key |
| `owner` | `text` | | Owner, organisation or GitLab namespace path |
| `name` | `text` | | Repository name on the forge |

### `commits` ✅

Migration: `00004_git.sql`. One row per commit SHA. Commits are content
addressed, so forks share rows; `repository_commits` records membership.
Rows are inserted once and never updated.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `sha` | `text` | | Primary key |
| `parent_shas` | `text[]` | | Empty for root commits; two or more for merges |
| `author_name`, `author_email` | `text` | | As recorded in the commit |
| `authored_at` | `timestamptz` | | Git author date |
| `committer_name`, `committer_email` | `text` | | |
| `committed_at` | `timestamptz` | | Git committer date |
| `message` | `text` | | Full message (subject and body) |
| `lines_added`, `lines_deleted` | `integer` | | Totals over non-binary files; `0` for merges |
| `files_changed` | `integer` | | `0` for merge commits (merges are not diffed) |
| `first_mined_at` | `timestamptz` | | |

### `repository_commits` ✅

Migration: `00004_git.sql`. Which repositories contain which commits (reachable
from a branch or tag).

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id` | `bigint` | | → `repositories.id`; part of the primary key |
| `sha` | `text` | | → `commits.sha`; part of the primary key |

### `commit_files` ✅

Migration: `00004_git.sql`. Files changed by each non-merge commit, with rename
detection.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `sha` | `text` | | → `commits.sha`; part of the primary key |
| `path` | `text` | | Path after the change (for deletions, the deleted path); part of the primary key |
| `previous_path` | `text` | ✓ | Path before a rename or copy |
| `change_type` | `text` | | `added`, `modified`, `deleted`, `renamed`, `copied`, `type_changed`, `unmerged` |
| `similarity_percent` | `integer` | ✓ | Similarity for renames and copies |
| `lines_added`, `lines_deleted` | `integer` | ✓ | `NULL` for binary files |

### `commit_file_diffs` ✅

Migration: `00004_git.sql`. The text diff of each commit file, mined only by
collections with `diffs: true`. Once a commit's diffs are mined, every
`commit_files` row of it has one row here, so "commits without a row here"
is what still needs mining. Rows are inserted once and never updated.

The diff is what `git log --patch --find-renames --unified=3` prints for the
file, from its first `@@` line: the hunks, without the `diff --git`, `index`
and `---`/`+++` lines, whose information `commit_files` already holds. The
column is compressed with lz4. As a rough size, spf13/cobra's 1,118 commits
take 3.8 MB here.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `sha` | `text` | | Part of the primary key; with `path`, → `commit_files` |
| `path` | `text` | | Part of the primary key |
| `diff` | `text` | ✓ | Unified diff hunks; `NULL` when there are none (binary files, mode changes, pure renames). NUL bytes and invalid UTF-8 are replaced with U+FFFD |
| `diff_size_bytes` | `integer` | | Size of the whole diff, before truncation; `0` when `diff` is `NULL` |
| `is_diff_truncated` | `boolean` | | The diff was cut at a line boundary: past 1 MiB for the file, or 32 MiB for the whole commit |
| `first_mined_at` | `timestamptz` | | |

### `repository_refs` ✅

Migration: `00004_git.sql`. Branch and tag tips seen when the repository's
commits were last planned.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id` | `bigint` | | → `repositories.id`; part of the primary key |
| `name` | `text` | | Full ref name, e.g. `refs/heads/main`, `refs/tags/v1.0`; part of the primary key |
| `commit_sha` | `text` | | Commit the ref points to (annotated tags are peeled) |
| `last_seen_at` | `timestamptz` | | |

---

## GitHub

GitHub data is mined through the GraphQL API. Every GitHub table except
`github_commits` (keyed by SHA, like `commits`) and `github_users` is keyed by
`repository_id` or carries it, and all of them follow the mined-data conventions (`github_*_at`,
`first_mined_at`, `last_mined_at`, `raw_payload`). People are referenced by
`*_login`.

- **IDs.** `github_id` is GitHub's numeric database ID (GraphQL
  `fullDatabaseId`, or `databaseId` where there is no `fullDatabaseId`; the
  same value the REST API calls `id`). `github_node_id` is the GraphQL global
  node ID.
- **`raw_payload`** is the GraphQL node as Raise requested it, minus nested
  connections that have their own tables (comments, timeline items, commits,
  reviews, review threads, release assets). It holds every field Raise selects but doesn't
  model as a column, such as `url`, `lastEditedAt` and `activeLockReason`.
- **Enumerations** that GraphQL returns in upper case (`OPEN`, `NOT_PLANNED`,
  `APPROVED`, `PUBLIC`) are stored in lower case, matching the REST API. The
  exception is `author_association` (`OWNER`, `MEMBER`, `CONTRIBUTOR`, …),
  which is upper case in both APIs.
- **Deleted accounts** (GitHub's "ghost") have a `NULL` login.
- **Bot logins** carry the `[bot]` suffix, as in the REST API
  (`dependabot[bot]`). GraphQL omits it, and the bare name can belong to a
  real account (`dependabot` is also an organization), so Raise restores it.
  `raw_payload` keeps GraphQL's form.

### `github_repositories` ✅

Migration: `00005_github.sql`.
Repository metadata, with one row per repository. Re-mining overwrites it with
the current snapshot.

Not stored here:

- **Contributor count.** GraphQL doesn't expose it. The API computes
  `contributor_count` from the mined commits instead (see
  `GET /api/github/repositories/{id}` in the README).
- **"Used by" (dependents) count.** No GitHub API exposes it, and it can't be
  derived from the repository, so it is not mined.
- **README.** Its content belongs to a commit, and the mirror has it at
  every commit.
- **Branches.** The git platform stores them in `repository_refs`.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id` | `bigint` | | Primary key, → `repositories.id` |
| `github_id` | `bigint` | | |
| `github_node_id` | `text` | | |
| `full_name` | `text` | | `owner/name` as GitHub reports it (it may differ after renames or transfers) |
| `description` | `text` | ✓ | |
| `homepage_url` | `text` | ✓ | |
| `default_branch` | `text` | ✓ | `NULL` for empty repositories |
| `primary_language` | `text` | ✓ | |
| `language_bytes` | `jsonb` | | `{"Go": 123456, ...}` |
| `topic_names` | `text[]` | | |
| `license_spdx_id` | `text` | ✓ | e.g. `MIT`; `NOASSERTION` for unrecognised licenses |
| `visibility` | `text` | | `public`, `private`, `internal` |
| `is_fork`, `is_archived`, `is_template` | `boolean` | | |
| `parent_full_name` | `text` | ✓ | Upstream repository for forks |
| `star_count`, `watcher_count`, `fork_count` | `integer` | | |
| `open_issue_count` | `integer` | | Open issues, **excluding** pull requests (unlike the REST field of the same name) |
| `open_pull_request_count` | `integer` | | |
| `owner_login` | `text` | | Owning user or organization |
| `owner_type` | `text` | | `User` or `Organization` |
| `label_count`, `release_count` | `integer` | | |
| `github_created_at`, `github_updated_at` | `timestamptz` | | |
| `github_pushed_at` | `timestamptz` | ✓ | |
| `raw_payload` | `jsonb` | | Includes mirror, lock and feature flags (`hasWikiEnabled`, …), `diskUsage`, template repository |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `github_issues` ✅

Migration: `00005_github.sql`. Issues **and pull requests**, which share
GitHub's number space. This table holds the conversation (title, body, labels,
assignees); PR-specific fields live in `github_pull_requests` under the same
`number`.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id` | `bigint` | | → `repositories.id`; part of the primary key |
| `number` | `integer` | | `#number` on GitHub; part of the primary key |
| `github_id` | `bigint` | | |
| `github_node_id` | `text` | | |
| `title` | `text` | | |
| `state` | `text` | | `open` or `closed` (merged pull requests are `closed`) |
| `state_reason` | `text` | ✓ | Issues only: `completed`, `not_planned`, `duplicate`, `reopened` |
| `author_login` | `text` | ✓ | |
| `author_association` | `text` | | |
| `label_names` | `text[]` | | First 100 labels |
| `assignee_logins` | `text[]` | | |
| `milestone_title` | `text` | ✓ | |
| `is_locked` | `boolean` | | |
| `comment_count` | `integer` | | |
| `reaction_counts` | `jsonb` | | Non-zero counts with REST names: `{"+1": 3, "heart": 1, ...}` |
| `is_pull_request` | `boolean` | | |
| `body` | `text` | ✓ | Markdown; `NULL` when empty |
| `github_created_at`, `github_updated_at` | `timestamptz` | | |
| `github_closed_at` | `timestamptz` | ✓ | |
| `raw_payload` | `jsonb` | | |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `github_pull_requests` ✅

Migration: `00005_github.sql`. Complements the `github_issues` row with the
same `number`; title, body, labels and assignees stay there.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id`, `number` | `bigint`, `integer` | | Primary key |
| `github_id` | `bigint` | | |
| `github_node_id` | `text` | | |
| `state` | `text` | | `open` or `closed` |
| `is_draft`, `is_merged` | `boolean` | | |
| `author_login`, `merged_by_login` | `text` | ✓ | |
| `head_ref`, `head_sha` | `text` | | Source branch and its tip |
| `head_repository_full_name` | `text` | ✓ | `NULL` if the fork was deleted |
| `base_ref`, `base_sha` | `text` | | Target branch |
| `merge_commit_sha` | `text` | ✓ | |
| `commit_count`, `files_changed`, `lines_added`, `lines_deleted` | `integer` | | |
| `comment_count` | `integer` | | Conversation comments |
| `review_count` | `integer` | | Reviews, including pending ones that aren't mined |
| `review_thread_count` | `integer` | | Inline review threads (GraphQL exposes no total of review comments) |
| `requested_reviewer_logins` | `text[]` | | Pending review requests to users; team requests are in `raw_payload` |
| `github_created_at`, `github_updated_at` | `timestamptz` | | |
| `github_closed_at`, `github_merged_at` | `timestamptz` | ✓ | |
| `raw_payload` | `jsonb` | | Includes `reviewDecision`, `mergeStateStatus`, review requests |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `github_pull_request_commits` ✅

Migration: `00005_github.sql`. Commits in each PR, in order. `sha` is not a
foreign key, because PR commits from forks may not exist in the mirror. After a
force push, positions are overwritten and positions beyond the new commit count
are deleted. Commits listed by an older snapshot than the stored pull request
(`github_updated_at`) are not written. GitHub lists at most 250 commits per
pull request.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id`, `pull_request_number`, `position` | `bigint`, `integer`, `integer` | | Primary key; `position` is 0-based |
| `sha` | `text` | | |
| `first_mined_at` | `timestamptz` | | |

### `github_pull_request_reviews` ✅

Migration: `00005_github.sql`. Submitted reviews. Pending (draft) reviews are
only visible to their author and are not mined.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `github_id` | `bigint` | | Primary key |
| `repository_id`, `pull_request_number` | `bigint`, `integer` | | Indexed together |
| `reviewer_login` | `text` | ✓ | |
| `author_association` | `text` | | |
| `state` | `text` | | `approved`, `changes_requested`, `commented`, `dismissed` |
| `body` | `text` | | Empty string when the review has no summary |
| `commit_sha` | `text` | ✓ | Commit the review was made against |
| `github_submitted_at` | `timestamptz` | ✓ | |
| `github_updated_at` | `timestamptz` | | Reviews can be edited |
| `raw_payload` | `jsonb` | | |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `github_pull_request_review_comments` ✅

Migration: `00005_github.sql`. Inline comments on diffs, mined through review
threads.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `github_id` | `bigint` | | Primary key |
| `repository_id`, `pull_request_number` | `bigint`, `integer` | | Indexed together |
| `review_github_id` | `bigint` | ✓ | Review the comment belongs to |
| `in_reply_to_github_id` | `bigint` | ✓ | Comment this one replies to |
| `thread_github_node_id` | `text` | | Review thread; groups a comment with its replies |
| `author_login` | `text` | ✓ | |
| `author_association` | `text` | | |
| `path` | `text` | | |
| `line`, `original_line` | `integer` | ✓ | `line` is `NULL` when the comment is outdated |
| `commit_sha` | `text` | ✓ | |
| `diff_hunk` | `text` | | |
| `body` | `text` | | |
| `github_created_at`, `github_updated_at` | `timestamptz` | | |
| `raw_payload` | `jsonb` | | Includes `outdated`, `startLine`, `originalCommit` |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `github_issue_comments` ✅

Migration: `00005_github.sql`. Conversation comments on issues and PRs.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `github_id` | `bigint` | | Primary key |
| `repository_id`, `issue_number` | `bigint`, `integer` | | The issue or PR commented on; indexed together |
| `author_login` | `text` | ✓ | |
| `author_association` | `text` | | |
| `body` | `text` | | |
| `reaction_counts` | `jsonb` | | As in `github_issues` |
| `github_created_at`, `github_updated_at` | `timestamptz` | | |
| `raw_payload` | `jsonb` | | Includes `isMinimized` and `minimizedReason` |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `github_issue_events` ✅

Migration: `00005_github.sql`. Timeline events on issues and PRs. Events are
immutable. Comments, reviews and commits also appear in GitHub's timeline but
are stored in their own tables. Noisy event types (`mentioned`, `subscribed`,
project-board moves) are not mined. The mined types are listed in
`internal/platform/github/queries.go`.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `github_node_id` | `text` | | Primary key (timeline items have no numeric ID in GraphQL) |
| `repository_id`, `issue_number` | `bigint`, `integer` | | Indexed together |
| `event_type` | `text` | | The REST event name, e.g. `labeled`, `cross-referenced`, `closed`, `merged`, `head_ref_force_pushed` |
| `actor_login` | `text` | ✓ | |
| `commit_sha` | `text` | ✓ | For `referenced`, `merged` and `head_ref_force_pushed` (the new head) events, and `closed` events caused by a commit |
| `github_created_at` | `timestamptz` | | |
| `raw_payload` | `jsonb` | | The full timeline item: label, assignee, source issue, previous title, … depending on `event_type` |
| `first_mined_at` | `timestamptz` | | |

### `github_commits` ✅

Migration: `00005_github.sql`. GitHub's view of a mined commit: links
git identities to GitHub accounts. Like `commits`, rows are keyed by SHA and
shared between forks. Filled by the `commits` resource, either right after
each mined batch (`OnCommitsMined`) or for commits mined earlier. GitHub
reports no update time for this view (an email can be linked to an account at
any time), so every fetch overwrites the row.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `sha` | `text` | | Primary key, → `commits.sha` |
| `github_node_id` | `text` | | |
| `author_login`, `committer_login` | `text` | ✓ | `NULL` when the email isn't linked to an account |
| `is_signature_verified` | `boolean` | | `false` for unsigned commits |
| `raw_payload` | `jsonb` | | The `Commit` node without its pull requests; includes `url` and the signature's `state`, `wasSignedByGitHub` and signer |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `github_commit_pull_requests` ✅

Migration: `00005_github.sql`. The pull requests that introduced each
commit into the repository (GraphQL `associatedPullRequests`). For a commit on
the default branch that is the pull request that merged it; for other commits
GitHub also lists open pull requests containing them. Pull requests of other
repositories in the fork network are not stored, and at most 25 are read per
commit. Re-fetching a commit replaces its set of links. `sha` is not a foreign
key, as in `github_pull_request_commits`.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id`, `sha`, `pull_request_number` | `bigint`, `text`, `integer` | | Primary key; also indexed on (`repository_id`, `pull_request_number`) |
| `first_mined_at` | `timestamptz` | | |

### `github_releases` ✅

Migration: `00005_github.sql`. Releases, including drafts when a
pooled credential has push access (GitHub hides them otherwise). Releases are
listed in creation order, which also returns releases whose tag was deleted;
GitHub's REST API and default GraphQL order leave those out. Re-mining
overwrites a release unless the stored row is newer. Releases deleted from
GitHub are kept.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `github_id` | `bigint` | | Primary key |
| `github_node_id` | `text` | | |
| `repository_id` | `bigint` | | → `repositories.id`; indexed with `github_created_at` |
| `tag_name` | `text` | | |
| `name` | `text` | ✓ | `NULL` when empty (GitHub then shows the tag name) |
| `body` | `text` | ✓ | Markdown release notes; `NULL` when empty |
| `tag_commit_sha` | `text` | ✓ | Commit the tag points to; `NULL` for drafts whose tag doesn't exist yet and for releases whose tag was deleted. Not a foreign key |
| `is_draft`, `is_prerelease` | `boolean` | | |
| `is_latest` | `boolean` | | The repository's "Latest" release when mined |
| `author_login` | `text` | ✓ | |
| `reaction_counts` | `jsonb` | | As in `github_issues` |
| `asset_count` | `integer` | | |
| `github_created_at`, `github_updated_at` | `timestamptz` | | `github_created_at` is when the release (or draft) was created, not the tag |
| `github_published_at` | `timestamptz` | ✓ | `NULL` for drafts |
| `raw_payload` | `jsonb` | | Includes `url` and `immutable` |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

GraphQL has no `target_commitish` (the branch a new tag is created from), so
`tag_commit_sha` stores the commit the tag points to instead.

### `github_release_assets` ✅

Migration: `00005_github.sql`. Files attached to releases. GraphQL
gives assets no numeric ID, so they are keyed by node ID. Download counts
change without `github_updated_at` moving, so every re-mine refreshes them.
Assets deleted from GitHub are kept.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `github_node_id` | `text` | | Primary key |
| `repository_id` | `bigint` | | → `repositories.id` |
| `release_github_id` | `bigint` | | → `github_releases.github_id` (not a foreign key); indexed |
| `name` | `text` | | File name |
| `content_type` | `text` | | |
| `size_bytes` | `bigint` | | |
| `download_count` | `integer` | | |
| `download_url` | `text` | | |
| `digest` | `text` | ✓ | e.g. `sha256:…`; `NULL` when GitHub reports none |
| `uploader_login` | `text` | ✓ | |
| `github_created_at`, `github_updated_at` | `timestamptz` | | |
| `raw_payload` | `jsonb` | | |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `github_users` ✅

Migration: `00005_github.sql`. Profiles of the accounts that `*_login` columns
refer to, one row per account. They aren't tied to a repository. Re-mining
overwrites a row with the current profile. Join on
`lower(login) = lower(<table>.<role>_login)`, since GitHub logins are
case-insensitive.

Users and organizations come from GraphQL (`repositoryOwner`). Bots come from
the REST API, because GraphQL can't look them up by login. Logins that don't
resolve get no row: renamed or deleted accounts, and mannequins (placeholders
for imported authors).

| Column | Type | Null | Description |
|---|---|:-:|---|
| `github_id` | `bigint` | | Primary key (stable across renames) |
| `github_node_id` | `text` | | For bots, the REST `node_id` (it may be a legacy ID) |
| `login` | `text` | | Unique, case-insensitively. Taking a login freed by a rename removes the stale row that had it. Bots keep the login they are referenced by: REST can name them differently (it calls `copilot-pull-request-reviewer[bot]` "Copilot") |
| `account_type` | `text` | | `User`, `Organization` or `Bot` |
| `name`, `company`, `location`, `email`, `blog_url` | `text` | ✓ | `NULL` when empty. `email` is the public email only. `blog_url` is the website (GraphQL `websiteUrl`, REST `blog`). Organizations have no `company` |
| `is_site_admin` | `boolean` | | GitHub staff; `false` for organizations |
| `follower_count`, `following_count` | `integer` | ✓ | `NULL` for organizations |
| `public_repository_count` | `integer` | | Public repositories the account owns, forks included |
| `github_created_at`, `github_updated_at` | `timestamptz` | | |
| `raw_payload` | `jsonb` | | GraphQL node (includes `bio`, `twitterUsername`, `pronouns`, `isHireable`; organizations: `description`, `isVerified`), or the REST response for bots |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `github_pending_users` ✅

Migration: `00005_github.sql`. Per-collection deduplicated queue of non-bot
logins awaiting profile lookup, claimed atomically in 100-account batches by
`github.fetch_users` and flushed when idle by `github.drain_users`.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `collection_id` | `bigint` | | Owning collection ID (`0` outside a collection); part of the primary key |
| `login_lower` | `text` | | `lower(login)`; part of the primary key |
| `login` | `text` | | Original login spelling |
| `enqueued_at` | `timestamptz` | | When first queued |

### `github_missing_users` ✅

Migration: `00005_github.sql`. Negative cache (7-day TTL) for logins that
resolved to `null` or `404` (deleted/renamed accounts, mannequins, removed
bots), preventing repeated lookups across batches and runs.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `login_lower` | `text` | | Primary key (`lower(login)`) |
| `checked_at` | `timestamptz` | | When the login was last confirmed missing |

---

## GitLab

Migration: `00008_gitlab.sql`. Fetched from the GraphQL API of gitlab.com or a
self-managed instance (architecture.md §5.5). What differs from GitHub:

- **IDs are per instance.** `gitlab_id` is only unique within one GitLab
  instance, so tables are keyed by `repository_id` (a repository is on one
  instance) or by `host`.
- **`number`** is GitLab's project-scoped `iid`. Issues and merge requests have
  **separate** number spaces, unlike GitHub's.
- **Comments and events share one table**, `gitlab_notes`, like GitLab's own
  "notes". System notes are its activity log.
- **Usernames** (`*_username`) are case-insensitive. Deleted accounts are
  replaced by GitLab's "ghost" user or `NULL`.

Not stored, because GraphQL doesn't expose them:

- **Who closed an issue.** It is the author of its last system note with
  `system_action = 'closed'`.
- **An MR's squash commit.** `merge_commit_sha` is `NULL` for merges without a
  merge commit (fast-forward), also when squashed; `raw_payload` says whether
  the MR was squashed.

### `gitlab_projects` ✅

One row per repository. Re-mining overwrites it with the current snapshot.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id` | `bigint` | | Primary key, → `repositories.id` |
| `gitlab_id` | `bigint` | | |
| `path_with_namespace` | `text` | | `group/subgroup/project` as GitLab reports it |
| `description` | `text` | ✓ | |
| `default_branch` | `text` | ✓ | `NULL` for empty repositories |
| `visibility` | `text` | | `public`, `internal` or `private` |
| `language_percentages` | `jsonb` | | `{"Go": 99.77, ...}`; GitLab doesn't report bytes |
| `topic_names` | `text[]` | | |
| `is_archived`, `is_fork` | `boolean` | | |
| `parent_path_with_namespace` | `text` | ✓ | Upstream project for forks, if readable |
| `star_count`, `fork_count` | `integer` | | |
| `open_issue_count`, `open_merge_request_count` | `integer` | ✓ | `NULL` when the feature is disabled |
| `gitlab_created_at`, `gitlab_updated_at` | `timestamptz` | | |
| `gitlab_last_activity_at` | `timestamptz` | ✓ | |
| `raw_payload` | `jsonb` | | |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `gitlab_issues` ✅

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id`, `number` | `bigint`, `integer` | | Primary key; `repository_id` → `repositories.id` |
| `gitlab_id` | `bigint` | | |
| `title` | `text` | | |
| `description` | `text` | ✓ | Markdown; `NULL` when empty |
| `state` | `text` | | `opened` or `closed` |
| `issue_type` | `text` | | `issue`, `incident`, `task`, … |
| `author_username` | `text` | ✓ | |
| `label_names` | `text[]` | | First 100 labels |
| `assignee_usernames` | `text[]` | | |
| `milestone_title` | `text` | ✓ | |
| `comment_count` | `integer` | | Without system notes |
| `upvote_count`, `downvote_count` | `integer` | | |
| `is_confidential` | `boolean` | | |
| `gitlab_created_at`, `gitlab_updated_at` | `timestamptz` | | |
| `gitlab_closed_at` | `timestamptz` | ✓ | |
| `raw_payload` | `jsonb` | | |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `gitlab_merge_requests` ✅

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id`, `number` | `bigint`, `integer` | | Primary key; `repository_id` → `repositories.id` |
| `gitlab_id` | `bigint` | | |
| `title` | `text` | | |
| `description` | `text` | ✓ | Markdown; `NULL` when empty |
| `state` | `text` | | `opened`, `closed`, `merged` or `locked` |
| `is_draft` | `boolean` | | |
| `author_username` | `text` | ✓ | |
| `merged_by_username` | `text` | ✓ | Set once merged |
| `label_names` | `text[]` | | First 100 labels |
| `assignee_usernames`, `reviewer_usernames`, `approver_usernames` | `text[]` | | First 20 of each |
| `milestone_title` | `text` | ✓ | |
| `source_branch`, `target_branch` | `text` | | |
| `source_path_with_namespace` | `text` | ✓ | Project of the source branch; `NULL` when it was deleted or isn't readable |
| `head_sha` | `text` | ✓ | |
| `merge_commit_sha` | `text` | ✓ | |
| `commit_count`, `lines_added`, `lines_deleted` | `integer` | ✓ | |
| `files_changed` | `integer` | ✓ | Also `NULL` when GitLab reports no files for changed lines |
| `comment_count` | `integer` | | Without system notes |
| `upvote_count`, `downvote_count` | `integer` | | |
| `gitlab_created_at`, `gitlab_updated_at` | `timestamptz` | | |
| `gitlab_merged_at`, `gitlab_closed_at` | `timestamptz` | ✓ | |
| `raw_payload` | `jsonb` | | |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `gitlab_merge_request_commits` ✅

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id`, `merge_request_number`, `position` | `bigint`, `integer`, `integer` | | Primary key. Position 0 is the **newest** commit, GitLab's order |
| `sha` | `text` | | Joins `commits.sha`; not a foreign key, since squashed or forked commits may not be in the mirror |
| `first_mined_at` | `timestamptz` | | |

Commits listed by an older snapshot than the stored merge request
(`gitlab_updated_at`) are not written.

### `gitlab_notes` ✅

Comments, diff comments and system notes of issues and merge requests.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `repository_id`, `gitlab_id` | `bigint` | | Primary key; `repository_id` → `repositories.id` |
| `noteable_type` | `text` | | `issue` or `merge_request` |
| `noteable_number` | `integer` | | |
| `discussion_gitlab_id` | `text` | ✓ | Notes of one thread share it |
| `author_username` | `text` | ✓ | |
| `body` | `text` | | |
| `is_system` | `boolean` | | Generated by GitLab |
| `system_action` | `text` | ✓ | System notes: `closed`, `label`, `approved`, `assignee`, … |
| `is_internal` | `boolean` | | Visible to project members only |
| `is_resolved` | `boolean` | ✓ | `NULL` when the note isn't resolvable |
| `diff_path` | `text` | ✓ | Diff comments only |
| `diff_line`, `diff_old_line` | `integer` | ✓ | Line in the new and the old version |
| `gitlab_created_at`, `gitlab_updated_at` | `timestamptz` | | |
| `raw_payload` | `jsonb` | | |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `gitlab_users` ✅

Profiles of the accounts that `*_username` columns refer to. Join on the
repository's `host` and `lower(username)`, which is unique per host.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `host`, `gitlab_id` | `text`, `bigint` | | Primary key |
| `username`, `name` | `text` | | |
| `state` | `text` | | `active`, `blocked`, … |
| `is_bot` | `boolean` | | |
| `public_email`, `location`, `organization`, `job_title` | `text` | ✓ | |
| `gitlab_created_at` | `timestamptz` | ✓ | |
| `raw_payload` | `jsonb` | | |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `gitlab_pending_users` ✅, `gitlab_missing_users` ✅

Work tables of the profile jobs, like GitHub's: usernames awaiting lookup, by
`(collection_id, host, username_lower)` with `enqueued_at`, and usernames
without a readable account, by `(host, username_lower)` with `checked_at`.

---

## Jira

Migration: `00006_jira.sql`. Jira is a standalone source, mined from Jira
Cloud's REST API (v3). A lab may mine several sites, so every table is scoped
by `site_id`. Jira's own IDs are numeric strings, stored as `text` in
`jira_id`. People are referenced by `*_account_id`.

- **Rich text** (Atlassian Document Format) is stored twice: as `*_adf`
  (`jsonb`, lossless) and as `*_text` (plain text, for analysis: text,
  mentions, emoji and links, one line per block, tab-separated table cells).
- **`raw_payload`** is the object as Jira returned it. For issues it holds
  every field, custom fields included (story points, …), minus the comments
  and worklogs, which have their own tables. Checklists, which come from
  marketplace apps rather than Jira itself, get no table of their own: a
  checklist kept in a custom field is in `raw_payload`.
- **Mutable rows** with a Jira update time (issues, comments, worklogs) follow
  the usual `jira_updated_at` guard. Projects, sprints and users have none, so
  the latest snapshot wins. Links, an issue's sprints and (with `commits`)
  an issue's commits are replaced with the set its latest snapshot lists:
  they are only written or removed while that snapshot's `jira_updated_at`
  is the stored one, so an older snapshot can't restore a removed one.

### `jira_sites` ✅

| Column | Type | Description |
|---|---|---|
| `id` | `bigserial` | Primary key |
| `base_url` | `text` | `https://<host>`, lower-case, without a path; unique |
| `created_at` | `timestamptz` | When a collection first named the site |

### `jira_projects` ✅

| Column | Type | Null | Description |
|---|---|:-:|---|
| `site_id`, `jira_id` | | | Primary key |
| `key` | `text` | | e.g. `PROJ` |
| `name` | `text` | | |
| `description` | `text` | ✓ | Plain text (projects don't use ADF) |
| `project_type` | `text` | ✓ | `software`, `business`, `service_desk` |
| `is_team_managed` | `boolean` | | Team-managed ("simplified") vs company-managed |
| `lead_account_id` | `text` | ✓ | |
| `raw_payload`, `first_mined_at`, `last_mined_at` | | | |

### `jira_issues` ✅

| Column | Type | Null | Description |
|---|---|:-:|---|
| `site_id`, `jira_id` | | | Primary key |
| `key` | `text` | | e.g. `PROJ-123`. Indexed but not unique: a moved issue changes key, and a stale row may still hold the old one |
| `project_jira_id` | `text` | | |
| `issue_type_name` | `text` | | e.g. `Bug`, `Story`, `Epic` |
| `is_subtask` | `boolean` | | |
| `parent_jira_id` | `text` | ✓ | Parent issue of sub-tasks and epic children |
| `summary` | `text` | | |
| `description_adf`, `description_text` | `jsonb`, `text` | ✓ | |
| `status_name` | `text` | | |
| `status_category` | `text` | ✓ | `new`, `indeterminate`, `done` |
| `priority_name`, `resolution_name` | `text` | ✓ | |
| `creator_account_id`, `reporter_account_id`, `assignee_account_id` | `text` | ✓ | |
| `label_names`, `component_names`, `fix_version_names` | `text[]` | | |
| `due_date` | `date` | ✓ | |
| `original_estimate_seconds`, `remaining_estimate_seconds`, `time_spent_seconds` | `bigint` | ✓ | |
| `comment_count`, `vote_count`, `watch_count` | `integer` | | As Jira reports them |
| `jira_created_at`, `jira_updated_at` | `timestamptz` | | |
| `jira_resolved_at` | `timestamptz` | ✓ | |
| `raw_payload`, `first_mined_at`, `last_mined_at` | | | |

### `jira_issue_comments` ✅

| Column | Type | Null | Description |
|---|---|:-:|---|
| `site_id`, `jira_id` | | | Primary key |
| `issue_jira_id` | `text` | | |
| `author_account_id`, `update_author_account_id` | `text` | ✓ | |
| `body_adf`, `body_text` | `jsonb`, `text` | ✓ | |
| `jira_created_at`, `jira_updated_at` | `timestamptz` | | |
| `raw_payload`, `first_mined_at`, `last_mined_at` | | | |

### `jira_issue_changes` and `jira_issue_change_items` ✅

The issue changelog. Each change, made by one author at one time, has one or
more items, one per field changed. Changes are immutable (`first_mined_at`
only).

`jira_issue_changes`: (`site_id`, `jira_id`) as the primary key,
`issue_jira_id`, `author_account_id` (nullable: automation),
`jira_created_at`, `first_mined_at`.

`jira_issue_change_items`:

| Column | Type | Null | Description |
|---|---|:-:|---|
| `site_id`, `change_jira_id`, `position` | | | Primary key; `position` is the item's index in the change |
| `field_name` | `text` | | e.g. `status`, `assignee`, `Sprint` |
| `field_id` | `text` | ✓ | e.g. `status`, `customfield_10020` |
| `field_type` | `text` | ✓ | `jira` or `custom` |
| `from_value`, `to_value` | `text` | ✓ | Raw values (IDs) |
| `from_display`, `to_display` | `text` | ✓ | Human-readable values (Jira's `fromString`/`toString`) |

### `jira_issue_links` ✅

| Column | Type | Description |
|---|---|---|
| `site_id`, `jira_id` | | Primary key; both linked issues list the link under this ID |
| `link_type_name` | `text` | e.g. `Blocks`, `Duplicate`, `Relates` |
| `outward_issue_jira_id` | `text` | The issue that e.g. *blocks* |
| `inward_issue_jira_id` | `text` | The issue that *is blocked by* |
| `first_mined_at`, `last_mined_at` | `timestamptz` | |

### `jira_sprints` and `jira_issue_sprints` ✅

Sprints are taken from the issues' sprint fields, so only sprints that a mined
issue is or was in are stored.

`jira_sprints`:

| Column | Type | Null | Description |
|---|---|:-:|---|
| `site_id`, `jira_id` | | | Primary key |
| `board_jira_id` | `text` | ✓ | |
| `name`, `state` | `text` | | State: `future`, `active`, `closed` |
| `goal` | `text` | ✓ | |
| `jira_starts_at`, `jira_ends_at` | `timestamptz` | ✓ | Planned dates |
| `jira_completed_at` | `timestamptz` | ✓ | |
| `raw_payload`, `first_mined_at`, `last_mined_at` | | | |

`jira_issue_sprints`: (`site_id`, `issue_jira_id`, `sprint_jira_id`) as the
primary key, plus `first_mined_at`.

### `jira_worklogs` ✅

| Column | Type | Null | Description |
|---|---|:-:|---|
| `site_id`, `jira_id` | | | Primary key |
| `issue_jira_id` | `text` | | |
| `author_account_id` | `text` | ✓ | |
| `time_spent_seconds` | `bigint` | | |
| `comment_text` | `text` | ✓ | Plain text of the ADF comment |
| `jira_started_at`, `jira_created_at`, `jira_updated_at` | `timestamptz` | | |
| `raw_payload`, `first_mined_at`, `last_mined_at` | | | |

### `jira_issue_commits` ✅

Commits linked to issues through Jira's development panel, mined only with
`commits: true`. An issue's set is replaced each time it is mined, and
cleared when its development field shows no commits. This table bridges Jira and git data: join `sha` to
`commits.sha`, and `repository_url` to `repositories.url` (the
`issue-commits` dataset computes that `repository_id`, so a repository
registered after mining still matches).

| Column | Type | Description |
|---|---|---|
| `site_id`, `issue_jira_id`, `sha`, `repository_url` | | Primary key (a commit can be in several repositories, e.g. forks) |
| `repository_url` | `text` | As Jira reports it, normalised like `repositories.url`: lower-case host, no `.git` or trailing slash |
| `first_mined_at` | `timestamptz` | |

### `jira_users` ✅

Users as embedded in the mined data (issues, comments, changelogs, worklogs);
there are no separate profile requests. Embedded objects don't all carry every
field, so a known value is never replaced by `NULL`.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `site_id`, `account_id` | | | Primary key |
| `display_name` | `text` | ✓ | |
| `email_address` | `text` | ✓ | Usually hidden by privacy settings |
| `account_type` | `text` | ✓ | `atlassian`, `app`, `customer` |
| `time_zone` | `text` | ✓ | |
| `is_active` | `boolean` | ✓ | |
| `raw_payload`, `first_mined_at`, `last_mined_at` | | | |

---

## Stack Overflow

Migration: `00007_stackoverflow.sql`. Stack Overflow is a standalone source,
mined from the Stack Exchange API (v2.3) by tag. Post and user IDs are
numeric and stored as `stackoverflow_id`. Only the `stackoverflow` site is
supported; supporting other Stack Exchange sites would add a `site` column to
every key.

- **Text** is stored as the API returns it with an unsafe filter: titles and
  `body_markdown` as written, `body_html` as rendered HTML.
- **Snapshots.** Stack Overflow has no update time, and comments, votes and
  deleted or accepted answers don't change a question's last activity. A
  question with everything under it is therefore one snapshot, ordered by
  `(stackoverflow_last_activity_at, last_mined_at)`, where `last_mined_at` is
  when the snapshot was requested (on questions, answers and comments).
  A question snapshot older than the stored one is ignored entirely; when it
  is stored, its answers and comments are written and those it no longer
  lists, which were deleted, are removed. Tags and users take the latest
  snapshot.
- **Users** are filled from the user cards embedded in posts (a few fields)
  and, with `users: true`, from full profiles. Deleted users have no ID, so
  their posts' `owner_stackoverflow_id` is `NULL`. Removing a tag's data
  deletes the users no remaining post refers to; the owner and reply-target
  indexes serve that check.

### `stackoverflow_questions` ✅

| Column | Type | Null | Description |
|---|---|:-:|---|
| `stackoverflow_id` | `bigint` | | Primary key (question ID) |
| `owner_stackoverflow_id` | `bigint` | ✓ | Asking user; `NULL` for deleted users. Indexed |
| `title` | `text` | | |
| `body_html`, `body_markdown` | `text` | | |
| `link` | `text` | | |
| `tag_names` | `text[]` | | GIN-indexed, for filtering by tag |
| `score`, `up_vote_count`, `down_vote_count`, `view_count`, `favorite_count` | `integer` | | `favorite_count` counts bookmarks |
| `answer_count`, `comment_count` | `integer` | | |
| `is_answered` | `boolean` | | |
| `accepted_answer_stackoverflow_id` | `bigint` | ✓ | |
| `closed_reason` | `text` | ✓ | e.g. `Duplicate` |
| `content_license` | `text` | ✓ | e.g. `CC BY-SA 4.0` |
| `stackoverflow_created_at`, `stackoverflow_last_activity_at` | `timestamptz` | | |
| `stackoverflow_last_edited_at`, `stackoverflow_closed_at` | `timestamptz` | ✓ | |
| `raw_payload`, `first_mined_at`, `last_mined_at` | | | `raw_payload` is the question minus its answers and comments |

### `stackoverflow_answers` ✅

| Column | Type | Null | Description |
|---|---|:-:|---|
| `stackoverflow_id` | `bigint` | | Primary key (answer ID) |
| `question_stackoverflow_id` | `bigint` | | Indexed |
| `owner_stackoverflow_id` | `bigint` | ✓ | Indexed |
| `body_html`, `body_markdown` | `text` | | |
| `link` | `text` | | |
| `score`, `up_vote_count`, `down_vote_count`, `comment_count` | `integer` | | |
| `is_accepted` | `boolean` | | |
| `content_license` | `text` | ✓ | |
| `stackoverflow_created_at`, `stackoverflow_last_activity_at` | `timestamptz` | | |
| `stackoverflow_last_edited_at` | `timestamptz` | ✓ | |
| `raw_payload`, `first_mined_at`, `last_mined_at` | | | `raw_payload` is the answer minus its comments |

### `stackoverflow_comments` ✅

| Column | Type | Null | Description |
|---|---|:-:|---|
| `stackoverflow_id` | `bigint` | | Primary key (comment ID) |
| `question_stackoverflow_id` | `bigint` | | The question the comment is under, also for comments on its answers. Indexed |
| `post_type` | `text` | | `question` or `answer` |
| `post_stackoverflow_id` | `bigint` | | The commented post. Indexed |
| `owner_stackoverflow_id`, `reply_to_stackoverflow_id` | `bigint` | ✓ | Each indexed |
| `body_html`, `body_markdown` | `text` | | |
| `score` | `integer` | | |
| `is_edited` | `boolean` | | |
| `content_license` | `text` | ✓ | |
| `stackoverflow_created_at` | `timestamptz` | | |
| `raw_payload`, `first_mined_at`, `last_mined_at` | | | |

### `stackoverflow_tags` ✅

The tags collections were run for (questions' other tags are only in
`tag_names`).

| Column | Type | Null | Description |
|---|---|:-:|---|
| `name` | `text` | | Primary key |
| `question_count` | `integer` | | |
| `has_synonyms`, `is_moderator_only`, `is_required` | `boolean` | | |
| `synonym_names` | `text[]` | | Tags that are redirected to this one |
| `stackoverflow_last_activity_at` | `timestamptz` | ✓ | |
| `first_mined_at`, `last_mined_at` | `timestamptz` | | |

### `stackoverflow_users` ✅

A row is created from the first user card seen. Cards set `network_account_id`,
`display_name`, `user_type`, `profile_url`, `reputation` and `accept_rate`, and
never clear the other columns; with `users: true` the full profile fills the
rest (it only updates an existing row). A `NULL` `stackoverflow_created_at` means the profile wasn't fetched.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `stackoverflow_id` | `bigint` | | Primary key (site user ID) |
| `network_account_id` | `bigint` | ✓ | Stack Exchange network-wide account |
| `display_name` | `text` | ✓ | |
| `user_type` | `text` | | `registered`, `unregistered`, `moderator`, `team_admin` |
| `location`, `website_url`, `profile_url`, `about_me` | `text` | ✓ | `about_me` is HTML |
| `reputation`, `accept_rate` | `integer` | ✓ | |
| `question_count`, `answer_count`, `view_count`, `up_vote_count`, `down_vote_count` | `integer` | ✓ | Profile only |
| `gold_badge_count`, `silver_badge_count`, `bronze_badge_count` | `integer` | ✓ | Profile only |
| `is_employee` | `boolean` | ✓ | Profile only |
| `stackoverflow_created_at`, `stackoverflow_last_accessed_at`, `stackoverflow_last_modified_at` | `timestamptz` | ✓ | Profile only |
| `profile_checked_at` | `timestamptz` | ✓ | When a full profile lookup was last attempted (7-day negative cache for deleted users) |
| `raw_payload`, `first_mined_at`, `last_mined_at` | | | `raw_payload` is the profile, or the latest card until the profile is fetched |

### `stackoverflow_pending_users` ✅

Migration: `00007_stackoverflow.sql`. Per-collection deduplicated queue of user
IDs awaiting full profile lookup, claimed atomically in 100-user batches and
flushed when idle by `stackoverflow.drain_users`.

| Column | Type | Null | Description |
|---|---|:-:|---|
| `collection_id` | `bigint` | | Owning collection ID (`0` outside a collection); part of the primary key |
| `stackoverflow_id` | `bigint` | | Part of the primary key |
| `enqueued_at` | `timestamptz` | | When first queued |

---

## Tables managed by libraries

These tables exist in the same database but are created and owned by
libraries. Never alter them in app migrations.

| Tables | Owner | Notes |
|---|---|---|
| `river_*` (`river_job`, `river_queue`, `river_leader`, `river_migration`, …) | River | The job queue. Created by `raisectl migrate up` before the app migrations. Collection jobs carry `{"collection_id": N}` in `river_job.metadata`. Completed jobs are deleted by River after a retention period. |
| `sessions` | scs | See [Accounts and access](#accounts-and-access). |
| `goose_db_version` | goose | Which app migrations have been applied. |

---

## Example queries

Commits per month in a repository:

```sql
SELECT date_trunc('month', c.committed_at) AS month, count(*) AS commits
FROM repository_commits rc
JOIN commits c ON c.sha = rc.sha
JOIN repositories r ON r.id = rc.repository_id
WHERE r.url = 'https://github.com/spf13/cobra'
GROUP BY 1 ORDER BY 1;
```

Files most often changed, with renames followed to their current path:

```sql
SELECT f.path, count(*) AS times_changed, sum(f.lines_added + f.lines_deleted) AS churn
FROM repository_commits rc
JOIN commit_files f ON f.sha = rc.sha
WHERE rc.repository_id = 1 AND f.change_type <> 'deleted'
GROUP BY f.path ORDER BY times_changed DESC LIMIT 20;
```

Commits whose diffs add a call to a function (with `diffs: true` mined):

```sql
SELECT d.sha, d.path
FROM repository_commits rc
JOIN commit_file_diffs d ON d.sha = rc.sha
WHERE rc.repository_id = 1 AND d.diff ~ '(?n)^\+.*MarkFlagRequired\(';
```

Time to close GitHub issues (excluding pull requests). Note the platform
timestamps, not the mining timestamps:

```sql
SELECT number, title,
       github_closed_at - github_created_at AS time_to_close
FROM github_issues
WHERE repository_id = 1 AND NOT is_pull_request AND github_closed_at IS NOT NULL
ORDER BY time_to_close DESC;
```

Commits per GitHub account, with how many came through a pull request:

```sql
SELECT g.author_login, count(*) AS commits,
       count(*) FILTER (WHERE EXISTS (
           SELECT 1 FROM github_commit_pull_requests p
           WHERE p.repository_id = rc.repository_id AND p.sha = rc.sha)) AS via_pull_request
FROM repository_commits rc
JOIN github_commits g ON g.sha = rc.sha
WHERE rc.repository_id = 1 AND g.author_login IS NOT NULL
GROUP BY g.author_login ORDER BY commits DESC;
```

Time from opening a merged pull request to its first approval:

```sql
SELECT p.number, min(r.github_submitted_at) - p.github_created_at AS time_to_first_approval
FROM github_pull_requests p
JOIN github_pull_request_reviews r
  ON r.repository_id = p.repository_id AND r.pull_request_number = p.number AND r.state = 'approved'
WHERE p.repository_id = 1 AND p.is_merged
GROUP BY p.number, p.github_created_at
ORDER BY time_to_first_approval DESC;
```

Median days to resolve each type of Jira issue in a project, and how many
issues were reopened (moved out of a done status) at least once:

```sql
SELECT i.issue_type_name,
       percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM i.jira_resolved_at - i.jira_created_at) / 86400)
           AS median_days_to_resolve,
       count(*) FILTER (WHERE EXISTS (
           SELECT 1 FROM jira_issue_changes c
           JOIN jira_issue_change_items ci ON ci.site_id = c.site_id AND ci.change_jira_id = c.jira_id
           WHERE c.site_id = i.site_id AND c.issue_jira_id = i.jira_id
             AND ci.field_name = 'status' AND ci.from_display IN ('Done', 'Closed', 'Resolved'))) AS reopened
FROM jira_issues i
JOIN jira_projects p ON p.site_id = i.site_id AND p.jira_id = i.project_jira_id
WHERE p.key = 'PROJ'
GROUP BY i.issue_type_name;
```

Collection progress:

```sql
SELECT c.id, c.status, sum(p.jobs_expected) AS expected, sum(p.jobs_done) AS done, sum(p.jobs_failed) AS failed
FROM collections c LEFT JOIN collection_progress p ON p.collection_id = c.id
GROUP BY c.id ORDER BY c.id DESC;
```

---

## Changing the schema

1. **Follow the [naming conventions](#naming-conventions).** If the table is
   listed as 📝 planned here, start from that design.
2. **Change the migrations** in `internal/db/migrations/`. There is one
   migration per module (`00004_git.sql`, `00005_github.sql`, …), each with
   `-- +goose Up` and `-- +goose Down` sections. No production database exists
   yet, so edit the owning module's migration in place, or add one for a new
   module, numbered after the latest; then recreate your local database. Once
   a migration has been applied outside development, never edit it: add a new
   one instead.
3. **Add queries** to the owning package's `query.sql` and run
   `make generate`. Never edit the generated `sqlc/` code.
4. **Update this document** in the same change: move the table to ✅ with its
   migration file and the final columns, or edit the changed columns.
5. **Keep API field names equal to column names**, so the HTTP API, exports
   and SQL all use the same vocabulary.

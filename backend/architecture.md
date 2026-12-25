# Raise backend (Go): architecture

This describes Raise's backend. The database schema and its naming
conventions are described separately in [database.md](database.md). Raise is a data repository and
mining tool, deployed once per research lab. It mines large amounts of data from
software-engineering platforms (git repositories, GitHub, GitLab, Jira, Stack
Overflow) and stores it for analysis.

Design goals:

1. **Throughput through parallelism.** Mining is split into many small,
   independent jobs that run concurrently across workers and credentials.
2. **Idempotency.** Any job can run twice, crash halfway or be retried without
   corrupting data or duplicating rows.
3. **Platforms as vertical slices.** Each platform's client, credential test,
   jobs, storage and routes live together. Adding a platform doesn't touch the
   rest of the code.
4. **A thin API.** HTTP handlers validate input and enqueue jobs. Mining never
   happens in the request path.

---

## 1. Runtime overview

```
            ┌───────────┐  insert-only River client
 browser ──►│  cmd/api  │──────────────┐
 scripts ──►│  (huma)   │              ▼
            └───────────┘        ┌───────────┐       ┌──────────────────────┐
                                 │ Postgres  │◄─────►│ cmd/worker (River)   │
            ┌────────────┐       │ app data  │       │ queues: git, github, │
            │cmd/raisectl│──────►│ + River   │       │ gitlab, jira, stack- │
            └────────────┘       │ job queue │       │ overflow, default    │
          migrate / users / keys └───────────┘       └──────────┬───────────┘
                                                                │ git CLI
                                                     ┌──────────▼───────────┐
                                                     │ bare mirrors on disk │
                                                     │ (GIT_MIRROR_DIR)     │
                                                     └──────────────────────┘
```

| Binary | Role |
|---|---|
| `cmd/api` | HTTP API. Its River client only *inserts* jobs and never works them. |
| `cmd/worker` | Works jobs. `--queues git,github` limits a process to a subset of queues, so git mining can run on the host that has the mirror volume. |
| `cmd/raisectl` | Operations CLI: `migrate up\|down\|status`, `user create\|reset-password`, `keygen`. |

**Postgres is the only infrastructure dependency.** River stores jobs in the
same database as the application data. The main benefit is **transactional
enqueue**: a job's data and the jobs it fans out to are committed in the same
transaction. `pgxpool` is auto-sized (`max(32, configured_workers + 16)` for
`cmd/worker`, `max(16, 4*NumCPU)` for `cmd/api`, overridable via `DB_MAX_CONNS`),
River uses `FetchCooldown: 25ms`, and all platforms share a cloned
`http.Transport` with `MaxIdleConns: 256` and `MaxIdleConnsPerHost: 64`.

---

## 2. Code layout

```
backend/
├── cmd/{api,worker,raisectl}/   entry points: flags, signals, call into app
├── internal/
│   ├── app/                     composition root: config, wiring, no domain logic
│   │   ├── config.go            env configuration
│   │   ├── registry.go          builds all platforms (forges → git → sources)
│   │   ├── api.go               HTTP server wiring
│   │   └── worker.go            River workers, queues, middleware, periodic jobs
│   │
│   ├── access/                  roles, Principal, per-operation role metadata (leaf)
│   ├── apperr/                  sentinel errors: NotFound, Invalid, Conflict, … (leaf)
│   ├── httpapi/                 chi + huma setup, shared middleware, error mapping (leaf)
│   ├── jobkit/                  job conventions: Enqueuer, error mapping, progress, uniqueness (leaf)
│   ├── db/                      pgx pool, embedded goose migrations, River migrations
│   │   └── migrations/          single ordered set of SQL migrations (also the sqlc schema)
│   │
│   ├── auth/                    users, sessions (scs), API keys, role enforcement
│   ├── credential/              encrypted credential store, testing, leasing pool
│   ├── collection/              user-facing mining requests + progress + reconciler
│   │
│   └── platform/
│       ├── platform.go          contracts: Platform, Credentialed, Source, Lease(r), Deps
│       ├── dashboard.go         Dashboarder and the shared dashboard format (§9.1)
│       ├── dataset.go           DatasetProvider and the generic previews and exports (§9.2)
│       ├── registry.go
│       ├── git/                 base platform: repositories + local commit mining
│       ├── github/              forge: implements git.Enricher (reference implementation)
│       ├── gitlab/              forge: gitlab.com and self-managed instances (§5.5)
│       ├── jira/                source: issues of Jira Cloud projects (§4.4)
│       └── stackoverflow/       source: questions of Stack Overflow tags (§4.5)
├── sqlc.yaml                    one entry per package: <pkg>/query.sql → <pkg>/sqlc/
├── .golangci.yml                depguard rules enforcing §3
├── Dockerfile, .dockerignore, Makefile   (docker-compose.yaml and .env.example are at the repository root)
```

Every package that owns tables has a `query.sql` and a generated `sqlc/`
subpackage. Persistence is therefore owned by the package that owns the
concept, not by a central data layer. Migrations stay central because goose
needs a single linear history.

### 2.1 Tests

Each package keeps all its tests in **one file named after the package**,
next to the code: `internal/platform/github/github_test.go`,
`internal/credential/credential_test.go`, and so on.

- The file declares the package itself (`package github`, not
  `package github_test`), so tests can exercise unexported helpers such as the
  GraphQL-to-row mapping in `store.go`.
- Fixtures too large to inline (API payloads, sample repositories) go in a
  `testdata/` directory in the same package, loaded with
  `os.ReadFile("testdata/…")`. The Go toolchain ignores `testdata/`, so it is
  never compiled or embedded. Small fixtures may stay inline as constants.
- Group the file into sections by the source file under test (client, store,
  …), in the same order as §4.2.
- Don't create separate `tests/` packages or files like `tests.go`: Go only
  treats `_test.go` files as tests, and a separate package can't reach
  unexported code.

---

## 3. Dependency rules

```
cmd ──► app ──► auth, credential, collection, platform/*
                         │            │            │
                         ▼            ▼            ▼
                  platform (contracts)   access, apperr, httpapi, jobkit, db   (leaves)

platform/github ─┐
platform/gitlab ─┴──► platform/git          (forges build on git; never the reverse)
platform/jira, platform/stackoverflow       (standalone; import no other platform)
```

`.golangci.yml` (depguard) enforces these rules; run them with `make lint`.

- The leaves (`access`, `apperr`, `httpapi`, `jobkit`, `db`) import no domain
  package.
- `platform` (the contracts) imports no concrete platform.
- `platform/*` must not import `auth`, `credential`, `collection` or `app`. Platforms:
  - get credentials through the `platform.Leaser` interface;
  - get an enqueuer through `jobkit.Enqueuer`;
  - declare access rules through `access`.
- `platform/git` imports no other platform. It receives forges as `git.Enricher`
  values at wiring time. The interface is defined in `git`, the package that
  consumes it.
- Forges may import `platform/git` but not each other. Standalone sources import
  no other platform.
- Only `cmd/` imports `app`.

---

## 4. Platforms

### 4.1 Contracts

```go
type Platform interface {                // every platform
    ID() ID
    RegisterWorkers(*river.Workers)
    Queues() map[string]river.QueueConfig
    RegisterRoutes(huma.API)
}
type Credentialed interface {            // uses pooled API credentials
    Platform
    CredentialKinds() []CredentialKind   // drives the "add credential" form
    TestCredential(ctx, Credential) (TestResult, error)
}
type Source interface {                  // can start a collection itself
    Platform
    StartCollection(ctx, pgx.Tx, jobkit.Enqueuer, params json.RawMessage) error
}
type Dashboarder interface {             // has an overview dashboard (§9.1)
    Platform
    Dashboard(ctx, DashboardFilter) (Dashboard, error)
    DashboardGraphs(ctx, GraphFilter) (DashboardGraphs, error)
    DashboardDateRange(ctx, DashboardFilter) (DashboardDateRange, error)
}
type DatasetProvider interface {         // tables to preview and export (§9.2)
    Platform
    Datasets() []Dataset
}
type Hosted interface {                  // hosts repositories (forges); lets clients map a URL to its platform
    Platform
    Hosts() []string
}
type Scheduler interface {               // periodic housekeeping, scheduled by the worker
    Platform
    PeriodicJobs() []*river.PeriodicJob
}
// platform/git
type Enricher interface {                // forges
    Platform
    MatchRemote(host, path string) (RepoRef, bool)
    CloneAuth(ctx, Repository, RepoRef) (*CloneAuth, error)      // a credential of the repository's own host
    StartEnrichment(ctx, pgx.Tx, jobkit.Enqueuer, Repository, RepoRef, EnrichRequest) error
    OnCommitsMined(Repository, RepoRef, EnrichRequest, shas []string) []river.InsertManyParams
    RepositoryData(ctx, repoID) ([]DataPart, error)              // what it mined, part by part (platform.DataPart)
    DeleteRepositoryData(ctx, pgx.Tx, repoID, key string) error  // remove one part
}
```

Capabilities are optional interfaces, checked with type assertions:

| Platform | Platform | Credentialed | Source | git.Enricher, Hosted | Dashboarder | DatasetProvider | Scheduler |
|---|:-:|:-:|:-:|:-:|:-:|:-:|:-:|
| git | ✓ | | ✓ | | ✓ | ✓ | ✓ |
| github | ✓ | ✓ | | ✓ | ✓ | ✓ | |
| gitlab | ✓ | ✓ | | ✓ | ✓ | ✓ | |
| jira | ✓ | ✓ | ✓ | | ✓ | ✓ | |
| stackoverflow | ✓ | ✓ | ✓ | | ✓ | ✓ | |

### 4.2 Package shape

Each platform package follows the same file layout. `platform/github` is the
reference implementation:

| File | Contents |
|---|---|
| `platform.go` | `ID`, `Config`, `New(deps, cfg)`, queues, worker registration |
| `client.go` | typed API client: leases a credential per request, reports quota, maps HTTP errors |
| `queries.go` | (GraphQL platforms) query documents and page sizes |
| `credential.go` | `CredentialKinds` and `TestCredential` |
| `enricher.go` | (forges) the `git.Enricher` implementation |
| `jobs.go` | `JobArgs` types: `Kind()`, `InsertOpts()` (queue, uniqueness) |
| `workers.go` | `river.Worker` implementations |
| `store.go` | mapping API payloads to upserts |
| `handlers.go` | lookup and export operations |
| `dashboard.go` | the `platform.Dashboarder` implementation (§9.1) |
| `datasets.go` | the `platform.DatasetProvider` implementation: the platform's tables as previews and exports (§9.2) |
| `query.sql`, `sqlc/` | the platform's queries and generated code |
| `<name>_test.go`, `testdata/` | the package's tests and their fixtures (see §2.1) |

### 4.3 Adding a platform

1. Create `internal/platform/<name>/` with the files above, implementing
   `Credentialed` and either `Source` or `git.Enricher`.
2. Add a migration for its tables, and an entry in `sqlc.yaml`. Then run
   `make generate`.
3. Construct it in `app/registry.go`.
4. Add its import rules to `.golangci.yml`.

### 4.4 Jira

Jira is a standalone source: a collection names a Jira Cloud site and project
keys (`CollectParams` in `platform/jira/platform.go`), and mines their issues
with comments, changelogs, worklogs, links, sprints and, on request
(`commits: true`), the commits linked through the development panel. Columns
are in [database.md](database.md#jira).

```
POST /api/collections {platform:"jira", parameters:{site, projects, issue_types?, created_since?,
                                                    created_until?, since?, commits?}}
 └─ jira.plan_project × project     pins a credential; project row, custom field IDs, oldest issue in scope
     └─ jira.list_issues × year      POST /search/jql: 5,000 IDs per page, chained by page token (single window on since)
         ├─ jira.fetch_issues × N    POST /issue/bulkfetch: 100 issues with all fields
         │   ├─ jira.fetch_changelogs       POST /changelog/bulkfetch, chained by page token
         │   ├─ jira.fetch_issue_page       comments/worklogs past the first page, chained by actual returned count
         │   └─ jira.fetch_issue_commits    dev-status detail per integration (reuses non-stale cached summary, else /summary)
         └─ jira.list_issues{next page token}
```

- **Search is cursor-based.** Jira removed offset search (`/search`); the
  enhanced search pages with tokens, like GitHub's cursors, so listing is
  sequential and fetching parallel (§5.3). On full runs, `plan_project` splits
  the creation range into one listing chain per year, which lists long histories
  in parallel and keeps chains short (page tokens expire after 7 days); the last
  window is open, so issues created after planning are listed too. Incremental
  runs (`since` set) use a single listing window to avoid empty historical-year
  requests.
- **JQL dates are in the account's time zone**, which we don't know. Listings
  ask for a day more on each side (`jqlSlack`) and filter by the exact bounds
  themselves (`pageInWindow`).
- **Custom fields differ per site.** `plan_project` reads `/field` (cached for
  15 minutes per `(site_url, credential_id)`) and passes the sprint and
  development field IDs down in the job args.
- **Nested data.** A bulk fetch with all fields includes the first page of
  comments and worklogs with their totals; remaining pages chain via
  `fetch_issue_page` off the actual returned count (`startAt + len < total`) so
  clamped `maxResults` never causes silent gaps. Changelogs aren't in it (`expand=changelog` only
  returns recent entries), so each batch gets a `fetch_changelogs` job.
  Users are stored from the objects embedded in the data; there are no
  profile requests.
- **Development-panel commits** come from the internal `dev-status` API,
  which Atlassian doesn't document and changes without notice (GitHub's
  `applicationType` changed in 2026). When the issue's development custom field
  contains a non-stale `cachedValue.summary.repository.byInstanceType`, its
  `applicationType` keys are passed directly to `fetch_issue_commits` to skip
  `/summary`; stale or unparsed fields fall back to `/summary`. Issues whose
  development field shows no repository data get no request, and their stored
  commits are cleared. It is opt-in.
- **Snapshots and relationships.** Issues, comments and worklogs are only
  overwritten by a newer `updated` time. Links and sprint memberships are
  written, deleted (when the snapshot no longer lists them) and commit sets
  cleared only while the issue's stored snapshot is the one that lists them,
  so a late job with an older snapshot can't bring back what a newer one
  removed (`query.sql`).
- **No silent gaps.** A 404 from search, bulk fetch, changelogs or `/field`
  is an error to retry, not an empty page; issues a bulk fetch can't return
  (`issueErrors`) are stored as a permanent job error after the rest, so the
  collection ends `partial` and names them. Only per-issue resources (comment
  and worklog pages, dev-status) skip a 404, since the issue was deleted.
- **Allowed hosts.** Pooled tokens are sent only to `JIRA_HOSTS`
  (`*.atlassian.net` by default, so any Jira Cloud site works without
  setup). Collections, credential tests and every request check it, so a
  user can't point a collection at a server that would collect the tokens
  (`AllowedHost` in `client.go`).
- **One credential per project.** An Atlassian API token belongs to the
  account and works on every site it can open; the credential's `base_url`
  is only where it is tested. Accounts can see different projects and
  issues, so `plan_project` pins the first pooled credential (by ID) that
  can read the project, and every job below it uses only that one
  (`Site.CredentialID`, leased with `LeaseID`). If none can read it, the
  project fails permanently; if one that might is rate limited, the plan
  snoozes. Jira limits API-token traffic per site and endpoint in per-second
  bursts, so the quota scope is the site's host: a 429 marks the pinned
  credential exhausted there until `Retry-After` and its jobs snooze. A
  pinned credential that becomes invalid cancels the rest of the project's
  jobs (`partial`); re-running the collection pins another.
- **Reads** go through the dashboard (§9.1) and the datasets (§9.2); the
  only Jira-specific endpoints remove data.
- **Removing data**, as §5.4 does for repositories (`handlers.go`): admins
  delete a site (every Jira table cascades from it), a project, or one part
  of a project (`GET /api/jira/sites/{site_id}/projects/{jira_id}/data`
  lists them as `platform.DataPart`s). Rows nested in issues find their
  project through their issue, so removing `issues` removes every other
  part first. Links and sprints can span projects: a removal keeps those
  an issue of another project also has (`shared_count`), and deletes only
  sprints no issue is in any more. Users belong to the site and stay until
  it is deleted. Jobs below `plan_project` name issues, not their project,
  so all three refuse with 409 while any job whose args contain the site's
  `site_id` is unfinished. That check and the deletion run in one
  transaction holding the site's advisory lock exclusively
  (`jobkit.LockScope`), which `StartCollection` takes shared before it
  upserts the site, so a collection can't enqueue jobs between the check and
  the deletion. The lock is keyed by the site's URL, which a collection
  knows before it has the site's ID, so both sides lock in the same order.

### 4.5 Stack Overflow

Stack Overflow is a standalone source: a collection names tags
(`CollectParams` in `platform/stackoverflow/platform.go`) and mines their
questions, each with all its answers and comments, plus the users they
refer to. Columns are in [database.md](database.md#stack-overflow).

```
POST /api/collections {platform:"stackoverflow", parameters:{tags, created_since?, created_until?,
                                                             since?, users?}}
 └─ stackoverflow.plan_tag × tag        /tags/{tag}/info (with synonyms); oldest question in scope
     └─ stackoverflow.list_questions × year   /questions: 100 questions with answers and comments
         ├─ stackoverflow.fetch_users × N     /users/{ids}: profiles not fetched yet (users: true)
         └─ stackoverflow.list_questions{after: last question's sort value}
```

- **One request per page, nested data included.** A filter that includes
  `question.answers`, `question.comments` and `answer.comments` returns them
  completely (checked against questions with 36 answers and 30 comments on
  one answer), so 100 questions with everything under them cost one request
  from the 10,000-a-day quota. The filters are created once and baked in as
  constants (`client.go`), as Stack Exchange recommends; their includes are
  listed next to them. A new field means a new filter from `/filters/create`.
- **Keyset paging.** Page numbers shift when questions are deleted (or, sorted
  by activity, bumped) during a listing, which skips questions. Each page
  instead starts at the previous page's last value of the sort field
  (`min`, inclusive; the boundary second is read twice and the upserts
  converge). Full runs sort by creation; `since` runs sort by activity from
  `since`, where a bumped question moves past the cursor and is listed
  again rather than lost. Lower bounds (`created_since`, `since`) are
  rounded up to whole seconds and `created_until` (exclusive) too, which is
  exact because Stack Exchange dates are whole seconds (`ceilUnix`). Should more than a page of questions share one
  second, the job pages by number within it (`nextPage`). `total` costs as
  much as the items, so the listing isn't fanned out from a count; instead
  `plan_tag` splits the creation range into one chain per year on full runs,
  and uses a single window on incremental (`since`) runs, like Jira.
- **What `since` catches.** Only what bumps a question's last activity
  ([meta](https://meta.stackexchange.com/questions/48578)): new answers,
  edits of the question or its answers, bounties, reopening and Community
  bumps. Such a question is re-fetched with everything under it. Comments
  (new, edited or deleted), votes, deleted or accepted answers and closing
  don't bump it, so an incremental run misses them; a run without `since`
  picks them up. Collecting new comments incrementally was considered:
  `/questions/{ids}/comments` and `/answers/{ids}/comments` with `fromdate`
  cost a request per 100 stored posts on every run, however little changed,
  and the site-wide `/comments` can't filter by tag and grows with the
  period (thousands of comments a day). Neither sees edits or deletions, so
  neither makes `since` complete; it stays bump-based (§12).
- **Out-of-order snapshots.** Pages of the same question can be stored out
  of order (two tags, retries). A question snapshot is stored only if it
  isn't older than the stored one, by last activity and then by when it was
  requested (`last_mined_at`, taken before the request); `UpsertQuestion`
  returns no row otherwise, and only stored snapshots write their answers
  and comments and delete the ones they no longer list (`batch.write`).
  The stored question's row stays locked until commit, so a concurrent newer
  snapshot waits for it.
- **Credentials in URLs.** The key and access token can only go in the
  query string, and Go's transport errors quote the whole URL; job errors
  are stored and served (§6.3). Errors from building or sending a request
  replace the URL with the path and scrub any remaining key or token
  (`redactError`), in mining and credential tests alike.
- **Throttles.** An in-process token-bucket pacer (20 req/s, burst 5) keeps
  traffic comfortably below Stack Exchange's 30 req/s IP ban threshold.
  Responses may carry `backoff`, after which the same method must not be called
  for that many seconds: the client keeps a per-method deadline (per worker
  process) and jobs snooze for the exact `backoff` duration (`Exact: true`, no
  random jitter). A `throttle_violation` (the daily quota or a request rate)
  marks the key exhausted until the time in its message; keys without an access
  token share the IP's quota, so rotating doesn't help. Rejected keys and tokens
  are invalidated and the request moves to the next key.
- **Users follow the data.** User cards embedded in posts are stored as they
  are seen. With `users: true`, each page records unseen user IDs in
  `stackoverflow_pending_users`, claims full 100-user batches into
  `fetch_users` immediately, and schedules a singleton `drain_users` job to
  flush any partial remainder. A profile only updates its user's row: a user
  removed (with its last post) while the fetch was queued isn't recreated.
  Deleted users missing from `/users/{ids}` have `profile_checked_at` updated
  so they are skipped for 7 days.
- **Reads** go through the dashboard (§9.1) and the datasets (§9.2); the
  only Stack Overflow-specific endpoints remove data.
- **Removing data**, as for Jira projects (`handlers.go`): admins delete a
  tag or one of its parts (`GET /api/stackoverflow/tags/{tag}/data`):
  `questions`, which removes their answers and comments too, `answers`
  (with the comments on them) and `comments`. A question can carry several
  tags, so a removal keeps the questions that also have another collected
  tag (`shared_count`), with everything under them, for that tag.
  Collections of other tags keep running, so a removal locks the tag's
  unshared questions, then rechecks them in a new statement: a question a
  collection made shared meanwhile is kept, even for a tag collected after
  the removal started. The rows under a question are deleted by question ID
  while it is locked; a collection writes them only after locking the
  question. Users belong to posts, not to a tag: the deletes return the users
  the removed rows referred to, and only those that no remaining post refers
  to (owner or comment reply target) are deleted, again locked first and
  checked in a new statement. Owner and reply-target indexes keep the check
  to a few index probes per user. Removals lock questions then users, while
  collections lock users then questions, so the two can deadlock; a removal
  that loses is retried (a collection's job is retried by River). Removals
  refuse with 409 while any job whose args contain the tag is unfinished
  (`plan_tag`, `list_questions`; `fetch_users` only updates users that still
  exist). The check and the deletion hold the tag's advisory lock
  exclusively, which `StartCollection` takes shared for each tag (in sorted order). Whether a
  question is shared depends on which other tags exist, so deletions also
  hold one platform-wide lock exclusively: two tags deleted at once could
  otherwise each keep a question for the other.

---

## 5. Git and repositories

The **repository** is the central concept for git-based data. Commit history is
mined **locally** from a bare mirror. Forges attached to
the repository then **enrich** it with platform data.

### 5.1 Data model

Summary only; column-level detail is in [database.md](database.md).

| Table | Owner | Notes |
|---|---|---|
| `repositories` | git | canonical `https://host/path` URL (normalised from https/ssh/scp forms) |
| `repository_remotes` | git | forges hosting the repo, filled by `MatchRemote` at registration |
| `commits` | git | keyed by **SHA only**: content-addressed and shared between forks |
| `repository_commits` | git | which repositories contain which commits |
| `commit_files` | git | per-file `change_type` (added, renamed, …), previous path, similarity, lines added/deleted (NULL = binary) |
| `commit_file_diffs` | git | each commit file's diff hunks, mined only with `diffs: true` |
| `repository_refs` | git | branch and tag tips seen at the last plan |
| `github_*`, `gitlab_*` | forge | keyed by `repository_id` (+ `sha` for commit enrichment) |

Forges **never write to git's tables.** Analyses join the core tables with the
forge tables.

### 5.2 Mining pipeline

```
POST /api/collections {platform:"git", parameters:{url|urls|repository_id|repository_ids, commits:true,
                                                   enrich:{github:{resources:["issues"]}}}}
 for each repository (deduplicated, at most 1,000 per collection):
 ├─ git.sync_mirror{repo, enrich}       unique while in flight; clone or fetch under an advisory lock
 │   └─ git.plan_commits{repo, enrich}  rev-list --branches --tags, minus commits already in repository_commits
 │       └─ git.mine_commit_batch{repo, shas[≤500], enrich} × N    (parallel)
 │            ├─ upsert commits, commit_files, repository_commits   (ON CONFLICT DO NOTHING)
 │            ├─ git.mine_diff_batch{repo, shas[≤100]} × N         (when diffs: true)
 │            └─ forge.OnCommitsMined(..., enrich[forge], ...) → enqueued in the same transaction
 │                 └─ github.fetch_commits{repo, shas[≤50]} × N    (when enrich.github has "commits")
 └─ github.list_issues{repo, cursor}    runs in parallel with git; no dependency on it
     ├─ github.fetch_issues{repo, node_ids[≤25]} × N        (parallel)
     │   └─ github.fetch_connection{node_id, cursor}        only for overflowing comments/timelines
     └─ github.list_issues{repo, next cursor}               chained until the last page
```

Pull requests follow the same shape as issues. Releases are stored by the
listing job itself, which fans out their assets (§5.3).

GitHub's side of the pipeline is described in §5.3.

Implementation details:

- **Mining uses the git CLI, not go-git**, because go-git is much slower on
  large histories. Each batch runs a single
  `git log --no-walk=unsorted --stdin -z --raw --numstat --find-renames --diff-merges=off`
  call with a custom format. Its output is streamed into `ParseLog`
  (`logparse.go`), which is tested (in `git_test.go`) against a real
  repository with renames, binaries and merges.
- **Mirrors** fetch only `refs/heads/*` and `refs/tags/*`, never GitHub's
  `refs/pull/*`, and enable `fetch.writeCommitGraph=true`. Sync and removal are
  serialised per repository on a single host with a local file lock
  (`<mirror_dir>/<id>.git.lock`, matching the single-host locality model below)
  so long git fetches never hold database connections. When a fetch updates refs,
  incremental maintenance (`git maintenance run --task=loose-objects --task=incremental-repack --task=commit-graph`)
  runs under the same lock. A new mirror is built in a temporary directory and
  renamed into place. Credentials go through `GIT_CONFIG_*` environment
  variables, so they never appear in process arguments or in the mirror's config.
  `sync_mirror` overrides River's timeout to 30 minutes (`mine_diff_batch`: 10
  minutes).
- **Planning is incremental and fork-aware.** Only commits missing from
  `repository_commits` are considered; commits that already exist in global
  `commits` (e.g. from a fork) are bulk-linked via `LinkCommits` without
  re-running `git log`, while still triggering forge enrichment
  (`OnCommitsMined`) and missing-diff checks (`ListCommitsWithoutDiffs`).
- **Diffs are opt-in and chained.** With `diffs: true`, each
  `mine_commit_batch` enqueues `mine_diff_batch` jobs for its commits in the
  transaction that stores them, and `plan_commits` also plans the
  repository's commits that were mined without diffs
  (`ListCommitsWithoutDiffs`), so turning diffs on later backfills them.
  The job runs `git log -z --raw --patch` outside any DB transaction, buffering
  and flushing diffs in short transactions every ~8 MiB. It uses the same rename
  and merge options as mining (`diffOptions`), so the `--raw` entries name
  exactly the `commit_files` rows, in the order of the patch's `diff --git`
  sections; `ParseDiffs` pairs them by position rather than parsing the
  ambiguous paths in the patch headers. It reads the patch line by line, keeps
  at most 1 MiB per file and 32 MiB per commit. Batches are 100 commits, smaller
  than mining's 500, because diffs are much larger than metadata. Every file gets
  a row (with a `NULL` diff when there are no hunks), which marks the commit's
  diffs as mined.
- **Commit-level enrichment is chained, not orchestrated.** `OnCommitsMined`
  returns follow-up jobs that are inserted in the same transaction that stores
  the batch. This gives dependent work without a workflow engine. The git jobs
  carry the collection's `enrich` map down to each batch, and git only calls
  `OnCommitsMined` for forges in it, passing that forge's `EnrichRequest`. A
  git-only collection therefore never spends forge quota.
- **Locality.** Mirrors live on the worker's disk (`GIT_MIRROR_DIR`). For now,
  run the `git` queue on one host or on a shared volume. Scaling git across
  hosts later means per-host queues (e.g. `git@node-1`) plus a
  `repository → host` assignment; the jobs themselves don't change.

### 5.3 GitHub (GraphQL)

One GraphQL query returns an issue or pull request together with its labels,
assignees, comments, timeline events, commits, reviews and review threads. The
REST API needs a request per resource per item, so GraphQL reduces the
request count by one to two orders of magnitude. For example, all of
spf13/cobra (1,259 issues, 1,227 pull requests and their nested data) costs
about 700 points of the 5,000-point hourly quota.

| Resource | Jobs | Writes |
|---|---|---|
| `metadata` | `fetch_repository` (1 query) | `github_repositories` |
| `issues` | `list_issues` → `fetch_issues` (adaptive up to 60 per query, lean variant for 0 comments) | `github_issues`, `github_issue_comments`, `github_issue_events` |
| `pull_requests` | `list_pull_requests` → `fetch_pull_requests` (adaptive up to 25 per query, lean variant for empty connections) | the above, plus `github_pull_requests`, `github_pull_request_commits`, `github_pull_request_reviews`, `github_pull_request_review_comments` |
| `commits` | `fetch_commits` (50 per query) after each mined batch via `OnCommitsMined`; `plan_commits` → `fetch_commits` for commits mined earlier | `github_commits`, `github_commit_pull_requests` |
| `releases` | `list_releases` (100 per query, stored directly) → `fetch_release_assets` (up to 500 assets per query) | `github_releases`, `github_release_assets` |
| `users` | `github_pending_users` → `fetch_users` (100 per query), `drain_users` (final flush), `fetch_bot` (one REST request), and `plan_users` (7-day freshness window) | `github_users`, `github_missing_users` |

- **List, then adaptively batch in parallel.** GraphQL pages with opaque
  cursors, so pages can't be fanned out up front. A `list_*` job fetches one
  page of 100 node IDs along with cheap scalar nested counts (`comments`,
  `commits`, `reviews`, `reviewThreads`). In the same transaction it bin-packs
  `fetch_*` jobs by nested weight (up to 60 light issues or 25 light PRs, while
  isolating heavy mega-PRs into size-1 batches upfront and using lean queries
  that omit empty connection nodes while keeping `totalCount` scalars to
  re-fetch any item with newly added activity) plus the `list_*` job for the
  next cursor.
- **Stable cursors.** Full runs list in creation order, so new items don't
  shift the pages.
- **Creation window.** `created_since`/`created_until` restrict issues, pull
  requests and releases to a creation period. Listings in creation order
  skip the nodes before the window and stop paging at its end
  (`inCreationWindow`); an incremental pull request listing (by update time)
  only filters by it. Commits are never windowed: incremental planning relies
  on `repository_commits` holding the whole history. With `since`, issues are filtered by GitHub
  (`filterBy: {since}`). Pull requests have no such filter, so they are listed
  by `UPDATED_AT DESC` and listing stops at the first one older than `since`.
- **Nested overflow.** Each fetch includes the first page of every nested
  connection. If a connection has more pages, `batch` enqueues a
  `fetch_connection{connection, node_id, cursor}` job, which chains itself
  until the connection is exhausted. Review threads nest two levels deep
  (threads → comments), so they use smaller first pages (30 × 20).
- **Commits by SHA.** GraphQL has no batch lookup by object ID, so
  `fetch_commits` aliases one `object(oid:)` per SHA (`c0`, `c1`, …) under
  `repository(owner:, name:)`. `associatedPullRequests` also lists pull
  requests of other repositories in the fork network; only those whose base
  repository is this one are stored. `plan_commits` picks the repository's
  mined commits that have no `github_commits` row yet. Commits are shared
  between forks, so after the fact it skips commits already enriched through
  another repository, and their pull request links for this repository are
  not fetched. Enriching in the same collection that mines them avoids this.
  All 1,118 spf13/cobra commits cost 23 queries.
- **Releases list and store at once.** Releases have no nested data except
  assets, so `list_releases` stores each page of 100 directly, in creation
  order. Assets are expensive for GitHub: past roughly 800 to 1,000 assets in
  one query, it nulls the rest and reports `RESOURCE_LIMITS_EXCEEDED`. The
  listing selects each release's asset count, and `fetch_release_assets`
  batches are packed to at most 500 assets, counting up to 100 (the first
  page) per release. Further pages go through `fetch_connection`. GitHub can't
  filter or order releases by update time, so `since` doesn't apply and every
  run lists all of them. They are cheap: the 238 releases and 52,710 assets of
  adoptium/temurin21-binaries take 3 list queries and 238 asset queries.
- **Users follow the data.** Profiles can only be fetched once the data that
  refers to them is stored, so with `users` requested every job that stores
  logins carries `users: true`. In the same transaction it records unseen
  non-bot logins in `github_pending_users` (scoped by `collection_id` so
  collection progress and cancellation stay isolated), immediately claims full
  100-account batches into `fetch_users`, and schedules a `drain_users` job
  (`ByPeriod: 2s`, `ScheduledAt: now+5s`) to flush any partial remainder when
  mining settles. Logins that resolve to `null`
  (or 404 bots) are recorded in `github_missing_users` (7-day negative cache).
  `plan_users` skips profiles mined (or confirmed missing) within the last 7
  days. `fetch_users` aliases one `repositoryOwner(login:)` per login, like
  `fetch_commits`.
- **Bots.** GraphQL drops the `[bot]` suffix of bot logins, and the bare name
  can belong to a real account (`dependabot` is also an organization). Every
  actor therefore selects `__typename`, and bot logins are stored with the
  suffix, as REST spells them. GraphQL can't look up a bot by login, so
  `fetch_bot` uses REST (`GET /users/{login}`, `core` quota). The client's
  `Get` shares the GraphQL path's credential rotation and rate-limit handling.
- **Timeouts split batches.** GitHub aborts queries after 10 seconds (HTTP
  502), and it cuts off queries that exceed its resource limits
  (`RESOURCE_LIMITS_EXCEEDED`). Either way, the worker replaces the batch with
  two half-size jobs instead of retrying the same query.
- **Errors.** GraphQL returns errors in a 200 response, so the client
  classifies them:

  | Error | Handling |
  |---|---|
  | `NOT_FOUND` on a path (a deleted node in a batch, a missing repository) | tolerated: the field is `null` and the worker decides what that means |
  | `RATE_LIMITED` with no points left | rotate to the next credential |
  | `RATE_LIMITED` otherwise, or a 403/429 secondary limit | snooze |
  | `RESOURCE_LIMITS_EXCEEDED`, or a message about a timeout | `ErrQueryTimeout`: the batch is split |
  | `FORBIDDEN` | `ErrPermanent` |
  | anything else | retried |
- **IDs.** The `Int` `databaseId` field overflows for recent issues, comments
  and reviews, so `fullDatabaseId` (a `BigInt` sent as a string) is used
  everywhere.
- **Secondary limits.** GitHub also caps GraphQL CPU time, at roughly 60
  seconds of query execution per minute per user. When a secondary rate limit
  hits, the client marks the token's authenticated account cooled down in
  `credential_cooldowns` until `Retry-After` (default 60s) and rotates to a
  credential belonging to a different account; only if all accounts are cooled
  down or exhausted does the job snooze. Throughput scales linearly with tokens
  from distinct accounts in the pool.

### 5.4 Removing data

Admins remove a whole repository, or one **part** of what was mined for it
(`GET /api/repositories/{id}/data` lists them). Git owns the endpoints and its
own parts (`commits`, `diffs`); forges describe and remove theirs through
`Enricher.RepositoryData` and `DeleteRepositoryData`, one part per resource,
with what is nested in it. Everything runs in one transaction.

- **Shared rows.** Commits, their files and diffs, and `github_commits` are
  keyed by SHA and shared between forks. A removal deletes only the rows no
  other repository contains (`NOT EXISTS` another `repository_commits` row);
  `shared_count` tells the admin how many are kept. `DeleteRepositoryCommits`
  unlinks and deletes in one statement, whose snapshot still sees the
  unlinked rows, so it excludes the repository explicitly.
- **Dependent parts.** Removing git's commits first removes every forge's
  `commits` part (`git.CommitDataKey`), which describes them.
- **Deleting a repository** removes its commits that way, then the
  repository row; every forge table keyed by `repository_id` cascades.
- **Mirrors.** The API can't reach the mirror volume and has no job
  enqueuer outside collections, so the worker's periodic
  `git.prune_mirrors` (every 15 minutes, `platform.Scheduler`) removes the
  mirrors of repositories that no longer exist, under the mirror lock.
- **Running jobs.** Deleting data under a job that writes it would race, so
  both endpoints answer 409 while any job whose args contain the
  repository's `repository_id` is queued or running
  (`jobkit.UnfinishedJobs`, a JSON containment query on `river_job`). That
  check and the deletion run in one transaction holding the repository's
  advisory lock exclusively (`jobkit.LockScope` on the canonical URL,
  `git_repository`), which `StartCollection` takes shared (in sorted URL
  order, before upserting any repository row), so a collection can't enqueue
  jobs between the idle check and the deletion.
- **Jira** removes sites, projects and project parts the same way, with the
  same `platform.DataPart` shape (§4.4), and **Stack Overflow** tags and
  their parts (§4.5).

### 5.5 GitLab (GraphQL)

GitLab follows GitHub's design (§5.3): list numbers, fetch batches in
parallel, continue long connections, and fetch profiles after the data that
mentions them. GraphQL returns an item with its labels, notes and commits in
one query, where REST needs a request for each.

| Resource | Jobs | Writes |
|---|---|---|
| `metadata` | `fetch_project` | `gitlab_projects` |
| `issues` | `list_issues` → `fetch_issues` (20 per query) | `gitlab_issues`, `gitlab_notes` |
| `merge_requests` | `list_merge_requests` → `fetch_merge_requests` (10 per query) | `gitlab_merge_requests`, `gitlab_merge_request_commits`, `gitlab_notes` |
| `users` | `fetch_users` (100 per query), `drain_users`, `plan_users` | `gitlab_users`, `gitlab_missing_users` |

- **Complexity limit.** GitLab scores a query by its fields and page sizes
  before running it, and rejects it above the instance's limit (250 when
  authenticated, 200 otherwise). The batch and page sizes in `queries.go` keep
  every query under 200; adding fields to a batch query means measuring it
  again (`queryComplexity { score limit }`). A query that is still too large,
  or times out, is split in two (`ErrQueryTooLarge`). The score follows the
  page size, not the items asked for, so batch queries take it as `$first`.
- **Usernames only.** Selecting whole user cards on nested items exceeds that
  limit, so items carry usernames and `fetch_users` gets the profiles.
- **Filters.** GitLab filters both issues and merge requests by update and
  creation time, so listings are always in creation order, with stable cursors.
  Its creation bounds are inclusive; `list` drops items created exactly at
  `created_until`.
- **Hosts.** One deployment can mine several instances (`GITLAB_HOSTS`). Jobs
  carry the repository's host, and the client leases only that host's
  credentials (§7), so a token never reaches another instance, whether for API
  calls, credential tests or cloning. API redirects to another host are
  refused for the same reason. The quota scope is the host.
- **No commit enrichment.** GitLab's API adds no account to a commit beyond
  matching its email, so there is no `commits` resource and `OnCommitsMined`
  does nothing.
- **Errors.** 401 invalidates the credential, and 429 cools its account down
  until `Retry-After`; both retry with another credential. 403 and a missing
  project are permanent.

---

## 6. Jobs

### 6.1 Conventions

1. **Args fully describe the work**: `{repo, shas}` or `{repo, page}`, never
   "the work done so far".
2. **All writes are upserts on natural keys.** Re-running a job converges to the
   same state. Commits are immutable, so they use `DO NOTHING`. Issues use
   `DO UPDATE ... WHERE github_updated_at <= EXCLUDED.github_updated_at`.
3. **Use `jobkit.UniqueInFlight()`.** It deduplicates identical jobs while they
   are queued or running, but allows them again after completion. River's
   default would block re-runs until completed jobs are cleaned up.
4. **Fan out with `jobkit.Enqueuer`** in the same transaction as the data:
   - `jobkit.FromJob(ctx, job.JobRow)` inside workers;
   - `jobkit.NewEnqueuer(client, collectionID)` when starting a collection.
5. **Each job makes one external request**, or a small bounded number. A
   page-based platform first fetches page 1 to learn the page count, then fans
   out all remaining pages at once. A cursor-based platform (GitHub GraphQL)
   lists cheap ID pages sequentially, chaining one job per cursor, and fans
   out the expensive detail fetches in parallel (§5.3).
6. **Never sleep in a job.** Return `*jobkit.RateLimitedError` and the job is
   snoozed until the quota resets, which frees the worker slot.
7. **One queue per platform**, sized by its own concurrency setting. Git is
   limited by CPU and disk; API platforms are limited by quota.

### 6.2 Error mapping

`jobkit.Middleware` runs around every job (logging structured `duration`,
`duration_ms`, `api_calls`, `api_duration_ms`, `quota_remaining`, and
`batch_splits` fields):

| Worker returns | Outcome |
|---|---|
| `nil` | completed; collection `done += 1` |
| `*jobkit.RateLimitedError` | `JobSnooze` until reset (+ jitter, capped at 2h); not counted as an attempt |
| `jobkit.ErrNoCredential`, `jobkit.ErrPermanent` (404 and similar) | `JobCancel`; collection `failed += 1` |
| any other error | retried with River's backoff; `failed += 1` only after the last attempt |

### 6.3 Collections and progress

A **collection** is the user-facing request ("mine X"). Its jobs carry
`collection_id` in River metadata, which `Enqueuer` copies to every child job.
Progress is tracked in `collection_progress`:

- `jobs_expected` grows as jobs fan out. Jobs skipped as unique duplicates are
  not counted.
- `jobs_done` and `jobs_failed` grow as jobs settle.
- The counters are **sharded (16 rows per collection)** so that hundreds of
  concurrent jobs don't contend on a single row.

The periodic `collection.reconcile` job (every 15s) marks a running collection
as `completed` or `partial` once `jobs_done + jobs_failed >= jobs_expected`. It runs
periodically because two jobs that finish at the same moment can't each reliably
detect that they were the last one.

`POST /api/collections/{id}/cancel` marks the collection `canceled` and cancels
its pending jobs (looked up by metadata). Running jobs finish their current
unit of work.

**Error log.** The same middleware that counts progress records every failed
attempt (not snoozes) in `collection_job_errors`: kind, arguments, attempt,
whether it was final, and the message. River deletes job rows after its
retention period, so this table is what explains a `partial` collection
later, and it also shows retried failures of `completed` ones. Like progress,
it is best-effort: a failed insert is logged and never fails the job.
`GET /api/collections/{id}/errors` serves it, oldest first.

---

## 7. Credentials (token management)

Credentials are a **lab-wide pool** managed by admins: they are not per-user.

- **Kinds and fields come from the platform** (`CredentialKinds`). For example,
  Jira needs `base_url` + `email` (public) and `token` (secret).
  `GET /api/platforms` exposes the kinds, so the frontend can render the form
  generically.
- **Storage.** Public fields are stored as JSONB. Secret fields are encrypted
  with AES-256-GCM, with additional authenticated data `platform/kind`, so a
  secret can't be swapped between rows.
  - `ENCRYPTION_KEYS="1:<b64>,2:<b64>"` is a keyring: the highest version
    encrypts, and older versions still decrypt, which allows key rotation.
  - The API only returns secret *hints* (`…abcd`).
- **Testing.** Every credential is tested when it is added, and again on
  `POST /api/credentials/{id}/test`, using the platform's `TestCredential`.
  The result (identity, quotas, failure reason) and the `active`/`invalid`
  status are stored.

  | Platform | Test procedure |
  |---|---|
  | github | `/user` + `/rate_limit` |
  | gitlab | GraphQL `currentUser`, on the credential's own instance; a `base_url` outside `GITLAB_HOSTS` is refused without a request |
  | jira | `/rest/api/3/myself` |
  | stackoverflow | `/info` (also reports the daily quota) |
- **Leasing.** `credential.Pool` implements `platform.Leaser`.
  - `Lease(platform, scope)` picks the active credential with the most
    remaining quota in that scope (e.g. GitHub's `graphql` and `core`) whose
    account is not in `credential_cooldowns`, breaking ties randomly. Selection
    takes no row locks, so many workers can lease concurrently. Decrypted
    credentials are cached in memory for a short TTL (45s) keyed by
    `(id, encryption_key_version)` with immediate eviction on `Invalidate`,
    while Postgres stays authoritative for status, quotas and cooldowns.
  - The quota count (`credential_quotas.requests_remaining`) is decremented
    optimistically (stopping at 1 so only an API response marks 0), then
    reconciled monotonically (`LEAST` within the same `resets_at` window) with
    the real value the API reports (`lease.Report`).
  - On explicit throttles (GitHub secondary rate limits, Stack Overflow 502
    `throttle_violation`, Jira 429), the client calls `lease.Cooldown`,
    recording a shared per-account `cooldown_until` in `credential_cooldowns`
    scoped by `(platform, scope, account_key)` (respected by both `Lease` and
    `LeaseID`).
  - On a 401 the client calls `lease.Invalidate`, which evicts the cache entry,
    takes the credential out of rotation, and retries with the next one (up to 3).
  - `Candidates` and `LeaseID(platform, scope, id)` lease one specific
    credential instead, for platforms whose accounts see different data
    (Jira, §4.4) or belong to one host (GitLab, §5.5). `LeaseID` returns a `RateLimitedError` while that
    credential is exhausted in scope, and `ErrNoCredential` once it is
    invalid or deleted.
  - When every credential is exhausted, `Lease` returns a `RateLimitedError`
    carrying the earliest reset time, and the job snoozes until then. When
    there are no credentials at all, it returns `ErrNoCredential`, and the job
    is cancelled.

---

## 8. Authentication and authorization

Accounts are local only: there's no SSO or MFA, which suits a lab-hosted
instance.

- **Passwords** are hashed with argon2id (`alexedwards/argon2id`) and must be at
  least 12 characters. Unknown usernames are compared against a dummy hash, so
  their timing matches a wrong password.
  - The parameters are OWASP's (19 MiB, two passes, one lane). At most one hash
    per CPU runs at a time; further logins queue. So a flood of logins costs
    latency, not memory: hashing never holds more than NumCPU × 19 MiB.
- **Sessions** use `alexedwards/scs`, stored in the Postgres `sessions` table.
  - The `raise_session` cookie is `HttpOnly`, `SameSite=Lax`, and `Secure` when
    `SECURE_COOKIES=true`.
  - The session token is renewed on login and on password change.
  - The user is re-read on every request, so disabling an account or changing a
    role takes effect immediately.
  - A session stores the user's `session_version` from when it began, and only
    resolves while it still matches. Setting a new password (own change, admin
    reset or `raisectl user reset-password`) increments it, which ends every
    session of that user. The same transaction revokes the user's API keys. An
    own password change then starts a fresh session for the client that made
    it.
- **API keys** are for scripts and notebooks: `Authorization: Bearer rk_…`.
  - Each key is 256 bits of randomness, stored as a SHA-256 hash and shown only
    once.
  - Keys can be revoked and can expire.
  - Keys are created only from a logged-in session (403 with an API key), so
    a leaked key can't mint replacements before it's revoked.
  - A key and a session both resolve to the same `access.Principal`.
- **CSRF** is handled by Go's `http.CrossOriginProtection`, which rejects
  cross-origin, state-changing browser requests. Non-browser clients send no
  `Origin` or `Sec-Fetch-Site` header and pass.
- **Login throttling**, kept in memory, which assumes a single API process:
  - 5 attempts per minute per (client IP, username), against guessing one
    password;
  - 20 attempts per minute per client IP, against spraying passwords over many
    usernames.

  Each table holds at most 10,000 keys. Keys idle long enough to have refilled
  are evicted; if the table is still full, new keys are refused until it
  isn't.
- **Client IP.** `X-Forwarded-For` is only read when the request comes from an
  address in `TRUSTED_PROXIES`. The API walks it from the end and takes the
  first address that isn't a trusted proxy. A direct connection can't forge
  its address, and chained proxies (a TLS terminator in front of nginx) all
  get skipped when they're listed.
- **Roles**:

  | Role | Can |
  |---|---|
  | `viewer` | read and export everything (the default for any operation) |
  | `researcher` | register repositories, start or cancel collections, list credentials |
  | `admin` | manage users and credentials |
- **Enforcement.** Each huma operation declares its role in metadata
  (`Metadata: access.Require(access.Researcher)` or `access.Public()`), and the
  single `auth.RequireRole` middleware enforces it. Operations are deny-by-default:
  without metadata they require `viewer`. The OpenAPI `security` section is
  generated from the same metadata, so the docs can't drift from what's
  enforced.
- **Bootstrap.** There's no self-signup. On startup the API creates the first
  admin from `ADMIN_USERNAME`/`ADMIN_PASSWORD` (`auth.Service.BootstrapAdmin`),
  but only while the `users` table is empty, so the variables never override
  a changed password. If two API processes race, the loser's insert conflicts
  and is ignored. `raisectl user create -username admin -role admin` does the
  same by hand. Admins then manage users via `/api/users` (add, rename, change
  role, disable, reset password, delete), but not their own role, status or
  account, so an admin always remains. Deleting a user cascades to their API
  keys and keeps the credentials and collections they created
  (`created_by` becomes `NULL`). Each user changes their own password via
  `POST /api/auth/password`, which checks the current one. That includes
  admins: `PATCH /api/users/{id}` refuses a password for the admin's own
  account, so a stolen admin session can't take the account over without
  knowing its password.

---

## 9. HTTP API

The API uses huma v2 on chi (`humachi`). The OpenAPI 3.1 spec is served at
`/api/openapi.json` and interactive docs at `/api/docs`.

| Area | Endpoints |
|---|---|
| auth | `POST /api/auth/login`, `POST /api/auth/logout`, `GET /api/auth/me`, `POST /api/auth/password`, `GET/POST /api/auth/api-keys`, `DELETE /api/auth/api-keys/{id}` |
| users (admin) | `GET/POST /api/users`, `PATCH/DELETE /api/users/{id}` |
| platforms | `GET /api/platforms` |
| credentials | `GET/POST /api/credentials`, `POST /api/credentials/{id}/test`, `DELETE /api/credentials/{id}` |
| collections | `POST/GET /api/collections`, `GET /api/collections/{id}`, `GET /api/collections/{id}/errors`, `POST /api/collections/{id}/cancel` |
| git | `POST /api/repositories`, `GET/DELETE /api/repositories/{id}`, `GET /api/repositories/{id}/commits/{sha}`, `GET /api/repositories/{id}/data`, `DELETE /api/repositories/{id}/data/{platform}/{key}` (§5.4) |
| dashboards | `GET /api/{platform}/dashboard`, `GET /api/{platform}/dashboard/graph`, `GET /api/{platform}/dashboard/date-range` for every `Dashboarder` (§9.1): `git`, `github`, `gitlab`, `jira`, `stackoverflow` |
| preview and export | `GET /api/{platform}/preview`, `GET /api/{platform}/preview/{dataset}`, `GET /api/{platform}/export/{dataset}` for every `DatasetProvider` (§9.2): `git`, `github`, `gitlab`, `jira`, `stackoverflow` |
| jira | `GET /api/jira/sites/{site_id}/projects/{jira_id}/data`, `DELETE /api/jira/sites/{site_id}/projects/{jira_id}/data/{key}`, `DELETE /api/jira/sites/{site_id}/projects/{jira_id}`, `DELETE /api/jira/sites/{site_id}` (§4.4) |
| stackoverflow | `GET /api/stackoverflow/tags/{tag}/data`, `DELETE /api/stackoverflow/tags/{tag}/data/{key}`, `DELETE /api/stackoverflow/tags/{tag}` (§4.5) |
| github | `GET /api/github/repositories/{id}`, `GET /api/github/repositories/{id}/issues/{number}`, `GET /api/github/repositories/{id}/pull-requests/{number}`, `GET /api/github/repositories/{id}/commits/{sha}`, `GET /api/github/repositories/{id}/releases/{github_id}`, `GET /api/github/users/{login}` |
| gitlab | `GET /api/gitlab/repositories/{id}`, `GET /api/gitlab/repositories/{id}/issues/{number}`, `GET /api/gitlab/repositories/{id}/merge-requests/{number}`, `GET /api/gitlab/users/{username}?host=` |
| health | `GET /healthz` |

**Schema names.** huma names each OpenAPI schema after its Go type, and the
names must be unique across the whole API. Response types therefore follow the
table naming convention: git's are unprefixed (`Repository`, `Commit`), and a
platform's types carry the platform prefix (`GitHubRepository`, `GitHubIssue`,
`GitHubPullRequest`), just as its tables do. The prefix stutters in Go
(`github.GitHubIssue`), but it keeps two platforms' `Issue` types from
colliding.

Handlers return `httpapi.Error(err)`, which maps the `apperr` sentinels to
status codes:

| Error | Status |
|---|---|
| `ErrNotFound` | 404 |
| `ErrInvalid` | 422 |
| `ErrConflict` | 409 |
| `ErrUnauthorized` | 401 |
| `ErrForbidden` | 403 |
| `ErrNotImplemented` | 501 |
| anything else | 500, logged; the body never contains the internal error |

### 9.1 Dashboards

Every platform's dashboard has the same shape, so the frontend renders all of
them with one set of components. A platform implements
`platform.Dashboarder` and computes only the data;
`platform.RegisterDashboardRoutes`, called by `app` for each `Dashboarder`,
serves it at fixed paths with fixed inputs. `GET /api/platforms` reports
`has_dashboard`.

| | `GET /api/{platform}/dashboard` | `GET /api/{platform}/dashboard/graph` | `GET /api/{platform}/dashboard/date-range` |
|---|---|---|---|
| Input | `entity`, `since`, `until` | the same, plus `interval` (`day`, `week`, `month` (default), `year`) | `entity` |
| Output | `entity`, `entities`, `cards`, `last_mined_at` | `entity`, `interval`, `buckets`, `graphs` | `entity`, `first_at`, `last_at` |

- **Entity.** The thing a dashboard can be scoped to, by its ID as a string:
  a repository for git, GitHub and GitLab, a project for Jira
  (`<site_id>:<jira_id>`), a tag (by name) for Stack Overflow. Git also takes a
  forge's ID (`github`), which covers the repositories it hosts and lists
  them as `entities`. Unscoped, the dashboard covers all of the platform's data and lists the
  entities (`{id, name}`) for a selector. An unknown entity is a 404, a
  malformed one a 422.
- **Window.** `since` is inclusive and `until` exclusive (RFC 3339). Each
  platform documents which timestamp they apply to.
- **Cards** are an ordered list of typed key/value pairs:
  `{key, label, type, value, windowed}`. `type` is `integer`, `number`,
  `timestamp` or `text` and says how to read `value`, which is `null` when
  unknown. `windowed: false` marks snapshots that the window doesn't apply to,
  such as star counts. Keys are stable snake_case identifiers; labels are for
  display.
- **Graphs** share one list of `buckets`: the UTC start date of each interval,
  without gaps, from `since` (or the earliest data) to `until` (or the latest
  data). Each graph has `series` of `{key, label, values}`, one value per
  bucket. A `cumulative` graph holds running totals that include the data
  before `since`. A graph is capped at `platform.MaxBuckets` (10,000) buckets;
  beyond that the request is a 422 asking for a larger interval.
- **Date range.** `first_at` and `last_at` are the earliest and latest values
  of the timestamp the window applies to, in scope (`null` without data), so a
  UI can bound its date pickers. They ignore `since` and `until`.
- **Implementation.** A platform loads per-interval values with
  `date_trunc(interval, t, 'UTC')` (the `Interval` values are `date_trunc`
  fields) into `platform.Points`, keyed by series, then calls
  `platform.BuildGraphs` with `GraphSpec`s that name the series. The same
  series can appear in several graphs, per interval in one and cumulative in
  another, so queries skip the `since` bound and `BuildGraphs` trims it. The
  first bucket starts at `since` truncated to the interval, so queries put
  every row before `since` in one bucket just before that one: it starts the
  cumulative totals and stays out of the activity even when `since` falls
  mid-interval.

| Platform | Window applies to (and date range of) | Cards | Graphs |
|---|---|---|---|
| git | commits' `authored_at` | repositories (unscoped), commits, authors (distinct lower-cased emails), lines added and deleted, first and last `authored_at`, branches, tags | activity (commits, active authors), total commits (cumulative), churn (lines added, deleted) |
| github | `github_created_at`; `authored_at` for contributors. The date range covers issues (pull requests included) and releases | repositories (unscoped), issues, open issues, pull requests, open and merged pull requests, releases, contributors (as `contributor_count`, §5.3), stars, forks, watchers (snapshots, summed when unscoped) | activity (issues opened and closed, pull requests opened and merged, releases), totals (issues, pull requests; cumulative) |
| gitlab | `gitlab_created_at` (comments: their own). The date range covers issues and merge requests | repositories (unscoped), issues, open issues, merge requests, open and merged merge requests, comments (without system notes), stars, forks (snapshots, summed when unscoped) | activity (issues opened and closed, merge requests opened and merged), totals (issues, merge requests; cumulative) |
| jira | issues' `jira_created_at`; comments' own `jira_created_at` | projects (unscoped), issues, open issues (not in a done status now), resolved issues, comments, reporters, time spent (hours) | activity (issues created and resolved, comments), totals (issues created and resolved; cumulative) |
| stackoverflow | each post's own `stackoverflow_created_at`; a tag's answers and comments are those under its questions. The date range covers questions | tags (unscoped), questions, answered questions (`is_answered`), answers, accepted answers, comments, participants (distinct users who asked, answered or commented) | activity (questions, answers, comments), totals (questions, answers; cumulative) |

Commits shared between repositories (forks) count once in unscoped totals.
"Open" counts are items created in the window that are open now.

### 9.2 Previews and exports

Every mined table is served as a flat **dataset**: previewed a page at a time,
or exported in full, with the same filters. A platform implements
`platform.DatasetProvider` and only *describes* its datasets;
`platform.RegisterDatasetRoutes`, called by `app` for each provider, builds
the SQL and serves them. `GET /api/platforms` lists each platform's
`datasets`.

| Endpoint | Output |
|---|---|
| `GET /api/{platform}/preview` | `[]DatasetInfo`: name, description, key, time column, and per column its type, filter parameters, and whether it is sortable and searchable |
| `GET /api/{platform}/preview/{dataset}` | `{platform, dataset, count, limit, next_cursor, results}`; `limit` ≤ 1000 (default 50), `cursor` for the following pages |
| `GET /api/{platform}/export/{dataset}` | `format=csv\|json\|jsonl`, streamed as an attachment; no paging |

- **A dataset** is a `From` clause (with joins), an optional fixed `Where`, an
  ordered list of `Column`s (name, type, SQL expression), a `Key` that
  identifies a row and an optional `TimeColumn`. Column names are the table's
  column names, as everywhere in the API. A few columns are computed
  (`is_merge`, `kind`, `pull_request_numbers`, Jira's `repository_id`) or
  joined from a parent row (Jira's `project_jira_id` on comments, changelogs,
  worklogs and commits; the repository's `host` on git's datasets, to tell
  forges apart) and documented as such.
  `raw_payload` is never included. `Dataset.Validate` checks a definition at
  registration, and each platform's tests run it.
- **Filters are derived from the column types**, so every column is
  filterable without per-dataset code: `col=` (any of the repeated values)
  for text, booleans and integers, `col_min`/`col_max` for numbers,
  `col_since`/`col_until` for timestamps, containment for arrays. `since`/
  `until` apply to the time column, `search` is an `ILIKE` over the searchable
  columns, and `sort` takes columns with an optional `-`. Long text and JSON
  aren't filtered or sorted. Unknown parameters are a 422.
- **Stable order.** The key columns are appended to every sort, so the order
  is total. The default sort is the time column, newest first.
- **Keyset pagination.** Mined data is listed only through previews, and
  previews page by cursor, not offset, so a deep page costs the same as the
  first. The handler reads `limit + 1` rows to know whether a next page
  exists, and selects each row's sort values (`json_build_array`) alongside
  it. `next_cursor` is base64url JSON of the sort (in `sort` syntax, with the
  key) and the last row's values; a cursor used with another sort is a 422.
  Since terms can be descending and sort `NULLS LAST`, a row-value comparison
  can't express "after", so `datasetQuery.after` expands it:
  `(a after a0) OR (a = a0 AND b after b0) OR …`, where "after" also admits
  NULL and a NULL cursor value only ties with NULL. Values are cast back to
  the column's type (`$n::text::timestamptz`, …). `count` ignores the cursor:
  it is the total across pages. Pages are forward only; a client keeps the
  cursors it has seen to go back.
- **The filters differ per dataset**, so huma can't bind them: the input
  struct's `Resolve` keeps the raw query string, the handler parses it against
  the columns, and `Dataset.filterDocs` adds every parameter to the OpenAPI
  operation.
- **SQL.** Values are always bind parameters; identifiers and expressions come
  only from the dataset definitions. Rows are built as JSON by PostgreSQL
  (`json_build_object`, which keeps column order). Each request runs in a
  read-only, repeatable-read transaction with `TimeZone = 'UTC'`, so the count
  and the page agree and timestamps are UTC. Previews time out after 30
  seconds; exports don't.
- **Exports stream.** The query runs before the response starts, so a bad
  request is still an error status. Rows are written as they are read and
  flushed every 1,000 rows, so memory stays flat for any size. CSV writes
  arrays and JSON as JSON text. A failure mid-stream can only truncate the
  file, and is logged.

---

## 10. Persistence

- The driver is pgx v5, with sqlc for type-safe queries. `make generate` runs
  sqlc v1.31.1.
- sqlc settings: nullable columns become pointers; `jsonb` maps to
  `json.RawMessage`; `omit_unused_structs` keeps each package's models limited
  to its own tables.
- Bulk writes use sqlc `:batchexec` (pipelined) or `unnest()` arrays.
- The one exception to sqlc is previews and exports (§9.2): their filters
  and sort are dynamic, so `platform/dataset.go` builds that SQL from the
  datasets' column definitions, with bind parameters for every value.
- Migrations are embedded in the binaries. `raisectl migrate up` applies River's
  migrations first, then the app's goose migrations.
- Table and column naming conventions, and every table are documented in
  [database.md](database.md).

---

## 11. Running it

From the repository root, whose `docker-compose.yaml` runs the backend and the
frontend:

```sh
cp .env.example .env
(cd backend && go run ./cmd/raisectl keygen)   # paste into ENCRYPTION_KEYS
docker compose up --build                      # db, migrate, api (:8000), worker, frontend (:5173)
# the api creates the first admin from ADMIN_USERNAME/ADMIN_PASSWORD in .env
```

Without Docker, set `DATABASE_URL` and `ENCRYPTION_KEYS`, then run
`make migrate`, `make api` and `make worker`. The worker needs `git` on its
`PATH`.

Configuration is read from environment variables (see `app/config.go` and the
root `.env.example`).

---

## 12. Status

Implemented and verified end-to-end against Postgres (one Hello-World
collection and one 1,118-commit spf13/cobra collection):

- Auth: login, roles, API keys, CSRF, admin user management, first admin from
  the environment or raisectl.
- Credentials: encrypted storage, per-platform tests, leasing with quota
  tracking.
- Collections: transactional start, sharded progress, reconcile, cancel.
- Git: registration, mirrors, incremental planning, parallel batch mining.
- Removing data (§5.4): verified against spf13/cobra and spf13/pflag (mined
  with diffs), a simulated fork sharing 100 of cobra's commits, and synthetic
  GitHub rows for every resource. Each GitHub part removed only its own rows
  (issues kept the pull requests' conversations). Removing cobra's diffs and
  then its commits kept the fork's 100 commits, their 137 diffs and 5
  `github_commits` rows, and deleted the other 1,018 commits. Deleting pflag
  removed its 440 commits, and the next `git.prune_mirrors` removed its
  mirror. A queued job of the repository produced a 409.
- Git diffs (`diffs: true`): verified against spf13/cobra (backfilled after a
  commits-only collection) and spf13/pflag (chained after mining). Every
  stored diff of their 1,310 non-merge commits matched `git diff-tree`, every
  file got a row, and the 10 `NULL` diffs were 1 binary file and 9 pure
  renames. A re-run enqueued no diff jobs.
- GitHub (GraphQL): repository metadata, issues and pull requests with
  comments, timeline events, commits, reviews and review comments. Includes
  credential rotation, rate limits, secondary limits and timeout splitting.
  Verified against spf13/cobra: every issue, PR, comment, PR commit, review
  and review thread matched GitHub's totals. An incremental (`since`) run
  re-mined only the updated items.
- GitHub commit enrichment: author and committer logins, signature
  verification and the pull requests that introduced each commit, both chained
  after mining (`OnCommitsMined`) and for commits mined earlier. Verified
  against spf13/cobra: all 1,118 commits were enriched, and 460 of the 462
  squash-merge subjects ending in `(#N)` link to pull request N.
- GitHub users: profiles of every account the mined data refers to (users,
  organizations, bots). Verified against spf13/cobra (metadata, commits,
  releases and pull requests since 2025): all 569 referenced logins resolved
  (557 users, 12 bots). A users-only re-run refreshed every profile with 6
  GraphQL queries and 12 REST requests.
- Dashboards (§9.1) for git and GitHub, with a shared card and time-series
  format for every platform.
- Previews and exports (§9.2) of every git and GitHub table, with keyset
  pagination. Verified against
  spf13/cobra: the preview counts matched SQL counts (114 merges, 83 commits
  since 2024), and CSV, JSON and JSON Lines exports returned every row (1,118
  commits, 1,920 commit files). The GitHub datasets were exercised with every
  filter, sort and search on empty tables only.
- GitLab (§5.5): project metadata, issues, merge requests, notes, MR commits,
  dashboard, datasets and data removal. Verified through the whole stack
  against public gitlab.com projects (gitlab-org/api/client-go and
  gitlab-org/cli, items created 2025-09-01 to 2025-09-20), unauthenticated
  through a proxy that stood in for a self-managed host: item counts matched
  GitLab's, comments and commits matched every checked merge request, a
  re-run converged to the same rows, and every query scored at most 194.
  Profiles were answered by the proxy, since GitLab only serves them to
  authenticated requests. **Not yet run with a real token.**
- GitHub releases and their assets. Verified against spf13/cobra (27
  releases), cli/cli (206 releases, 3,822 assets) and
  adoptium/temurin21-binaries (238 releases, 52,710 assets): every release's
  stored assets matched its count on GitHub, and a re-run converged to the same
  rows.
- Jira (§4.4): collection jobs, dashboard and datasets. Verified against
  Postgres with a simulated Jira Cloud site (250 issues over two years, so
  three listing windows; paged search, comments, worklogs and changelogs; a
  429; development-panel commits) through the real job flow: every row
  matched, a re-run converged to the same rows, an incremental (`since`) run
  re-mined only the updated issues, an unknown project failed permanently,
  and every dataset, export and dashboard endpoint answered. Also run through
  the real credential pool: a project was pinned to the one credential that
  could read it, and its other credential sent nothing; removed links,
  sprint memberships and commits were deleted and older snapshots didn't
  restore them; an `issueErrors` issue made the collection `partial`; a
  site outside `JIRA_HOSTS` was rejected without a request. **Not yet run
  against a live Jira Cloud site.**
- Removing Jira data (§4.4): a delete sent while a simulated collection
  held the site's lock waited for it to commit, then refused with 409. Also verified against Postgres with two seeded
  projects of one site sharing a link and a sprint. Each part removed only
  its own rows; removing links and sprints, and deleting the project, kept
  the shared link and sprint for the other project and deleted the
  unshared sprint; removing issues removed every part; deleting the site
  cascaded to its users and sprints. A queued job of the site produced a
  409, an unknown part a 404.
- Stack Overflow (§4.5): collection jobs and datasets. Verified against
  Postgres with a simulated Stack Exchange API (330 questions over two
  years, 120 of them in one second; answers, comments, deleted and replied-to
  users; `backoff` on every sixth response, a `temporarily_unavailable`, an
  unknown tag) through the real job flow and credential pool: every
  question, answer and comment was stored, the 120 same-second questions
  were paged within their second, the unknown tag failed permanently
  (`partial`), a re-run converged to the same rows and fetched only the
  missing profiles, and an incremental (`since`) run re-mined only the two
  bumped questions and deleted the answers one of them had lost. Against
  PostgreSQL (`TestSnapshotsOutOfOrder`), a late older snapshot, at equal or
  older activity, didn't restore deleted answers and comments. The
  filters and the completeness of embedded answers and comments were checked
  against the live API. **Not yet run as a collection against the live
  API.**
- Stack Overflow dashboard and data removal (§4.5, §9.1): against
  PostgreSQL (`TestTagRemoval`), and end to end through the API with seeded
  tags: the tag scope, window, graphs and date range were as seeded, an
  unknown tag a 404 and a malformed one a 422; removing a tag's answers
  removed the comments on them; deleting a tag kept a question it shared
  with another collected tag (with its answer) and deleted the users only
  its removed posts referred to; a queued collection of the tag produced a
  409 and a viewer's delete a 403. Against PostgreSQL, a removal keeps a
  question a concurrent collection of another tag makes shared
  (`TestRemovalKeepsQuestionSharedMeanwhile`), deletes only users that lost
  their last reference (`TestRemovalDeletesOnlyUsersWithoutReferences`), and
  a queued profile fetch doesn't recreate a removed user
  (`TestProfileDoesNotRecreateRemovedUser`). With 1.6M users and 1.4M posts,
  removing a 900-question tag checked 8.7k candidate users in 56 ms; the
  former table-wide check didn't finish in 120 s.
- Dashboard windows starting mid-interval (§9.1): activity leaves out data
  before `since` while the totals start with it
  (`TestActivityWindowStartsMidInterval`, and end to end against SQL counts).
- Frontend (frontend/ARCHITECTURE.md): the GitHub, GitLab, Jira and
  Stack Overflow screens, login, user management, credential management, password change and the
  collections (Jobs) screen use this API, served from one origin (Vite's dev
  proxy, or nginx).

TODO, in rough priority order:

- Run a Jira collection against a live Jira Cloud site, and record the
  result above. The request shapes follow Atlassian's v3 OpenAPI spec; the
  `dev-status` responses are undocumented.
- Run a Stack Overflow collection against the live API with a real key,
  and record the result above.
- Stack Overflow: comments, votes and deleted answers on questions that
  weren't bumped are only refreshed by full runs (§4.5). An opt-in comment
  sweep (`/questions/{ids}/comments` with `fromdate`) could add new comments
  to incremental runs, at a request per 100 stored posts.
- Run a GitLab collection with a real token, `users` included, on gitlab.com
  and on a self-managed instance, and record the result above.

---

## 13. Decision log

| Decision | Why |
|---|---|
| River on Postgres as the job queue | transactional enqueue, one datastore (no separate broker), snooze and unique jobs built in |
| Small idempotent jobs | parallelism across workers and tokens; cheap retries; safe re-runs |
| Platforms as vertical slices behind capability interfaces | adding a platform doesn't touch shared code |
| Git as the base platform; forges implement `git.Enricher` | the repository is the central concept; the import direction expresses that |
| GitHub through GraphQL, not REST | one query per batch of items with all nested data instead of one request per resource per item; listing IDs then fetching batches in parallel keeps the parallelism despite cursor pagination |
| GitLab credentials bound to their instance (`base_url`), hosts allowlisted | tokens belong to one instance; the allowlist keeps them away from servers a user names |
| One `<package>_test.go` per package, fixtures in `testdata/` | tests are in a predictable place, and staying in the package keeps unexported code testable (a `tests/` folder would be a separate package) |
| git CLI + custom parser for commit mining | performance on large histories; no extra runtime dependency |
| Commits keyed by SHA and shared across repositories | forks are common in mining datasets and are stored once |
| huma for HTTP | OpenAPI generated from Go types; operation metadata drives authorization |
| Previews and exports from column definitions, outside sqlc | every table gets filters, search, sorting and CSV/JSON export without per-table handlers; the API stays consistent across platforms, and filters can't be expressed as static sqlc queries |
| Local accounts, scs sessions + API keys, no JWT | lab-hosted instance with a same-origin SPA; instant revocation; scripts get API keys |
| Lab-wide credential pool | data is shared across the lab; admins manage quota centrally |
| Jira credentials used on any allowed site, one pinned per project, quota scoped by site | Atlassian API tokens belong to the account and Jira limits traffic per site; accounts see different projects, so mixing them within a collection could silently miss data; the host allowlist keeps pooled tokens away from servers a user names |
| Stack Overflow keyset-paged on the sort field, nested data from one filter | page numbers skip questions deleted or bumped during a listing; embedded answers and comments are complete, so a page of 100 questions with everything is one request of the daily quota |
| Sharded progress counters + periodic reconcile | no hot-row contention; no race on "last job finished" |

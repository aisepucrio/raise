# Raise frontend architecture

This document describes the frontend **as implemented**. It talks to the
backend in [`backend/`](../backend/); section 5 lists the contracts it
uses and section 9 the planned work. For setup, commands, and serving,
see [README.md](README.md).

## 1. Stack and runtime

The app uses React 19, React Router 7, TanStack Query 5, and Axios. Vite 7 builds
the TypeScript/TSX application. Tailwind CSS 4 and CSS variables style internal
components; Lucide supplies icons, Nivo renders
line charts, Motion supplies animation, and Sonner supplies toast notifications.
Storybook 10 provides component examples; Vitest 4 runs unit tests. `tsc`
type-checks in `strict` mode (it gates `npm run build`), ESLint lints JS and TS
with typescript-eslint and the React hooks rules, and Prettier formats the code
with its defaults; CI checks all three (`.github/workflows/tests.yml`).

[`src/main.tsx`](src/main.tsx) mounts the app in React StrictMode with:

1. `ThemeProvider` from `src/lib/theme-context.tsx`.
2. One `QueryClientProvider` using the shared `queryClient` exported by `@/data`.
3. `RouterProvider` and the global toast renderer.

[`src/router.tsx`](src/router.tsx) wraps every route except `/login` in
`RequireAuth` ([`src/auth/RequireAuth.tsx`](src/auth/RequireAuth.tsx)), which
renders [`src/layout.tsx`](src/layout.tsx) (sidebar and router `Outlet`) only
with a session. The root layout owns the viewport; individual screens
constrain and scroll their content within it. Router errors and unmatched
routes use `NotFound`.

The custom theme context initialises from root `light`/`dark` classes or the
browser's colour-scheme preference, then updates the root classes and
`data-theme`. Theme selection is held in memory; it is not persisted to storage.

## 2. Code organisation and boundaries

All paths below are relative to `frontend/`. The `@/` alias resolves to `src/`
in Vite, TypeScript, and Vitest.

| Path | Responsibility |
|---|---|
| `src/pages/` | Route shells; select source UI modules. `JobsPage` (collections), `LoginPage`, `UsersPage` (user management), `CredentialsPage` and `ChangePasswordPage` are source-independent. |
| `src/auth/` | `RequireAuth` (session guard, 401 redirect) and `RequireRole`. |
| `src/sidebar/` | Navigation in two groups: **Platform** (the source selector and the screens it scopes: Overview, Collect, Preview and the entities page, named by the source: Repositories, Projects, Tags; each is a generic shell over the source's modules in `registry.ts`) and **System** (Jobs, Credentials, Users, which don't depend on the source). Also query-string normalisation, current user, password and logout. Preview lists a source's main sections and folds the rest (`foldedSectionPreviewIdsBySource`) under a "Show N more" toggle, which stays open while a folded section is the current page. On wide screens the navigation scrolls on its own and the account footer stays pinned; on narrow screens the whole sidebar scrolls within the top 45% of the viewport. |
| `src/sources/index.ts` | Source IDs, source and backend platform labels (`platformLabel`), preview sections, defaults, and related types/options. |
| `src/sources/registry.ts` | Map source and preview-section IDs to React components, and backend platforms to the describers of their collections (`collectionDescribers`, for Jobs). |
| `src/sources/forge/` | The overview, collect, preview and repositories UI of both forges, GitHub and GitLab. What differs between them (resources, dates, cards, path format) is declared in `forges.ts`; the screens take a `ForgeId`. |
| `src/sources/jira/` | Jira's overview, collect, preview and projects UI. |
| `src/sources/stackoverflow/` | Stack Overflow's overview, collect, preview and tags UI. |
| `src/sources/shared/` | Shared screen helpers: selectors, dashboard adapters, collection feedback and describers (`CollectShared.ts`), the collect forms' role and missing-credential notices (`CollectNotices.tsx`), Jira and Stack Overflow URL parsing, table state, `DatasetPreview` (every preview section) and `DataManagement` (the entities pages' parts table and typed-confirmation delete dialog). |
| `src/data/api/` | Axios transport (`apiClient.ts`) and the central endpoint catalogue (`endpoints.ts`). |
| `src/data/query/` | Query client, cache keys, invalidation, and error-message extraction. |
| `src/data/modules/{auth,collections,credentials,dashboard,datasets,repositories,jira,stackoverflow}/` | API modules: types, services, and query/mutation hooks. They are keyed by backend platform (`git`, `github`, `gitlab`, `jira`, `stackoverflow`), not frontend source. `repositories`, `jira` and `stackoverflow` hold the data-management endpoints. |
| `src/data/modules/shared.ts` | Shared types (API dashboards, huma errors) and date helpers. |
| `src/data/index.ts` | Public data-layer entry point for UI imports (`@/data`). |
| `src/components/` | Reusable primitives and composed overview/collect/preview components, usually with stories and barrel exports. |
| `src/lib/` | Theme context, source/section resolver, and utilities such as `cn`. |
| `src/index.css` | Tailwind imports, colour/theme tokens, and shared styling. |
| `public/` | Static assets such as logos. |
| `.storybook/` | Story discovery, docs addon, global CSS, and story wrappers. |

The existing consumption convention is:

```text
Page -> source UI -> @/data query/mutation hook -> domain service
     -> endpoint builder + Axios -> backend
```

Pages and source UI should consume hooks/types through `@/data`. Services own
HTTP calls; query hooks own cache identity and fetching; mutations own write
calls and invalidation. Shared UI should take props rather than introduce
source-specific requests. Prefer component-folder barrels for public imports.
These are conventions, not enforced import rules: some code imports component
internals directly.

## 3. Routing and state

[`src/router.tsx`](src/router.tsx) uses `createBrowserRouter`, so hosting must
fall back to `index.html` for client routes.

| Route | Component and selection |
|---|---|
| `/login` | `LoginPage`; public. Redirects to `next` (a same-app path only) once logged in. |
| `/`, `/overview` | `OverviewPage` selects `sourceUiModules[source].overview`. |
| `/collect` | `CollectPage` selects `sourceUiModules[source].collect`. |
| `/preview` | `PreviewPage` selects `sourceSectionPreviewUiModules[source][section]`. |
| `/jobs` | `JobsPage`, independent of selected source. |
| `/credentials` | `CredentialsPage` inside `RequireRole role="researcher"` (the API lists credentials to researchers); add, test and delete controls render for admins only. |
| `/entities` | `EntitiesPage` inside `RequireRole role="admin"`: titled by `sourceEntityLabels[source]` (Repositories, Projects, Tags) and selects `sourceUiModules[source].entities` (GitHub and GitLab: `ForgeRepositories`, the selected repository in the URL as `?repository=<id>`; Jira: `JiraProjects`, as `?project=<site_id>:<jira_id>`; Stack Overflow: `StackOverflowTags`, as `?tag=<name>`). The sidebar lists it in the Platform group, to admins only. |
| `/users` | `UsersPage` inside `RequireRole role="admin"`; the sidebar shows it to admins only. |
| `/password` | `ChangePasswordPage`, for every role; opened from the lock button beside **Log out**. |

| Source | Preview sections (default) |
|---|---|
| `github` | Git: `repositories`, `commits`, `commit-files`, `commit-diffs`, `refs`; GitHub: `github-repositories`, `issues`, `issue-comments`, `issue-events`, `pull-requests`, `pull-request-commits`, `pull-request-reviews`, `pull-request-review-comments`, `github-commits`, `releases`, `release-assets`, `users` (`issues`) |
| `gitlab` | Git: the same as `github`; GitLab: `gitlab-projects`, `issues`, `merge-requests`, `merge-request-commits`, `comments`, `system-notes`, `users` (`issues`) |
| `jira` | Every Jira dataset: `projects`, `issues`, `comments`, `changelog`, `worklogs`, `links`, `sprints`, `issue-sprints`, `issue-commits`, `users`, `sites`; `issue-sprints`, `issue-commits` and `sites` are folded (`issues`) |
| `stackoverflow` | Every Stack Overflow dataset: `questions`, `answers`, `comments`, `tags`, `users` (`questions`) |

`sectionPreviewGroupsBySource` gives each section a group heading ("Git",
"GitHub", "GitLab"); the sidebar shows a heading before the first section of each
group.

The URL owns the selected integration (`source`) and preview subsection
(`section`). `source-section-resolver.ts` falls back to GitHub for an invalid
or missing source, and to the selected source's default section for an invalid
or missing section. Sidebar helpers preserve `source`, keep a valid `section`
only on Preview, and remove `section` elsewhere. The sidebar replaces invalid
query strings with normalised ones, retaining other query parameters.

Repository selections, dates, search, page size, sort, hidden columns, modal
contents, and collection forms live in component state. They are not encoded
in the URL or persisted. Server data, including the current user, lives in
TanStack Query. Changing pages or source components can therefore reset local
screen state.

**Session.** `RequireAuth` reads `GET /api/auth/me` (`useMeQuery`): a 401
redirects to `/login?next=<current path>`, another error offers a retry. It
also registers the API client's unauthorized handler, so any later 401 (an
expired session) clears the cache and returns to the login screen. Login and
logout clear the query cache, so one user's data never shows for another.
Roles are compared with `hasRole` (viewer < researcher < admin); the UI hides
or disables actions a role can't perform, and the API enforces them.

## 4. Data access and cache

[`apiClient.ts`](src/data/api/apiClient.ts) creates one Axios instance with
`withCredentials` and JSON content type, and no base URL: requests always go
to the frontend's own origin, and Vite's dev server and nginx proxy `/api/` to
the API. There is deliberately no setting for another API origin: the API
sends no CORS headers. The session cookie and the API's
cross-origin protection both need this single origin. Its response interceptor
returns `res.data`, so services receive the response body. Rejections become
`err.response ?? err`; a 401 from anything but login also calls the handler
registered by `RequireAuth`. `apiUrl(path, params)` builds same-origin URLs
for plain links (exports, API docs).

Each API module follows this pattern:

- `*Types.ts`: request/response contracts, handwritten from the OpenAPI spec.
- `*Service.ts`: endpoint calls; read calls accept `AbortSignal`.
- `*Queries.ts`: `useQuery`/`useMutation` hooks, keys, conditional
  enablement, and invalidation.
- `src/data/index.ts` exposes the UI-facing API.

The query client retries failed reads once (not 401s from `/auth/me`), keeps
data fresh for 30 seconds, and disables refetch on window focus. Everything
mined (dashboards, datasets and each platform's lists and data views) sits
under one `mined` prefix, grouped by platform:

```ts
["auth", "me"]
["mined", "dashboard", "github", "cards", params]
["mined", "datasets", "git", "preview", "commits", params]
["mined", "jira", "projects"]
["collections", "list"]
```

Preview hooks use `keepPreviousData` during page/filter changes. Dataset
definitions (`GET /api/{platform}/preview`) are cached for an hour.

`useCollectionsQuery` polls every five seconds while a collection is running.
When a running collection settles, and when data is removed, it invalidates
the `mined` prefix (`invalidateMinedDataQueries`), so screens show what was
mined without a list of platforms to keep in step. Starting a collection
invalidates collections and `mined` too (a collection can register
repositories or Jira sites).

`getQueryErrorMessage` reads huma's problem details (`detail`, plus
`errors[].location: message` on validation failures), then nested
`error`/`message` fields, and falls back to a caller-supplied message. Screens
use inline errors and/or shared toast helpers. Login maps a 401, and Users a
409 (a taken username), to specific messages.

## 5. API contract

[`endpoints.ts`](src/data/api/endpoints.ts) is the route catalogue. The
running API's `/api/openapi.json` and `/api/docs` are the reference; the
backend's [README](../backend/README.md) and
[architecture](../backend/architecture.md) §9 describe them. Field names
are the database column names (`github_created_at`, `first_mined_at`, ...).

| Operation | Method and path | Used by |
|---|---|---|
| Session | `POST /api/auth/login`, `POST /api/auth/logout`, `GET /api/auth/me` | Login, `RequireAuth`, sidebar |
| Own password | `POST /api/auth/password` `{current_password, new_password}` (204; a wrong current password is a 403). Ends the user's other sessions and revokes their API keys | Change password |
| Users (admin) | `GET /api/users`, `POST /api/users` `{username, password, role}`, `PATCH /api/users/{id}` `{username?, role?, is_disabled?, password?}` (409 for a taken username; a new password ends the user's sessions and revokes their API keys), `DELETE /api/users/{id}` (204); 422 for the admin's own role, status, password or account | Users |
| Platforms | `GET /api/platforms` | Credentials (credential kinds and their fields); `hosts` of each forge, to tell a repository's forge from its URL (`useForgeHosts`; github.com and gitlab.com until it loads) |
| Credentials | `GET /api/credentials` (researcher), `POST /api/credentials` `{platform, kind, label, fields}`, `POST /api/credentials/{id}/test`, `DELETE /api/credentials/{id}` (admin) | Credentials |
| Dashboard | `GET /api/{platform}/dashboard?entity=&since=&until=` | Overview cards; repository selector options (`entities`) |
| Graph | `GET /api/{platform}/dashboard/graph?…&interval=` | Overview chart |
| Date range | `GET /api/{platform}/dashboard/date-range?entity=` | Date-picker bounds |
| Datasets | `GET /api/{platform}/preview` | Which filters a section offers |
| Preview | `GET /api/{platform}/preview/{dataset}?limit=&cursor=&…` | Preview tables |
| Export | `GET /api/{platform}/export/{dataset}?format=&…` | Preview export (a plain link) |
| Collections | `GET /api/collections`, `POST /api/collections`, `POST /api/collections/{id}/cancel` | Jobs, Collect |
| Collection log | `GET /api/collections/{id}/errors?limit=1000` | Jobs (View log) |
| Repositories | `GET /api/git/preview/repositories?limit=1000&cursor=` (every page) | Jobs (repository names), Collect (known repositories), Repositories |
| Repository data | `GET /api/repositories/{id}/data`; `DELETE /api/repositories/{id}/data/{platform}/{key}` (admin; returns what remains) | Repositories |
| Jira sites and projects | `GET /api/jira/preview/sites` and `…/projects` (every page); `GET /api/jira/preview/users?site_id=&limit=1` (`count`, for the site delete dialog) | Collect (known sites and projects), Projects |
| Jira project data | `GET /api/jira/sites/{site_id}/projects/{jira_id}/data`; `DELETE …/data/{key}` (admin; returns what remains); `DELETE /api/jira/sites/{site_id}/projects/{jira_id}` and `DELETE /api/jira/sites/{site_id}` (admin; 204) | Projects |
| Delete repository | `DELETE /api/repositories/{id}` (admin; 204) | Repositories |
| Stack Overflow tags | `GET /api/stackoverflow/preview/tags?sort=name` (every page) | Collect (known tags), Tags |
| Stack Overflow tag data | `GET /api/stackoverflow/tags/{tag}/data`; `DELETE …/data/{key}` (admin; returns what remains); `DELETE /api/stackoverflow/tags/{tag}` (admin; 204) | Tags |

### Overview

A forge's overview (`ForgeOverview`) combines two dashboards scoped to the same
repository ID: its own (`github` or `gitlab`: issues, pull or merge requests,
stars, forks, ...) and `git` (commits). For all repositories, git's is scoped
with `entity=github` or `entity=gitlab`, so commits of the other forge's
repositories don't count. Cards are picked by `key` and shown with the API's `label` (with
human-readable fallbacks while loading or on failure);
`buildDashboardCardItems` distinguishes loading (`...`), failures (`Error`),
unavailable values (`-`), and successful zeros (`0`). The chart combines
git's `activity` commits series with the forge's `activity` graph:
`buildLineSeriesFromDashboardGraphs` aligns their `buckets` on their union,
with zeros where a platform has no data. If one platform's request fails while
the other succeeds, loaded cards and chart series remain visible alongside an
inline error with Retry; entity-selector failures are also shown inline with
Retry. The date pickers use the merged `minDate` (`mergeDateRanges`) and leave
`maxDate` unbounded so users can filter to later close, merge, resolution, or
comment timestamps; the interval is chosen from the selected or available
dates.

The date inputs are inclusive days; `toApiSince`/`toApiUntil` convert them to
the API's window: `since` at midnight UTC of the first day, `until` at
midnight UTC after the last (exclusive).

The Jira overview is the `jira` dashboard alone, scoped to a project
(`<site_id>:<jira_id>`, from its `entities`): its cards (projects when
unscoped, issues, open and resolved issues, comments, reporters, time spent)
and its `activity` graph. Its window applies to when issues and comments were
created.

The Stack Overflow overview is built the same way on the `stackoverflow`
dashboard, scoped to a tag (by name): its cards (tags when unscoped,
questions, answered questions, answers, accepted answers, comments,
participants) and its `activity` graph. Its window applies to when
questions, answers and comments were created; the date bounds are the
questions'.

### Preview and export

Each GitHub or GitLab section is one dataset, defined in
[`forgePreview.tsx`](src/sources/forge/forgePreview.tsx): the section ID is the
dataset's name, except `github-repositories` (`github` `repositories`) and
`github-commits` (`github` `commits`), whose names git's datasets already use,
and `gitlab-projects` (`gitlab` `projects`). The sections under "Git" are `git`
datasets, narrowed to the forge's repositories (`DatasetPreview`'s `scope`:
`host=` its hosts); the rest are the forge's own. GitHub's issues exclude pull
requests; pull requests include their conversation side. Jira's and Stack Overflow's sections
([`JiraPreview.tsx`](src/sources/jira/JiraPreview.tsx),
[`StackOverflowPreview.tsx`](src/sources/stackoverflow/StackOverflowPreview.tsx))
are their datasets, by name. Each section is its own component, so switching sections starts
with fresh filters and cursors.

Every section renders [`DatasetPreview`](src/sources/shared/DatasetPreview.tsx),
which waits for the dataset catalogue and offers the entity filter only when
the dataset's columns allow it, the date filter only when it has a time
column, and the search input only when at least one column is `searchable`,
so it never sends a parameter the dataset rejects (a 422). The date
picker is bounded by the dashboard's date range only on sections whose time
column that range describes (`dateBounds`: git's commits, files and diffs;
GitHub's issues, pull requests and releases; GitLab's issues and merge
requests; Jira's issues; Stack Overflow's
questions); elsewhere, such
as comments created after the last issue, bounds would hide valid dates, so
the picker is unrestricted. The
entity filter's options are the platform dashboard's `entities`, and the
source says how to apply one (`DatasetEntityFilter`): a
repository is `repository_id=`; a Jira project (`<site_id>:<jira_id>`) is
`site_id=&project_jira_id=`, on the datasets that have both columns; a
Stack Overflow tag is `tag_names=` (rows whose tags, or their question's,
contain it) on questions, answers and comments.
Requests send `limit` and `cursor` (see below), `search` (when searchable), `sort` (`col` or
`-col`, three-state), `since`/`until` (`YYYY-MM-DD`, until exclusive) and
the entity's columns. Columns the catalogue
marks unsortable (`sortable: false`, e.g. long text, JSON) render as plain
non-interactive headers without sort icons. Catalogue failures, missing
datasets, preview errors, and entity-selector errors render persistent inline
alerts with Retry (keeping cached rows visible on refresh failure) rather than
empty states or duplicate toasts. The response is
`{count, limit, next_cursor, results}`; columns are derived from the rows.

Paging is by keyset cursor, so pages open in order: `DatasetPreview` keys its
cursor state by the active filter/sort/page-size signature so changing any of
them resets synchronously to page 1 without sending an obsolete cursor. The
footer still numbers pages from `count`, but disables those past the last known
cursor (`maxReachablePage`), including the last page until it is reached, and
never resets pagination on failed or placeholder responses.

Export builds the same query (no paging) with `format=json|csv` and opens it
as a link: a same-origin GET with the session cookie, streamed by the API as
an attachment, so it is the currently filtered table. Export stays disabled
(and blocked inside `PreviewExportModal` if state changes while open) during
initial loading, debounced search input, active fetches, `keepPreviousData`
placeholder states, failures, or zero matching rows, so the displayed count
and applied filters always match the exported dataset. The export dialog shows
the number of matching rows and lists the filters in words (repository,
dates on the time column, search, sort), and notes that hidden columns are
still exported (`PreviewExportModal`'s optional `rowCount` and
`appliedFilters`).

### Collect

GitHub and GitLab share one collect form, `ForgeCollect`. Forge data is an
enrichment of a git repository, so it starts a `git` collection, built by
`buildForgeCollectionParameters` (`forgeCollectParameters.ts`, unit-tested):

```json
{"platform": "git", "parameters": {
  "urls": ["https://github.com/owner/repo"],
  "commits": true,
  "enrich": {"github": {"resources": ["metadata", "issues"],
                        "created_since": "2024-01-01T00:00:00Z",
                        "created_until": "2025-01-01T00:00:00Z",
                        "since": "2025-06-01T00:00:00Z"}}}}
```

- **The repository's URL picks the forge.** The form shows the repositories and
  options of the URL's `source` only. A repository is added by URL
  (`parseRepositoryInput`, unit-tested: any page, clone URL or self-managed
  host of either forge) or as a bare path of the current forge. Adding one of
  the other forge says so in the dialog, then sets `source` to it, so the
  sidebar, repositories and options switch together, and GitHub's options are
  never offered for a GitLab repository.
- **Each forge keeps its own list and options** while switching: the registry
  gives both sources the same component, so its state survives. The API
  rejects a collection that enriches repositories of two forges, so each is
  started on its own; after one starts, the form moves on to the other's
  waiting repositories, or to Jobs when there are none.
- **What to collect** is grouped by where it comes from. "From the git
  repository: Commits" sets `commits: true` (a local clone; no token).
  "File diffs" sets `diffs: true` and `commits: true`, since the API mines
  diffs with the commits; Jobs shows it as "commits with diffs".
  "From GitHub" lists `metadata`, `issues`, `pull_requests`, `commits`
  (authors and PR links), `releases` and `users`; "From GitLab" lists
  `metadata`, `issues`, `merge_requests` and `users`. Every option is optional;
  commits and repository details are selected by default. `enrich` is
  sent only when a forge option is selected, so a commits-only collection
  needs no token.
- **Dates** appear only when issues, pull or merge requests or releases are selected:
  "Created from/until" map to `created_since`/`created_until` (inclusive days
  converted to the API's window), and "Only refresh items updated since"
  (shown with issues, pull or merge requests) maps to `since`. Dates that don't apply
  to the selection are dropped.
- **Token warning:** with a forge option selected and no `active` credential
  of the forge (`GET /api/credentials`), the form warns that its items would
  fail, with a link to Credentials for admins. A GitLab token only covers its
  own instance (`base_url`), so the warning names the hosts without one.
- **Known repositories** of the forge (git's `repositories` dataset) can be
  picked in the dialog; all are sent as URLs, which the API matches to existing
  repositories.
- A summary sentence says what the button will do; Collect stays disabled
  until there is a repository and an option. Starting needs the researcher
  role; viewers see a notice and a disabled button.

Jira's collect form (`JiraCollect`) starts a `jira` collection, built by
`buildJiraCollectionParameters` (`jiraCollectParameters.ts`, unit-tested):

```json
{"platform": "jira", "parameters": {
  "site": "https://your-org.atlassian.net", "projects": ["PROJ"],
  "issue_types": ["Bug"], "created_since": "2024-01-01T00:00:00Z",
  "created_until": "2025-01-01T00:00:00Z", "since": "2025-06-01T00:00:00Z",
  "commits": true}}
```

- **Site:** one per collection. Typed as a host, URL or Atlassian site name
  (`your-org` → `https://your-org.atlassian.net`), with the sites Raise
  knows offered as suggestions; the API checks it against `JIRA_HOSTS`.
- **Projects** are added by key or by any Jira URL of the project (board,
  backlog, issue; `parseJiraUrl`), which also fills an empty site and is
  refused for another site. The dialog offers the chosen site's projects
  Raise already has.
- **Issues** are always collected with comments, changelogs, worklogs,
  links and sprints. Optional: comma-separated issue types, "Linked
  commits", the creation window and "Only refresh issues updated since"
  (`since`); unset options are left out.
- With no `active` Jira credential, the form warns that the collection would
  fail.

Stack Overflow's collect form (`StackOverflowCollect`) starts a
`stackoverflow` collection, built by `buildStackOverflowCollectionParameters`
(`stackoverflowCollectParameters.ts`, unit-tested):

```json
{"platform": "stackoverflow", "parameters": {
  "tags": ["go", "rust"], "created_since": "2024-01-01T00:00:00Z",
  "created_until": "2025-01-01T00:00:00Z", "since": "2025-06-01T00:00:00Z",
  "users": true}}
```

- **Tags** are added by name, several at once (commas or spaces,
  `[brackets]` allowed), or by a Stack Overflow tag URL
  (`parseStackOverflowTagUrl`); they are lower-cased and checked against the
  API's pattern, and the dialog offers the tags Raise already has. Collect
  stays disabled beyond the API's 100 tags.
- **Questions** are always collected with answers and comments. Optional:
  "User profiles" (`users`), the creation window and "Only refresh questions
  bumped since" (`since`), whose hint says what it misses.
- With no `active` Stack Overflow credential, the form warns that the
  collection would fail.

### Jobs (collections)

Rows are collections, newest first (the list returns a bare array; the page
loads up to 1,000 and paginates in memory). The page knows no platform: each
source registers a `CollectionDescriber` per backend platform it starts
collections on (`sourceUiModules[…].collections`; the forges' describes `git`
collections, naming `repository_ids` from git's `repositories` dataset), and
a collection of a platform no source describes shows its raw parameters.
Each row shows what the collection covers (repositories, a Jira site's
projects, Stack Overflow tags), what it mines, its creation time, progress (`jobs_done`/`jobs_expected`, plus failed
jobs) and status. `formatStatusItem` maps `running`, `completed`, `partial`
(settled with failures) and `canceled`. Researchers can cancel a running
collection, or run a settled one again: there is no restart endpoint, so this
starts a new collection with the same platform and parameters, which mines
only what is new.

Every role can open a collection's log (`CollectionLogModal`), in any status.
It lists the failed job attempts grouped by job kind, each marked "Given up"
(`is_final`) or "Retried", with its attempt, time, error message and job
arguments, and polls every five seconds while the collection runs. Rate-limit
snoozes aren't failures and don't appear.

## 6. Screen composition

**Login:** a standalone form (no sidebar). There is no self-signup; the page
says to ask an admin.

**Overview:** builds selector options from the unscoped dashboard's
`entities` (`github` or `gitlab`, `jira` for projects, `stackoverflow` for tags) and
requests cards, graphs and date bounds for each platform the source reads,
separately. `OverviewShared.ts` holds the API adapters and the interval rule. Shared
`components/overview/` components render the layout.

**Collect:** source-specific forms compose `components/collect/`, with modals
for repositories and source-specific extra controls.
`runCollectWithFeedback` handles submission toasts and navigation to Jobs.

**Preview:** a table of sections names a platform and dataset for
`DatasetPreview`, which owns filters, paging, sort, export and cell modals.
`PreviewShared.ts` handles column visibility, three-state sorting, and value
formatting. `count` drives server-side pagination.

**Jobs:** see section 5. Row actions are locked while a mutation and its
follow-up refetch run.

**Credentials:** the add form is built from `GET /api/platforms`: platforms
with credential kinds (those not mined yet are marked, and their tokens can
still be stored), a kind selector when there are several, and one input per
field (secret fields are password inputs). The API tests a credential before
answering, so the toast reports whether it works. The table shows public
fields, secret hints (`…1234`), status with the tested identity or failure
reason, the most constrained quota from the last test, and per-row re-test
and delete (with a confirmation; a deleted secret must be entered again).

**Change password:** current password, then the new one twice. The form
checks the 12-character minimum, that the new password differs from the
current one, and that both entries match; a 403 is shown as "the current
password is wrong" (it is not a session error, so the user stays on the
page). The API renews the session token, so the user stays logged in here;
their other sessions end and their API keys are revoked.

**Repositories** (`/entities?source=github` or `gitlab`): admin only. The list is git's `repositories` dataset
(every page), narrowed to the forge's hosts (GitHub's also lists repositories
on hosts of no forge) and filtered in the browser; failed loads show an inline error with
Retry (keeping the last loaded list on background refresh failure) instead of
an empty state. Selecting one loads
`GET /api/repositories/{id}/data`: each part of what was collected (git's
commits and file diffs, then the forge's parts, such as details and issues) with its item count, how many items other
repositories (forks) also contain, and when it was last collected. Destructive
actions (part removal and repository deletion, rechecked inside the modal) stay
disabled while detail data is refreshing or failed to load. Each part
has a remove button (with a confirmation naming host/path, platform, cascading
deletions and kept shared items), and the
repository a delete button whose scrollable, non-dismissible-while-pending
dialog lists what will go and needs the repository's path typed. The shared
`ModalShell` uses a native modal dialog so background controls stay inert and
focus returns to the opener on close. Both actions refresh
dashboards, previews and repository lists. A 409 (jobs of the repository still
running) is shown as a toast or inline in the dialog.

**Projects** (`/entities?source=jira`): admin only, built like Repositories
from the same `DataManagement` pieces. The list is Jira's `sites` and
`projects` datasets, projects grouped under their site and filtered in the
browser by key, name or host. Selecting a project loads its parts (issues,
comments, changelog, worklogs, issue links, sprints, linked commits), each
with a remove button; `shared_count` counts links and sprints that issues of
other projects also have, which removing keeps. Deleting a project needs its
key typed. Each site row has a delete button whose dialog lists its projects
and user count and needs the host typed. Since deleting a site deletes every
project on it, the button (and the dialog's submit) stays disabled until the
unfiltered site and project lists have loaded and neither is refreshing; if either list fails, an error
with a Retry button replaces the list, or sits above the last loaded one. A 409 means a Jira collection on
the site is still running.

**Tags** (`/entities?source=stackoverflow`): admin only, built like
Projects from the `DataManagement` pieces. The list is Stack Overflow's
`tags` dataset, filtered in the browser by name. Selecting a tag loads its
parts (questions, answers, comments), each with a remove button;
`shared_count` counts the rows under questions that also have another
collected tag, which removing keeps. Deleting a tag needs its name typed.
Removing data also deletes the users no remaining post refers to, so users
aren't a part. A 409 means a collection of the tag is still running.

**Sidebar footer:** the user with change-password and log-out buttons, then
one row with a compact **API docs** button and the theme toggle, an icon
button showing the theme it switches to.

**Users:** admin only. The user list, with a form to add or edit a user
(username, role, active or disabled, and a password of at least 12 characters
with confirmation, the API's minimum; optional when editing) and a delete
button with a confirmation. The admin's own row can't change role or status
or be deleted.

## 7. Extending the current frontend

When adding a source or section within this structure:

1. Add IDs, labels, section defaults, and options in `src/sources/index.ts`.
   The source needs its backend platform first: `registry.ts` requires every
   module for every source.
2. Use the generic API modules (`dashboard`, `datasets`, `collections`) with
   the platform's ID; add a module under `src/data/modules/` only for
   platform-specific endpoints, and expose hooks through `src/data/index.ts`.
3. For another forge, declare it in `src/sources/forge/forges.ts`,
   `forgePreview.tsx` and `parseRepositoryInput.ts`. Otherwise,
   implement overview, collect, preview and entities UI, and a
   `CollectionDescriber` for each platform it starts collections on, under
   `src/sources/<source>/`; register them in `registry.ts`. Add the
   platform's label to `platformLabels`, and key any platform-specific
   queries under `queryKeys.mined` so invalidation covers them. A new preview section is usually a
   wrapper naming a platform and dataset. Existing route shells need no
   source-specific branching.
4. Reuse screen helpers and composed UI where their contracts fit. For a new
   shared component, follow the component folder, implementation, story, and
   public `index.ts` pattern. Avoid forcing a source-specific API into a
   generic visual component.
5. Check URL defaults, switching sources/sections, empty/loading/error states,
   role limits, filter/page reset, collection submission, job actions, and
   export scope against the running API. Update both frontend docs.

## 8. Known gaps and validation limits

- Request/response types are handwritten; there is no generated OpenAPI client
  or runtime response validation. Preview rows are untyped records.
- ESLint uses typescript-eslint's `recommended` rules, not the type-aware
  ones.
- `react-refresh/only-export-components` only warns: some modules export
  helpers next to components (`DataManagement.tsx`, `CollectNotices.tsx`,
  `theme-context.tsx`, `formatDateItem.tsx`, `formatStatusItem.tsx`,
  `loginPath` in `RequireAuth.tsx`, and the `*Collections.tsx` describers), so
  editing them reloads the page instead of hot-updating it.
- `DatasetPreview.tsx` syncs cursor pagination and sort state in effects,
  with explicit `react-hooks/set-state-in-effect` exceptions.
- Vitest uses a Node environment. It covers the collection URL parsers, the
  forge, Jira and Stack Overflow collection-parameter builders, the API contract helpers
  (`shared.test.ts`, `OverviewShared.test.ts`) and the preview-export and
  destructive-action guards (`PreviewShared.test.ts`,
  `DataManagement.test.ts`); there are no rendered-page or browser end-to-end
  tests. Storybook stories are
  examples, not automated tests.
- Several form fields render their label without an accessible association,
  so screen readers and accessibility-tree tools see unnamed text boxes.
- The Jobs page loads at most the 1,000 newest collections.

## 9. Planned work

| Area | Notes |
|---|---|
| Platform catalogue | Sources and sections are hard-coded. They could be driven from `GET /api/platforms`. |

Not planned:

- **API-key screen.** Scripts create keys through `/api/auth/api-keys`
  directly.
- **Detail views** of one issue, pull request or commit with its nested data.
  Raise is for overviews and mining, and deeper analysis of the data belongs
  in external tools (through the exports). The backend's detail endpoints
  (`/api/github/repositories/{id}/issues/{number}`,
  `/api/repositories/{id}/commits/{sha}?diffs=true`, ...) stay for API
  users.

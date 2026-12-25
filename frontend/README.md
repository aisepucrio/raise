# Raise frontend

The React single-page application for Raise, a repository and mining tool for
software-engineering data. It lets users configure collections, monitor jobs,
view summary charts, and preview or export mined data from GitHub, GitLab,
Jira, and Stack Overflow.

It uses the backend in [`backend/`](../backend/): users log in with
a session cookie, the GitHub and GitLab screens read the `git` platform and
`github` or `gitlab`, the Jira screens read `jira`, and the Stack Overflow screens read
`stackoverflow`. See [ARCHITECTURE.md](ARCHITECTURE.md) for the code
organisation, API contracts, known gaps, and planned work.

## Requirements

- Node.js **22.12 or newer** on the Node 22 line, or a newer supported Node
  version. The Docker image uses Node 22; the locked Vite tooling requires
  `^20.19.0 || >=22.12.0`.
- npm and the committed [`package-lock.json`](package-lock.json).
- A running API (`api` and `worker`, see the
  [backend README](../backend/README.md)) for every screen except Storybook.
  Vite does not supply mock API responses.

## Local development

From the repository root:

```sh
cd frontend
npm ci
```

Start the API on `http://localhost:8000` (backend README, Development),
then Vite:

```sh
npm run dev
```

Open `http://localhost:5173` (or the port Vite reports if that port is
occupied) and log in. The script binds to `0.0.0.0`.

The dev server proxies `/api/` and `/healthz` to the API, so the browser
talks to one origin. This is required: the session cookie belongs to that
origin, and the API rejects browser writes from any other origin and sends no
CORS headers, so there is no setting to call the API on another origin. If the
API isn't on `localhost:8000`, set `API_PROXY_TARGET` (for example in
`frontend/.env.local`).

There is no self-signup. The API creates the first admin from
`ADMIN_USERNAME`/`ADMIN_PASSWORD` in the root `.env` (backend README); admins
then add other users on the **Users** screen.

### Configuration

| Variable | Purpose |
|---|---|
| `API_PROXY_TARGET` | Where `npm run dev` proxies `/api/` and `/healthz`. Default `http://localhost:8000`; Compose sets `http://api:8000`. Read by `vite.config.js` only, never bundled. |
| `IS_DEBUG` | Used only by the container's `run.sh`. The exact string `False` selects the build watcher; any other value selects the Vite dev server. |

The bundle reads no environment variables: the API is always on the same
origin. Restart the dev server after changing an env file. Vite would embed any
`VITE_*` value in the public bundle, so mining credentials belong on the
backend, never in frontend environment variables.

## Commands and checks

Run these from `frontend/`:

| Command | Purpose |
|---|---|
| `npm run dev` | Vite development server, normally port 5173. |
| `npm run build` | Type-check, then build static assets into `dist/`. |
| `npm run preview` | Serve the built `dist/` locally, normally port 4173. Run the build first. |
| `npm run start` | Run `vite build --watch`; writes `dist/` as files change. **Does not start an HTTP server.** |
| `npm test` | Run Vitest once in the Node environment. |
| `npm run test:watch` | Run Vitest in watch mode. |
| `npm run typecheck` | Type-check the application and stories with `tsc --noEmit`. |
| `npm run lint` | Run ESLint (with typescript-eslint and the React hooks rules) over JS and TS. |
| `npm run format` | Format the code with Prettier (default options; Markdown is left as written). |
| `npm run format:check` | Report files that Prettier would change. |
| `npm run storybook` | Start the component catalogue on port 6006. |
| `npm run build-storybook` | Build the static catalogue into `storybook-static/`. |

For frontend changes, run `npm run format`, `npm run typecheck`,
`npm run lint`, `npm test` and `npm run build`. CI (the `frontend` job in
[`.github/workflows/tests.yml`](../.github/workflows/tests.yml)) runs these
(checking formatting instead of rewriting it) and `npm run build-storybook`,
and fails on unformatted files, any type error, or any lint error. For
shared UI changes, also inspect the relevant Storybook stories.

`npm run start` (the Docker production path) runs `vite build --watch` without
type-checking. The unit suite covers collection URL parsers, the forge,
Jira and Stack Overflow collection-parameter builders, the API contract helpers (date windows,
dataset query strings, dashboard cards and series) and the export and delete
guards; it does not test rendered pages or end-to-end flows. See the architecture document's
[known gaps](ARCHITECTURE.md#8-known-gaps-and-validation-limits).

## Using the application

| Route | Purpose |
|---|---|
| `/login` | The only public route. Other routes redirect here without a session and return to the requested page after logging in. |
| `/` or `/overview?source=github` | Summary cards and time-series charts; filter by repository (Jira: project; Stack Overflow: tag) and dates. |
| `/collect?source=github` | Configure and start mining (researcher or admin): add GitHub or GitLab repositories by URL, choose what to collect (commits need no token; GitHub and GitLab data needs one), optionally limit issues, pull or merge requests by date. The options follow the repository's URL: adding a GitLab one switches the screen to GitLab (`source=gitlab`), and back. On Jira (`source=jira`): a site, its projects (by key or any Jira URL), optional issue types, dates and linked commits; it needs a Jira token. On Stack Overflow: tags (by name or tag URL), optional user profiles and dates; it needs a Stack Overflow key. Successful submission opens Jobs. |
| `/preview?source=github&section=issues` | Every git and GitHub dataset, grouped in the sidebar under Git and GitHub (GitLab: likewise; Jira and Stack Overflow: every dataset of the platform). Browse server-paginated data, search, sort, hide columns, inspect cells, and export the filtered table as JSON or CSV. |
| `/jobs` | Collections with their progress, polled every five seconds while one runs; view a collection's error log, cancel running ones or run a settled one again. |
| `/credentials` | Researchers see the lab's platform tokens (status, quota left, secret hints); admins add, re-test and delete them. Tokens are tested as they are added. |
| `/entities?source=github` | Admin only. Named after what the platform mines from: **Repositories** on GitHub and GitLab, **Projects** on Jira, **Tags** on Stack Overflow. On GitHub and GitLab: list the platform's repositories, see what was collected for each (items per kind of data, shared with forks, last collected), remove one kind of data, or delete a repository with everything collected for it. On Jira: the same for projects, grouped by site, and deleting a whole site with its projects and users. On Stack Overflow: the same for tags; questions another collected tag also has are kept. |
| `/users` | Admin only: list users; add them, edit them (username, role, active or disabled, password reset) and delete them. Admins can't change their own role or status or delete themselves. |
| `/password` | Any user: change their own password (current password, then the new one twice). Opened from the lock button next to **Log out**. |

Supported `source` values are `github`, `gitlab`, `jira`, and `stackoverflow`. The default
is GitHub. Preview sections and URL normalisation are documented in
[ARCHITECTURE.md](ARCHITECTURE.md#3-routing-and-state).

## Containers and serving the build

The root [`docker-compose.yaml`](../docker-compose.yaml) runs the frontend
together with the [backend](../backend/README.md). It reads the root
`.env` but passes only `IS_DEBUG` to the frontend container, sets
`API_PROXY_TARGET=http://api:8000`, and publishes port 5173 for development.
The [frontend Dockerfile](Dockerfile) uses Node 22 Alpine; [`run.sh`](run.sh)
runs `npm install` on startup before selecting dev server or build watcher.

In the Compose production profile, nginx serves the shared `frontend_dist`
volume on port 8080. Set `IS_DEBUG=False` so the frontend writes `dist/` and
start the profile from the repository root:

```sh
docker compose --profile production up --build
```

[`nginx.conf`](../nginx.conf) falls back to `index.html` for client-side routes
and proxies `/api/` to the API (`api:8000`), so the frontend and the API
share one origin.

For another static host, serve `dist/`, provide an `index.html` fallback for
routes such as `/preview`, and route API requests to the configured backend.
`npm run preview` is a local build check, not the production serving setup.

## Where to read next

- [Frontend architecture](ARCHITECTURE.md).
- [Backend setup and configuration](../backend/README.md).
- [Backend architecture and HTTP conventions](../backend/architecture.md).
- [Database schema and field naming](../backend/database.md).

Keep this README in sync with commands, configuration, and serving changes;
update ARCHITECTURE.md when routes, source modules, or API contracts change.

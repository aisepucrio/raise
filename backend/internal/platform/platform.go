// Package platform defines the contracts every mining platform implements.
//
// A platform is a vertical slice: its API client, credential test, job args,
// workers, persistence and HTTP routes live in its own package. The rest of
// the application only talks to platforms through these interfaces, so adding
// a platform means adding a package and one line in app/registry.go.
//
// Capabilities are optional interfaces checked with type assertions:
//
//   - Credentialed: the platform uses API credentials managed by the
//     credential layer (and knows how to test them).
//   - Source: the platform can start a collection on its own (git, jira,
//     stackoverflow). Forges (github, gitlab) instead enrich git
//     repositories; see the Enricher interface in platform/git.
//   - Hosted: the platform hosts repositories (forges).
//   - Dashboarder: the platform has an overview dashboard, served in the
//     shared format of dashboard.go.
//   - DatasetProvider: the platform's tables can be previewed and exported,
//     with the shared filters of dataset.go.
package platform

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"raise/internal/jobkit"
)

type ID string

type Platform interface {
	ID() ID
	// RegisterWorkers adds the platform's River workers.
	RegisterWorkers(w *river.Workers)
	// Queues the platform's jobs run on, with their concurrency.
	Queues() map[string]river.QueueConfig
	// RegisterRoutes adds lookup/dashboard/export operations.
	RegisterRoutes(api huma.API)
}

type Credentialed interface {
	Platform
	CredentialKinds() []CredentialKind
	// TestCredential checks a credential against the live API. It returns an
	// error only for infrastructure failures; a rejected credential is a
	// TestResult with OK=false.
	TestCredential(ctx context.Context, c Credential) (TestResult, error)
}

type Source interface {
	Platform
	// StartCollection validates params and enqueues the root jobs of a
	// collection inside tx. Invalid params must wrap apperr.ErrInvalid.
	StartCollection(ctx context.Context, tx pgx.Tx, enq jobkit.Enqueuer, params json.RawMessage) error
}

// Hosted is a platform that hosts repositories. Clients use Hosts to tell from
// a repository's URL which platform it belongs to.
type Hosted interface {
	Platform
	Hosts() []string
}

// Scheduler is a platform with periodic housekeeping jobs, which the worker
// schedules (e.g. removing the mirrors of deleted repositories, work the API
// can't do because only the worker has the mirror volume).
type Scheduler interface {
	Platform
	PeriodicJobs() []*river.PeriodicJob
}

// CredentialKind describes one type of credential a platform accepts. The
// frontend renders the "add credential" form from Fields.
type CredentialKind struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Fields      []Field `json:"fields"`
}

type Field struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Secret   bool   `json:"secret"`
	Optional bool   `json:"optional,omitempty"`
}

// Credential is a decrypted credential, handed to platform code only.
type Credential struct {
	ID       int64
	Platform ID
	Kind     string
	Public   map[string]string
	Secret   map[string]string
}

// Field returns a public or secret field value.
func (c Credential) Field(name string) string {
	if v, ok := c.Secret[name]; ok {
		return v
	}
	return c.Public[name]
}

type Quota struct {
	Scope             string    `json:"scope"`
	RequestLimit      int       `json:"request_limit"`
	RequestsRemaining int       `json:"requests_remaining"`
	ResetsAt          time.Time `json:"resets_at"`
}

type TestResult struct {
	OK       bool    `json:"ok"`
	Reason   string  `json:"reason,omitempty"`
	Identity string  `json:"identity,omitempty"`
	Quotas   []Quota `json:"quotas,omitempty"`
}

// Lease is a credential checked out of the pool for one or a few requests.
type Lease interface {
	Credential() Credential
	// Report records the quota observed in an API response.
	Report(ctx context.Context, q Quota) error
	// Cooldown marks the credential's account cooled down until the given time
	// (e.g. after a GitHub secondary rate limit), so other workers skip it.
	Cooldown(ctx context.Context, until time.Time) error
	// Invalidate takes the credential out of rotation (e.g. after a 401).
	Invalidate(ctx context.Context, reason string) error
}

// Leaser hands out credentials. Implemented by credential.Pool. When no
// credential has quota it returns *jobkit.RateLimitedError; when none exist it
// returns an error wrapping jobkit.ErrNoCredential.
type Leaser interface {
	// Lease picks the credential with the most quota left in scope.
	Lease(ctx context.Context, platform ID, scope string) (Lease, error)
	// Candidates lists the platform's active credentials, by ID. A platform
	// whose credentials can see different data (Jira accounts with different
	// permissions) picks one and pins it with LeaseID, so every job of a
	// collection sees the same data.
	Candidates(ctx context.Context, platform ID) ([]int64, error)
	// LeaseID leases one credential. While it is exhausted in scope it
	// returns *jobkit.RateLimitedError; once it is invalid or deleted, an
	// error wrapping jobkit.ErrNoCredential.
	LeaseID(ctx context.Context, platform ID, scope string, id int64) (Lease, error)
}

// Deps are the shared dependencies handed to every platform constructor.
type Deps struct {
	DB          *pgxpool.Pool
	Credentials Leaser
	HTTP        *http.Client
	Logger      *slog.Logger
}

// DataPart is one kind of mined data that an admin can review and remove on
// its own: a part of a git repository (git.Enricher), of a Jira project or
// of a Stack Overflow tag.
type DataPart struct {
	Platform    ID     `json:"platform"`
	Key         string `json:"key" doc:"Unique within the platform; the path segment that removes it"`
	Label       string `json:"label"`
	Description string `json:"description" doc:"What it holds, and what removing it also removes"`
	ItemCount   int64  `json:"item_count"`
	// SharedCount counts items that other repositories (forks) or projects
	// also contain. Removing the part keeps them for those.
	SharedCount int64      `json:"shared_count" doc:"Items other repositories or projects also contain; removing the part keeps them"`
	LastMinedAt *time.Time `json:"last_mined_at"`
}

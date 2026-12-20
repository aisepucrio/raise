// Package stackoverflow is a standalone source: it mines the questions of
// Stack Overflow tags, with their answers, comments and users, through the
// Stack Exchange API (v2.3).
package stackoverflow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"raise/internal/apperr"
	"raise/internal/jobkit"
	"raise/internal/platform"
	"raise/internal/platform/stackoverflow/sqlc"
)

const ID platform.ID = "stackoverflow"

type Config struct {
	// Concurrency is the queue's worker count. Stack Exchange drops every
	// request from an IP that sends more than 30 a second, so keep it low.
	Concurrency int
	// APIURL is the Stack Exchange API's base URL (DefaultAPIURL).
	APIURL string
}

type Platform struct {
	cfg    Config
	deps   platform.Deps
	q      *sqlc.Queries
	client *Client
}

var (
	_ platform.Credentialed = (*Platform)(nil)
	_ platform.Source       = (*Platform)(nil)
)

func New(deps platform.Deps, cfg Config) *Platform {
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 5
	}
	if cfg.APIURL == "" {
		cfg.APIURL = DefaultAPIURL
	}
	return &Platform{cfg: cfg, deps: deps, q: sqlc.New(deps.DB), client: NewClient(deps.HTTP, cfg.APIURL, deps.Credentials)}
}

func (p *Platform) ID() platform.ID { return ID }

func (p *Platform) Queues() map[string]river.QueueConfig {
	return map[string]river.QueueConfig{queue: {MaxWorkers: p.cfg.Concurrency}}
}

func (p *Platform) RegisterWorkers(w *river.Workers) {
	river.AddWorker(w, &planTagWorker{p: p})
	river.AddWorker(w, &listQuestionsWorker{p: p})
	river.AddWorker(w, &fetchUsersWorker{p: p})
	river.AddWorker(w, &drainUsersWorker{p: p})
}

// CollectParams are the params of a Stack Overflow collection: the
// questions of one or more tags, each mined on its own (a question with
// several of the tags is stored once).
type CollectParams struct {
	Tags []string `json:"tags" doc:"Tags whose questions are mined, e.g. [\"go\", \"rust\"]"`
	// The creation window, as for GitHub and Jira: created_since
	// inclusive, created_until exclusive.
	CreatedSince *time.Time `json:"created_since,omitempty"`
	CreatedUntil *time.Time `json:"created_until,omitempty"`
	// Since mines only the questions Stack Overflow bumped since then (a
	// new answer, an edit of the question or an answer, a bounty, a
	// reopening), with everything under them: an incremental run. Changes
	// that don't bump a question are missed: comments, votes, deleted and
	// accepted answers, closing. A run without since picks them up.
	Since *time.Time `json:"since,omitempty" doc:"Only questions bumped since then (new answers, edits); misses new comments, votes, deleted or accepted answers and closing"`
	// Users also fetches the full profile of every user the mined posts
	// refer to and that has none yet (one request per 100 users).
	Users bool `json:"users,omitempty"`
}

// maxCollectionTags bounds a collection, whose root jobs are all enqueued
// in the request's transaction.
const maxCollectionTags = 100

// tagRE matches Stack Overflow tag names: lower case letters, digits and
// + # . -, at most 35 characters.
var tagRE = regexp.MustCompile(`^[a-z0-9+#.-]{1,35}$`)

func (p *Platform) StartCollection(ctx context.Context, tx pgx.Tx, enq jobkit.Enqueuer, raw json.RawMessage) error {
	params, err := parseParams(raw)
	if err != nil {
		return fmt.Errorf("%w: %v", apperr.ErrInvalid, err)
	}
	// Shared, in sorted order: a deletion of a tag waits for this
	// collection to commit, then sees its jobs (handlers.go).
	locked := slices.Clone(params.Tags)
	slices.Sort(locked)
	for _, tag := range locked {
		if err := jobkit.LockScope(ctx, tx, tagLockScope, tag, false); err != nil {
			return err
		}
	}
	jobs := make([]river.InsertManyParams, len(params.Tags))
	for i, tag := range params.Tags {
		jobs[i] = jobkit.Job(PlanTagArgs{
			Tag: tag, CreatedSince: params.CreatedSince, CreatedUntil: params.CreatedUntil, Since: params.Since,
			Users: params.Users,
		})
	}
	_, err = enq.Enqueue(ctx, tx, jobs...)
	return err
}

// parseParams validates and normalises a collection's params: lower-case
// tags without duplicates.
func parseParams(raw json.RawMessage) (CollectParams, error) {
	var params CollectParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&params); err != nil {
		return params, err
	}
	if len(params.Tags) == 0 {
		return params, fmt.Errorf("tags is required")
	}
	if len(params.Tags) > maxCollectionTags {
		return params, fmt.Errorf("%d tags, more than %d per collection", len(params.Tags), maxCollectionTags)
	}
	var tags []string
	for _, t := range params.Tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if !tagRE.MatchString(t) {
			return params, fmt.Errorf("%q is not a Stack Overflow tag", t)
		}
		if !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	params.Tags = tags
	if params.CreatedSince != nil && params.CreatedUntil != nil && !params.CreatedSince.Before(*params.CreatedUntil) {
		return params, fmt.Errorf("created_since must be before created_until")
	}
	return params, nil
}

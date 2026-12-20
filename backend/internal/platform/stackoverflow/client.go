package stackoverflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"raise/internal/jobkit"
	"raise/internal/platform"
)

const (
	// DefaultAPIURL is the Stack Exchange API.
	DefaultAPIURL = "https://api.stackexchange.com/2.3"
	// site is the Stack Exchange site every request names. Only Stack
	// Overflow is supported (database.md).
	site = "stackoverflow"
	// scope is the quota scope: one daily request quota per key.
	scope = "api"
	// maxLeaseAttempts bounds how many credentials one request tries
	// before giving up (each rejected key moves on to the next).
	maxLeaseAttempts = 3
	// defaultWait is the back-off for throttles that don't say how long.
	defaultWait = time.Minute
)

// Filters name the fields a response includes. Stack Exchange recommends
// creating them once and baking them in: they are immutable, and were made
// with /filters/create (base=default, unsafe=true, so text is returned as
// written rather than HTML-encoded) and these includes:
const (
	// questionFilter: question.{body, body_markdown, up_vote_count,
	// down_vote_count, favorite_count, comment_count, answers, comments},
	// answer.{body, body_markdown, up_vote_count, down_vote_count,
	// comment_count, comments, link}, comment.{body, body_markdown,
	// post_type, link}. Embedded answers and comments are complete lists.
	questionFilter = "tvdphAWpCmQIKFnVpOOTepy9u.VT)O1CS4xWUY-fA.a"
	// userFilter: user.{about_me, answer_count, question_count, view_count,
	// up_vote_count, down_vote_count}.
	userFilter = "nFzTOPGAOEckIzKQSWmIyC"
	// tagFilter: tag.{last_activity_date, synonyms}.
	tagFilter = "Dh6gvXqpGDFcXbJQm"
)

var errRetryCredential = errors.New("retry with another credential")

// Client calls the Stack Exchange API with pooled credentials. Every key
// sees the same public data, so each request leases the key with the most
// quota left, as GitHub's client does.
type Client struct {
	http    *http.Client
	base    string
	leaser  platform.Leaser
	now     func() time.Time
	limiter *rate.Limiter

	// backoff holds, per method, when it may be called again. Stack
	// Exchange sets backoff on any response and requires waiting that long
	// before calling the same method; jobs snooze until then. It is per
	// worker process, which is enough for one process per IP.
	mu      sync.Mutex
	backoff map[string]time.Time
}

func NewClient(hc *http.Client, base string, leaser platform.Leaser) *Client {
	return &Client{
		http:    hc,
		base:    strings.TrimSuffix(base, "/"),
		leaser:  leaser,
		now:     time.Now,
		limiter: rate.NewLimiter(rate.Limit(20), 5),
		backoff: map[string]time.Time{},
	}
}

// wrapper is the common response wrapper.
type wrapper struct {
	Items          json.RawMessage `json:"items"`
	HasMore        bool            `json:"has_more"`
	QuotaMax       int             `json:"quota_max"`
	QuotaRemaining int             `json:"quota_remaining"`
	Backoff        int             `json:"backoff"`
	ErrorID        int             `json:"error_id"`
	ErrorName      string          `json:"error_name"`
	ErrorMessage   string          `json:"error_message"`
}

// Get calls path with params and decodes the response's items into out. It
// reports whether there are more items. method names the API method for
// backoff (e.g. "/users/{ids}" for path "/users/1;2").
func (c *Client) Get(ctx context.Context, method, path string, params url.Values, out any) (bool, error) {
	if until, ok := c.backingOff(method); ok {
		return false, &jobkit.RateLimitedError{Platform: string(ID), ResetAt: until, Exact: true}
	}
	var lastErr error
	for range maxLeaseAttempts {
		if err := c.limiter.Wait(ctx); err != nil {
			return false, err
		}
		// Recheck after pacing and on rotation in case another response
		// established a method backoff while we waited.
		if until, ok := c.backingOff(method); ok {
			return false, &jobkit.RateLimitedError{Platform: string(ID), ResetAt: until, Exact: true}
		}
		lease, err := c.leaser.Lease(ctx, ID, scope)
		if err != nil {
			return false, err
		}
		hasMore, err := c.get(ctx, lease, method, path, params, out)
		if !errors.Is(err, errRetryCredential) {
			return hasMore, err
		}
		lastErr = err
	}
	return false, lastErr
}

func (c *Client) get(ctx context.Context, lease platform.Lease, method, path string, params url.Values, out any) (bool, error) {
	q := maps.Clone(params)
	if q == nil {
		q = url.Values{}
	}
	q.Set("site", site)
	setAuth(q, lease.Credential())
	cred := lease.Credential()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return false, redactError(path, err, cred)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "raise-miner")
	start := time.Now()
	// The transport asks for gzip, which Stack Exchange always sends, and
	// decompresses it.
	resp, err := c.http.Do(req)
	if err != nil {
		jobkit.RecordAPICall(ctx, time.Since(start), 0, false)
		return false, redactError(path, err, cred)
	}
	defer resp.Body.Close()

	var w wrapper
	if err := json.NewDecoder(resp.Body).Decode(&w); err != nil {
		jobkit.RecordAPICall(ctx, time.Since(start), 0, false)
		if resp.StatusCode == http.StatusTooManyRequests {
			return false, &jobkit.RateLimitedError{Platform: string(ID), ResetAt: c.now().Add(defaultWait)}
		}
		return false, fmt.Errorf("unexpected response from Stack Exchange: %s", resp.Status)
	}
	jobkit.RecordAPICall(ctx, time.Since(start), w.QuotaRemaining, w.QuotaMax > 0)
	if w.QuotaMax > 0 {
		_ = lease.Report(ctx, platform.Quota{
			Scope: scope, RequestLimit: w.QuotaMax, RequestsRemaining: w.QuotaRemaining, ResetsAt: nextQuotaReset(c.now()),
		})
	}
	if w.Backoff > 0 {
		c.setBackoff(method, c.now().Add(time.Duration(w.Backoff)*time.Second))
	}
	if w.ErrorID != 0 {
		return false, c.classify(ctx, lease, w)
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("unexpected response from Stack Exchange: %s", resp.Status)
	}
	if err := json.Unmarshal(w.Items, out); err != nil {
		return false, fmt.Errorf("decode Stack Exchange items: %w", err)
	}
	return w.HasMore, nil
}

// throttleWait finds the wait in a throttle_violation message, e.g. "too
// many requests from this IP, more requests available in 82739 seconds".
var throttleWait = regexp.MustCompile(`available in (\d+) seconds?`)

// classify maps an error response (error-handling in the API docs).
func (c *Client) classify(ctx context.Context, lease platform.Lease, w wrapper) error {
	cred := lease.Credential().ID
	msg := fmt.Sprintf("Stack Exchange error %d %s: %s", w.ErrorID, w.ErrorName, w.ErrorMessage)
	switch w.ErrorID {
	case 502: // throttle_violation: a request rate or the daily quota was exceeded.
		reset := c.now().Add(defaultWait)
		if m := throttleWait.FindStringSubmatch(w.ErrorMessage); m != nil {
			if secs, err := strconv.Atoi(m[1]); err == nil {
				reset = c.now().Add(time.Duration(max(secs, 1)) * time.Second)
			}
		}
		// Recorded via Cooldown so monotonic primary quota reconciliation
		// (which resets at midnight) never discards a shorter throttle wait.
		_ = lease.Cooldown(ctx, reset)
		_ = lease.Report(ctx, platform.Quota{Scope: scope, RequestsRemaining: 0, ResetsAt: reset})
		return &jobkit.RateLimitedError{Platform: string(ID), ResetAt: reset}
	case 503: // temporarily_unavailable: back off.
		return &jobkit.RateLimitedError{Platform: string(ID), ResetAt: c.now().Add(defaultWait)}
	case 401, 402, 403, 405, 406: // the access token is missing, invalid or compromised.
		_ = lease.Invalidate(ctx, msg)
		return fmt.Errorf("credential %d: %s: %w", cred, msg, errRetryCredential)
	case 400: // bad_parameter, which includes an unknown key.
		if p := strings.ToLower(w.ErrorMessage); strings.Contains(p, "key") || strings.Contains(p, "access_token") {
			_ = lease.Invalidate(ctx, msg)
			return fmt.Errorf("credential %d: %s: %w", cred, msg, errRetryCredential)
		}
		return fmt.Errorf("%w: %s", jobkit.ErrPermanent, msg)
	case 404: // no_method: retrying sends the same request.
		return fmt.Errorf("%w: %s", jobkit.ErrPermanent, msg)
	}
	return errors.New(msg) // internal_error and anything new: retried
}

func (c *Client) backingOff(method string) (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	until, ok := c.backoff[method]
	if ok && !c.now().Before(until) {
		delete(c.backoff, method)
		return time.Time{}, false
	}
	return until, ok
}

func (c *Client) setBackoff(method string, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if until.After(c.backoff[method]) {
		c.backoff[method] = until
	}
}

// redactError keeps the credential out of an error from building or sending
// a request. Stack Exchange only takes the key and access token in the
// query string, and Go's errors quote the whole URL ("Get \"https://…?key=…\":
// …"), while job errors are stored and served
// (/api/collections/{id}/errors) and logged. The URL is replaced by path,
// which holds no secret; the cause is kept, and stays matchable with
// errors.Is (timeouts, cancellation) unless it too quotes a secret.
func redactError(path string, err error, cred platform.Credential) error {
	op := "Get"
	var ue *url.Error
	if errors.As(err, &ue) {
		op, err = ue.Op, ue.Err
	}
	wrapped := fmt.Errorf("request to Stack Exchange: %s %s: %w", op, path, err)
	msg := wrapped.Error()
	redacted := msg
	for _, name := range []string{"key", "access_token"} {
		if v := cred.Field(name); v != "" {
			redacted = strings.ReplaceAll(redacted, v, "[REDACTED]")
			redacted = strings.ReplaceAll(redacted, url.QueryEscape(v), "[REDACTED]")
		}
	}
	if redacted != msg {
		return errors.New(redacted)
	}
	return wrapped
}

// setAuth adds the credential's key, and its access token if it has one
// (a token gets its own daily quota instead of sharing the IP's).
func setAuth(q url.Values, c platform.Credential) {
	q.Set("key", c.Field("key"))
	if t := c.Field("access_token"); t != "" {
		q.Set("access_token", t)
	}
}

// nextQuotaReset is when daily quotas reset: midnight UTC.
func nextQuotaReset(now time.Time) time.Time {
	return now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
}

package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"raise/internal/jobkit"
	"raise/internal/platform"
)

const defaultHost = "gitlab.com"

// maxLeaseAttempts bounds how many credentials one request tries before
// giving up (each 401 or 429 moves on to the next credential).
const maxLeaseAttempts = 3

// defaultRetryAfter is the back-off for a rate limit that doesn't say when to
// retry. GitLab's burst limits are per minute.
const defaultRetryAfter = time.Minute

var errRetryCredential = errors.New("retry with another credential")

// ErrQueryTooLarge means GitLab gave up executing a query: it timed out, or
// it exceeds the instance's complexity limit. A smaller batch is likely to
// work.
var ErrQueryTooLarge = errors.New("GitLab query too large")

// Client is a GraphQL client for the allowed GitLab instances. It leases a
// credential per request from the pool, of the instance being called, and
// feeds observed rate limits back into it.
type Client struct {
	http   *http.Client
	leaser platform.Leaser
	hosts  []string
	// credentialHosts caches each credential's instance by credential ID
	// (int64 → string). Credentials can't be edited, so it never goes stale.
	credentialHosts sync.Map
}

func NewClient(hc *http.Client, leaser platform.Leaser, hosts []string) *Client {
	return &Client{http: hc, leaser: leaser, hosts: hosts}
}

type gqlError struct {
	Message string `json:"message"`
}

// GraphQLError is a response with errors that aren't recognised.
type GraphQLError struct{ Errors []gqlError }

func (e *GraphQLError) Error() string {
	msgs := make([]string, len(e.Errors))
	for i, ge := range e.Errors {
		msgs[i] = ge.Message
	}
	return "GitLab GraphQL: " + strings.Join(msgs, "; ")
}

// Query runs a GraphQL query on host and decodes its data into out. Objects
// that don't exist, or that the credential can't read, are null in out.
func (c *Client) Query(ctx context.Context, host, query string, vars map[string]any, out any) error {
	var lastErr error
	for range maxLeaseAttempts {
		lease, err := c.lease(ctx, host)
		if err != nil {
			return err
		}
		err = c.query(ctx, lease, host, query, vars, out)
		if !errors.Is(err, errRetryCredential) {
			return err
		}
		lastErr = err
	}
	return lastErr
}

// lease picks a credential of host at random. The pool can't filter by
// instance, so candidates are leased by ID; a token must never be sent to
// another instance. The quota scope is the host: usernames, which identify
// accounts in cooldowns, are only unique within one.
func (c *Client) lease(ctx context.Context, host string) (platform.Lease, error) {
	// Checked here too, and not only when the collection starts: the host
	// comes from job args.
	if !slices.Contains(c.hosts, host) {
		return nil, fmt.Errorf("%w: %s is not an allowed GitLab host (GITLAB_HOSTS)", jobkit.ErrPermanent, host)
	}
	ids, err := c.leaser.Candidates(ctx, ID)
	if err != nil {
		return nil, err
	}
	rand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	var limited *jobkit.RateLimitedError
	for _, id := range ids {
		if known, ok := c.credentialHosts.Load(id); ok && known != host {
			continue
		}
		lease, err := c.leaser.LeaseID(ctx, ID, host, id)
		var rl *jobkit.RateLimitedError
		switch {
		case errors.As(err, &rl):
			if limited == nil || rl.ResetAt.Before(limited.ResetAt) {
				limited = rl
			}
			continue
		case errors.Is(err, jobkit.ErrNoCredential): // invalidated since listed
			continue
		case err != nil:
			return nil, err
		}
		credHost, err := credentialHost(lease.Credential())
		if err != nil {
			credHost = "" // malformed: never matches
		}
		c.credentialHosts.Store(id, credHost)
		if credHost == host {
			return lease, nil
		}
	}
	if limited != nil {
		return nil, limited
	}
	return nil, fmt.Errorf("%w for GitLab instance %s", jobkit.ErrNoCredential, host)
}

// credentialHost is the instance a credential belongs to: its base_url's
// host, or gitlab.com. Repositories are identified by host alone, so a port
// or path (GitLab under a relative URL) can't be supported.
func credentialHost(cred platform.Credential) (string, error) {
	raw := strings.TrimSpace(cred.Field("base_url"))
	if raw == "" {
		return defaultHost, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" {
		return "", fmt.Errorf("must be an https URL without a path, such as https://gitlab.example.com, got %q", raw)
	}
	return strings.ToLower(u.Host), nil
}

func (c *Client) query(ctx context.Context, lease platform.Lease, host, query string, vars map[string]any, out any) error {
	start := time.Now()
	resp, err := c.post(ctx, host, lease.Credential().Field("token"), query, vars)
	if err != nil {
		jobkit.RecordAPICall(ctx, time.Since(start), 0, false)
		return err
	}
	defer resp.Body.Close()

	quota, hasQuota := parseQuota(resp.Header, host)
	jobkit.RecordAPICall(ctx, time.Since(start), quota.RequestsRemaining, hasQuota)
	if hasQuota {
		_ = lease.Report(ctx, quota)
	}
	credID := lease.Credential().ID

	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		_ = lease.Invalidate(ctx, "rejected by GitLab (401)")
		return fmt.Errorf("credential %d: %w", credID, errRetryCredential)
	case resp.StatusCode == http.StatusTooManyRequests,
		resp.StatusCode == http.StatusServiceUnavailable && resp.Header.Get("Retry-After") != "":
		rl := &jobkit.RateLimitedError{Platform: string(ID), ResetAt: time.Now().Add(retryAfter(resp.Header))}
		_ = lease.Cooldown(ctx, rl.ResetAt)
		return fmt.Errorf("credential %d rate limited: %w: %w", credID, errRetryCredential, rl)
	case resp.StatusCode == http.StatusForbidden:
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("%w: GitLab returned %s: %s", jobkit.ErrPermanent, resp.Status, msg)
	case resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusGatewayTimeout:
		return fmt.Errorf("%w (%s)", ErrQueryTooLarge, resp.Status)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("unexpected response from GitLab: %s", resp.Status)
	}
	return decode(resp.Body, out)
}

// post sends a query with the given token. Credential tests call it
// directly, bypassing the pool: they must use the credential under test.
func (c *Client) post(ctx context.Context, host, token, query string, vars map[string]any) (*http.Response, error) {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+host+"/api/graphql", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "raise-miner")
	req.Header.Set("Authorization", "Bearer "+token)
	hc := *c.http
	hc.CheckRedirect = sameOrigin
	return hc.Do(req)
}

// sameOrigin refuses redirects to another host or to plain HTTP. net/http
// would keep sending the token to subdomains and over HTTP.
func sameOrigin(req *http.Request, via []*http.Request) error {
	if from := via[0].URL; req.URL.Host != from.Host || req.URL.Scheme != from.Scheme {
		return fmt.Errorf("%w: GitLab at %s redirects to %s://%s", jobkit.ErrPermanent, from.Host, req.URL.Scheme, req.URL.Host)
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}

func decode(body io.Reader, out any) error {
	var envelope struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlError      `json:"errors"`
	}
	if err := json.NewDecoder(body).Decode(&envelope); err != nil {
		return fmt.Errorf("decode GraphQL response: %w", err)
	}
	if len(envelope.Errors) > 0 {
		gerr := &GraphQLError{Errors: envelope.Errors}
		msg := strings.ToLower(gerr.Error())
		switch {
		case strings.Contains(msg, "timeout"), strings.Contains(msg, "timed out"), strings.Contains(msg, "exceeds max complexity"):
			return fmt.Errorf("%w: %w", ErrQueryTooLarge, gerr)
		case strings.Contains(msg, "don't have permission"):
			return fmt.Errorf("%w: %w", jobkit.ErrPermanent, gerr)
		}
		return gerr
	}
	if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return errors.New("GitLab GraphQL: response has no data")
	}
	if err := json.Unmarshal(envelope.Data, out); err != nil {
		return fmt.Errorf("decode GraphQL data: %w", err)
	}
	return nil
}

// retryAfter reads Retry-After in seconds, defaulting when it is missing.
func retryAfter(h http.Header) time.Duration {
	if secs, err := strconv.Atoi(h.Get("Retry-After")); err == nil && secs >= 0 {
		return time.Duration(max(secs, 1)) * time.Second
	}
	return defaultRetryAfter
}

// parseQuota reads GitLab's RateLimit-* headers. RateLimit-Limit is scaled to
// a minute even when the window is longer, so it can be below
// RateLimit-Remaining; the window's limit is then what was observed plus what
// remains. Instances without rate limits don't send the headers.
func parseQuota(h http.Header, scope string) (platform.Quota, bool) {
	limit, err1 := strconv.Atoi(h.Get("RateLimit-Limit"))
	remaining, err2 := strconv.Atoi(h.Get("RateLimit-Remaining"))
	reset, err3 := strconv.ParseInt(h.Get("RateLimit-Reset"), 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return platform.Quota{}, false
	}
	observed, _ := strconv.Atoi(h.Get("RateLimit-Observed"))
	return platform.Quota{
		Scope: scope, RequestLimit: max(limit, observed+remaining), RequestsRemaining: remaining,
		ResetsAt: time.Unix(reset, 0),
	}, true
}

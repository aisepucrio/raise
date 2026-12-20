package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"raise/internal/jobkit"
	"raise/internal/platform"
)

// defaultRetryAfter is the back-off for a rate limit without Retry-After.
const defaultRetryAfter = 30 * time.Second

// DefaultHosts are the hosts Jira Cloud sites are served from.
var DefaultHosts = []string{"*.atlassian.net"}

// Client calls the Jira Cloud REST API of the allowed hosts. Every request
// is made with one pinned credential (see PlanProject): Jira accounts can
// see different projects and issues, so a collection that switched accounts
// could see different data in each job. Jira's limits are per site, so the
// quota scope is the site's host.
type Client struct {
	http   *http.Client
	leaser platform.Leaser
	hosts  []string
}

func NewClient(hc *http.Client, leaser platform.Leaser, hosts []string) *Client {
	return &Client{http: hc, leaser: leaser, hosts: hosts}
}

// Candidates lists the pooled credentials a project can be pinned to.
func (c *Client) Candidates(ctx context.Context) ([]int64, error) {
	ids, err := c.leaser.Candidates(ctx, ID)
	if err == nil && len(ids) == 0 {
		err = fmt.Errorf("%w for platform %s", jobkit.ErrNoCredential, ID)
	}
	return ids, err
}

// Get performs a GET of path (with its query) on site with credential cred
// and decodes the JSON response into out. It returns false, and leaves out
// alone, on a 404.
func (c *Client) Get(ctx context.Context, cred int64, site, path string, out any) (bool, error) {
	return c.do(ctx, cred, http.MethodGet, site, path, nil, out)
}

// Post sends body as JSON and decodes the response like Get.
func (c *Client) Post(ctx context.Context, cred int64, site, path string, body, out any) (bool, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return false, err
	}
	return c.do(ctx, cred, http.MethodPost, site, path, b, out)
}

// mustGet is Get with a 404 as an error: for resources that exist whenever
// the site does (search, field list), a 404 is a fault to retry, not an
// empty result.
func (c *Client) mustGet(ctx context.Context, site Site, path string, out any) error {
	return must(c.Get(ctx, site.CredentialID, site.SiteURL, path, out))
}

// mustPost is Post with a 404 as an error, like mustGet.
func (c *Client) mustPost(ctx context.Context, site Site, path string, body, out any) error {
	return must(c.Post(ctx, site.CredentialID, site.SiteURL, path, body, out))
}

func must(found bool, err error) error {
	if err == nil && !found {
		err = errors.New("unexpected response from Jira: 404 Not Found")
	}
	return err
}

func (c *Client) do(ctx context.Context, cred int64, method, site, path string, body []byte, out any) (bool, error) {
	// Checked here, before a credential is attached, and not only when the
	// collection starts: the site comes from job args.
	scope, err := c.siteScope(site)
	if err != nil {
		return false, err
	}
	lease, err := c.leaser.LeaseID(ctx, ID, scope, cred)
	if err != nil {
		return false, err
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, site+path, rd)
	if err != nil {
		return false, err
	}
	setHeaders(req, lease.Credential())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		jobkit.RecordAPICall(ctx, time.Since(start), 0, false)
		return false, err
	}
	defer resp.Body.Close()

	q, hasQuota := parseQuota(resp.Header, scope)
	jobkit.RecordAPICall(ctx, time.Since(start), q.RequestsRemaining, hasQuota)
	if hasQuota {
		_ = lease.Report(ctx, q)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		_ = lease.Invalidate(ctx, "rejected by Jira (401)")
		return false, fmt.Errorf("%w: credential %d was rejected by Jira (401)", jobkit.ErrNoCredential, cred)
	case resp.StatusCode == http.StatusTooManyRequests:
		// Record a per-site cooldown until Retry-After so other jobs pinned to
		// this credential snooze without calling Jira (even if primary quota
		// headers carried a later resets_at).
		reset := time.Now().Add(retryAfter(resp.Header))
		_ = lease.Cooldown(ctx, reset)
		return false, &jobkit.RateLimitedError{Platform: string(ID), ResetAt: reset}
	case resp.StatusCode == http.StatusServiceUnavailable && resp.Header.Get("Retry-After") != "":
		// Transient overload; Jira asks to back off like a rate limit.
		return false, &jobkit.RateLimitedError{Platform: string(ID), ResetAt: time.Now().Add(retryAfter(resp.Header))}
	case resp.StatusCode == http.StatusNotFound:
		return false, nil
	case resp.StatusCode == http.StatusForbidden, resp.StatusCode == http.StatusBadRequest:
		// No permission, or a malformed request (bad JQL): retrying sends
		// the same request.
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return false, fmt.Errorf("%w: Jira returned %s: %s", jobkit.ErrPermanent, resp.Status, msg)
	case resp.StatusCode >= 300:
		return false, fmt.Errorf("unexpected response from Jira: %s", resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return false, fmt.Errorf("decode Jira response: %w", err)
	}
	return true, nil
}

func setHeaders(req *http.Request, c platform.Credential) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "raise-miner")
	req.SetBasicAuth(c.Field("email"), c.Field("token"))
}

// retryAfter reads Retry-After in seconds, defaulting when it is missing.
func retryAfter(h http.Header) time.Duration {
	if secs, err := strconv.Atoi(h.Get("Retry-After")); err == nil && secs >= 0 {
		return time.Duration(max(secs, 1)) * time.Second
	}
	return defaultRetryAfter
}

// parseQuota reads Jira's X-RateLimit-* headers. Jira sends the limit and
// the remaining capacity, but the reset (an ISO 8601 time) only with a 429,
// so without it the window is taken as a second (Jira's limits on API-token
// traffic are per-second bursts).
func parseQuota(h http.Header, scope string) (platform.Quota, bool) {
	limit, err1 := strconv.Atoi(h.Get("X-RateLimit-Limit"))
	remaining, err2 := strconv.Atoi(h.Get("X-RateLimit-Remaining"))
	if err1 != nil || err2 != nil {
		return platform.Quota{}, false
	}
	reset, err := time.Parse(time.RFC3339, h.Get("X-RateLimit-Reset"))
	if err != nil {
		reset = time.Now().Add(time.Second)
	}
	return platform.Quota{Scope: scope, RequestLimit: limit, RequestsRemaining: remaining, ResetsAt: reset}, true
}

// errHostNotAllowed is a site outside JIRA_HOSTS. It is permanent: the job
// was enqueued before the host was removed from the list.
var errHostNotAllowed = fmt.Errorf("%w: not an allowed Jira host", jobkit.ErrPermanent)

// siteScope checks that site is on an allowed host and returns its quota
// scope: the host.
func (c *Client) siteScope(site string) (string, error) {
	u, err := url.Parse(site)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", fmt.Errorf("%w: invalid Jira site %q", jobkit.ErrPermanent, site)
	}
	host := strings.ToLower(u.Host)
	if !AllowedHost(host, c.hosts) {
		return "", fmt.Errorf("%w: %s (JIRA_HOSTS)", errHostNotAllowed, host)
	}
	return host, nil
}

// AllowedHost reports whether host matches one of patterns: an exact host,
// or "*.suffix" for any subdomain of suffix. Pooled credentials are only
// sent to these hosts, so a researcher can't start a collection that hands
// them to a server of their choosing.
func AllowedHost(host string, patterns []string) bool {
	host = strings.ToLower(host)
	for _, p := range patterns {
		p = strings.ToLower(strings.TrimSpace(p))
		if suffix, ok := strings.CutPrefix(p, "*."); ok {
			if strings.HasSuffix(host, "."+suffix) {
				return true
			}
		} else if host == p {
			return true
		}
	}
	return false
}

// NormalizeSite turns a site URL into the form stored in jira_sites:
// https://host, lower-case, without a path. Jira Cloud is served over
// https only.
func NormalizeSite(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return "", fmt.Errorf("site must be an https URL such as https://your-org.atlassian.net, got %q", raw)
	}
	if p := strings.Trim(u.Path, "/"); p != "" {
		return "", fmt.Errorf("site must not have a path (Jira Cloud sites are served at the root), got %q", raw)
	}
	return "https://" + strings.ToLower(u.Host), nil
}

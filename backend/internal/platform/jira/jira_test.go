package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"raise/internal/apperr"
	"raise/internal/jobkit"
	"raise/internal/platform"
)

// ---- client.go ----

type fakeLease struct {
	id          int64
	reported    []platform.Quota
	cooldowns   []time.Time
	invalidated bool
}

func (l *fakeLease) Credential() platform.Credential {
	return platform.Credential{ID: l.id, Public: map[string]string{"email": "a@example.com"}, Secret: map[string]string{"token": "t" + strconv.FormatInt(l.id, 10)}}
}
func (l *fakeLease) Report(_ context.Context, q platform.Quota) error {
	l.reported = append(l.reported, q)
	return nil
}
func (l *fakeLease) Cooldown(_ context.Context, until time.Time) error {
	l.cooldowns = append(l.cooldowns, until)
	return nil
}
func (l *fakeLease) Invalidate(context.Context, string) error { l.invalidated = true; return nil }

// fakeLeaser leases credentials 1..n; exhausted ones are rate limited and
// invalid ones are missing.
type fakeLeaser struct {
	n         int64
	exhausted map[int64]bool
	invalid   map[int64]bool
	leases    []*fakeLease
	scopes    []string
}

func (f *fakeLeaser) Lease(context.Context, platform.ID, string) (platform.Lease, error) {
	return nil, errors.New("jira leases credentials by ID")
}

func (f *fakeLeaser) Candidates(context.Context, platform.ID) ([]int64, error) {
	var ids []int64
	for id := int64(1); id <= f.n; id++ {
		ids = append(ids, id)
	}
	return ids, nil
}

func (f *fakeLeaser) LeaseID(_ context.Context, _ platform.ID, scope string, id int64) (platform.Lease, error) {
	if f.invalid[id] || id < 1 || id > f.n {
		return nil, fmt.Errorf("%w: credential %d", jobkit.ErrNoCredential, id)
	}
	if f.exhausted[id] {
		return nil, &jobkit.RateLimitedError{Platform: string(ID), ResetAt: time.Now().Add(time.Minute)}
	}
	l := &fakeLease{id: id}
	f.leases = append(f.leases, l)
	f.scopes = append(f.scopes, scope)
	return l, nil
}

// testClient serves handler over TLS, with its host as the only allowed
// one and n pooled credentials.
func testClient(t *testing.T, n int64, handler http.HandlerFunc) (*Client, *fakeLeaser, string) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	leaser := &fakeLeaser{n: n}
	return NewClient(srv.Client(), leaser, []string{strings.TrimPrefix(srv.URL, "https://")}), leaser, srv.URL
}

func TestClientUsesPinnedCredential(t *testing.T) {
	c, leaser, site := testClient(t, 3, func(w http.ResponseWriter, r *http.Request) {
		if _, token, _ := r.BasicAuth(); token != "t2" {
			t.Errorf("token = %q, want the pinned credential's", token)
		}
		w.Header().Set("X-RateLimit-Limit", "100")
		w.Header().Set("X-RateLimit-Remaining", "99")
		_, _ = w.Write([]byte(`{"ok": true}`))
	})
	var out struct{ OK bool }
	found, err := c.Get(context.Background(), 2, site, "/rest/api/3/myself", &out)
	if err != nil || !found || !out.OK {
		t.Fatalf("Get = %v, %v, %+v", found, err, out)
	}
	if got := leaser.leases[0].reported; len(got) != 1 || got[0].RequestsRemaining != 99 || got[0].Scope != leaser.scopes[0] {
		t.Errorf("reported quota = %+v", got)
	}
	if !strings.HasPrefix(leaser.scopes[0], "127.0.0.1:") {
		t.Errorf("scope = %q, want the site's host", leaser.scopes[0])
	}
}

func TestClientRejectedCredential(t *testing.T) {
	c, leaser, site := testClient(t, 2, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	_, err := c.Get(context.Background(), 1, site, "/x", &struct{}{})
	if !errors.Is(err, jobkit.ErrNoCredential) {
		t.Errorf("err = %v, want ErrNoCredential", err)
	}
	if len(leaser.leases) != 1 || !leaser.leases[0].invalidated {
		t.Error("a rejected credential should be invalidated, and no other tried")
	}
}

func TestClientRateLimit(t *testing.T) {
	c, leaser, site := testClient(t, 2, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	_, err := c.Post(context.Background(), 1, site, "/rest/api/3/search/jql", map[string]any{}, &struct{}{})
	var rl *jobkit.RateLimitedError
	if !errors.As(err, &rl) {
		t.Fatalf("err = %v, want RateLimitedError", err)
	}
	if len(leaser.leases) != 1 {
		t.Errorf("tried %d credentials, want only the pinned one", len(leaser.leases))
	}
	cd := leaser.leases[0].cooldowns
	if len(cd) != 1 || time.Until(cd[0]) < 25*time.Second {
		t.Errorf("a rate-limited credential should be cooled down until Retry-After: %+v", cd)
	}
}

func TestClientSendsCredentialsOnlyToAllowedHosts(t *testing.T) {
	called := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer srv.Close()
	leaser := &fakeLeaser{n: 1}
	c := NewClient(srv.Client(), leaser, DefaultHosts)
	_, err := c.Get(context.Background(), 1, srv.URL, "/rest/api/3/myself", &struct{}{})
	if !errors.Is(err, jobkit.ErrPermanent) || called || len(leaser.leases) != 0 {
		t.Errorf("err = %v, called = %v, leases = %d: a disallowed host must get no request and no credential", err, called, len(leaser.leases))
	}
	if _, err := c.Get(context.Background(), 1, "http://x.atlassian.net", "/x", &struct{}{}); !errors.Is(err, jobkit.ErrPermanent) {
		t.Errorf("plain http: err = %v", err)
	}
}

func TestAllowedHost(t *testing.T) {
	patterns := []string{"*.atlassian.net", "jira.example.com"}
	for host, want := range map[string]bool{
		"acme.atlassian.net":      true,
		"ACME.Atlassian.net":      true,
		"atlassian.net":           false,
		"evilatlassian.net":       false,
		"acme.atlassian.net.evil": false,
		"jira.example.com":        true,
		"x.jira.example.com":      false,
		"acme.atlassian.net:8443": false,
		"127.0.0.1":               false,
	} {
		if got := AllowedHost(host, patterns); got != want {
			t.Errorf("AllowedHost(%q) = %v", host, got)
		}
	}
}

func TestClientStatuses(t *testing.T) {
	for _, tc := range []struct {
		status    int
		found     bool
		permanent bool
		snooze    bool
	}{
		{http.StatusNotFound, false, false, false},
		{http.StatusForbidden, false, true, false},
		{http.StatusBadRequest, false, true, false},
		{http.StatusServiceUnavailable, false, false, true},
		{http.StatusInternalServerError, false, false, false},
	} {
		c, _, site := testClient(t, 1, func(w http.ResponseWriter, r *http.Request) {
			if tc.status == http.StatusServiceUnavailable {
				w.Header().Set("Retry-After", "5")
			}
			w.WriteHeader(tc.status)
		})
		found, err := c.Get(context.Background(), 1, site, "/x", &struct{}{})
		var rl *jobkit.RateLimitedError
		if found != tc.found || errors.Is(err, jobkit.ErrPermanent) != tc.permanent || errors.As(err, &rl) != tc.snooze {
			t.Errorf("%d: found=%v err=%v", tc.status, found, err)
		}
		if tc.status == http.StatusInternalServerError && err == nil {
			t.Errorf("500 should be retried as an error")
		}
		if tc.status == http.StatusNotFound {
			if err := c.mustGet(context.Background(), Site{CredentialID: 1, SiteURL: site}, "/x", &struct{}{}); err == nil || errors.Is(err, jobkit.ErrPermanent) {
				t.Errorf("mustGet on 404 = %v, want a retryable error", err)
			}
		}
	}
}

func TestParseQuota(t *testing.T) {
	h := http.Header{}
	h.Set("X-RateLimit-Limit", "350")
	h.Set("X-RateLimit-Remaining", "0")
	h.Set("X-RateLimit-Reset", "2026-01-01T01:01:01Z")
	q, ok := parseQuota(h, "s")
	if !ok || q.RequestLimit != 350 || q.RequestsRemaining != 0 || !q.ResetsAt.Equal(time.Date(2026, 1, 1, 1, 1, 1, 0, time.UTC)) {
		t.Errorf("quota = %+v, %v", q, ok)
	}
	if _, ok := parseQuota(http.Header{}, "s"); ok {
		t.Error("no headers should mean no quota")
	}
}

func TestNormalizeSite(t *testing.T) {
	for in, want := range map[string]string{
		"https://Example.atlassian.net":      "https://example.atlassian.net",
		" https://example.atlassian.net/":    "https://example.atlassian.net",
		"http://example.atlassian.net":       "",
		"https://example.atlassian.net/jira": "",
		"example.atlassian.net":              "",
		"https://user@example.atlassian.net": "",
	} {
		got, err := NormalizeSite(in)
		if got != want || (want == "") != (err != nil) {
			t.Errorf("NormalizeSite(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

// ---- platform.go ----

func TestParseParams(t *testing.T) {
	p, err := parseParams(json.RawMessage(`{"site": "https://x.atlassian.net/", "projects": ["proj", "PROJ", "AO"], "issue_types": ["Bug"]}`), DefaultHosts)
	if err != nil {
		t.Fatal(err)
	}
	if p.Site != "https://x.atlassian.net" || !slices.Equal(p.Projects, []string{"PROJ", "AO"}) {
		t.Errorf("params = %+v", p)
	}
	for _, bad := range []string{
		`{"site": "https://x.atlassian.net"}`,
		`{"site": "https://x.atlassian.net", "projects": ["PR OJ"]}`,
		`{"site": "x", "projects": ["P"]}`,
		`{"site": "https://x.atlassian.net", "projects": ["P"], "unknown": 1}`,
		`{"site": "https://x.atlassian.net", "projects": ["P"], "issue_types": [" "]}`,
		`{"site": "https://x.atlassian.net", "projects": ["P"], "created_since": "2024-02-01T00:00:00Z", "created_until": "2024-01-01T00:00:00Z"}`,
		`{"site": "https://attacker.example", "projects": ["P"]}`,
	} {
		if _, err := parseParams(json.RawMessage(bad), DefaultHosts); err == nil {
			t.Errorf("parseParams(%s) should fail", bad)
		}
	}
}

// ---- workers.go ----

// testPlan serves the project to the credentials whose token is in visible
// (others get 404) and returns pin's choice.
func testPlan(t *testing.T, n int64, leaser func(*fakeLeaser), statuses map[string]int) (int64, error) {
	t.Helper()
	c, l, site := testClient(t, n, func(w http.ResponseWriter, r *http.Request) {
		_, token, _ := r.BasicAuth()
		if st, ok := statuses[token]; ok {
			w.WriteHeader(st)
			return
		}
		_, _ = w.Write([]byte(`{"id": "10000", "key": "PROJ", "name": "Project"}`))
	})
	if leaser != nil {
		leaser(l)
	}
	w := &planProjectWorker{p: &Platform{client: c}}
	id, proj, err := w.pin(context.Background(), PlanProjectArgs{Site: Site{SiteID: 1, SiteURL: site}, Project: "PROJ"})
	if err == nil && proj.V.Key != "PROJ" {
		t.Errorf("project = %+v", proj.V)
	}
	return id, err
}

func TestPlanPinsFirstCredentialThatSeesTheProject(t *testing.T) {
	// 1 can't see the project, 2 is invalid, 3 may not browse it, 4 can.
	id, err := testPlan(t, 5, func(l *fakeLeaser) { l.invalid = map[int64]bool{2: true} },
		map[string]int{"t1": http.StatusNotFound, "t3": http.StatusForbidden})
	if err != nil || id != 4 {
		t.Errorf("pin = %d, %v; want 4", id, err)
	}
}

func TestPlanWaitsForRateLimitedCredential(t *testing.T) {
	// 2 is rate limited and the others can't see the project: 2 may be the
	// one that can, so plan snoozes rather than give up.
	_, err := testPlan(t, 3, func(l *fakeLeaser) { l.exhausted = map[int64]bool{2: true} },
		map[string]int{"t1": http.StatusNotFound, "t3": http.StatusNotFound})
	var rl *jobkit.RateLimitedError
	if !errors.As(err, &rl) {
		t.Errorf("err = %v, want RateLimitedError", err)
	}
}

func TestPlanFailsWhenNoCredentialSeesTheProject(t *testing.T) {
	_, err := testPlan(t, 2, nil, map[string]int{"t1": http.StatusNotFound, "t2": http.StatusForbidden})
	if !errors.Is(err, jobkit.ErrPermanent) {
		t.Errorf("err = %v, want ErrPermanent", err)
	}
	if _, err := testPlan(t, 0, nil, nil); !errors.Is(err, jobkit.ErrNoCredential) {
		t.Errorf("empty pool: err = %v, want ErrNoCredential", err)
	}
	if _, err := testPlan(t, 1, nil, map[string]int{"t1": http.StatusInternalServerError}); err == nil ||
		errors.Is(err, jobkit.ErrPermanent) {
		t.Errorf("server error: err = %v, want a retryable error", err)
	}
}

func TestIssueErrors(t *testing.T) {
	if issueErrors(nil) != nil {
		t.Error("no issue errors should be no error")
	}
	err := issueErrors([]issueError{{ID: "10001", ErrorMessage: "Issue does not exist"}})
	if !errors.Is(err, jobkit.ErrPermanent) || !strings.Contains(err.Error(), "10001") {
		t.Errorf("err = %v", err)
	}
}

func TestIssueJQL(t *testing.T) {
	since := time.Date(2024, 1, 2, 3, 4, 0, 0, time.UTC)
	until := since.Add(48 * time.Hour)
	got := issueJQL("PROJ", []string{"Bug", `Odd "type"`}, &since, &until, &since)
	want := `project = "PROJ" AND issuetype in ("Bug", "Odd \"type\"") AND created >= "2024/01/01 03:04" AND created < "2024/01/05 03:04" AND updated >= "2024/01/01 03:04" ORDER BY created ASC`
	if got != want {
		t.Errorf("JQL:\n got %s\nwant %s", got, want)
	}
	if got := issueJQL("P", nil, nil, nil, nil); got != `project = "P" ORDER BY created ASC` {
		t.Errorf("unbounded JQL = %s", got)
	}
}

func TestListWindows(t *testing.T) {
	start := time.Date(2020, 6, 1, 0, 0, 0, 0, time.UTC)
	now := start.Add(800 * 24 * time.Hour)
	open := listWindows(start, nil, now)
	if len(open) != 3 || open[2].End != nil || !open[1].Start.Equal(*open[0].End) {
		t.Errorf("open windows = %+v", open)
	}
	until := start.Add(10 * 24 * time.Hour)
	closed := listWindows(start, &until, now)
	if len(closed) != 1 || !closed[0].End.Equal(until) {
		t.Errorf("closed windows = %+v", closed)
	}
	if w := listWindows(now.Add(time.Hour), nil, now); len(w) != 1 || w[0].End != nil {
		t.Errorf("a start after now should give one open window: %+v", w)
	}
	if w := listWindows(until, &until, now); w != nil {
		t.Errorf("an empty range should give no windows: %+v", w)
	}
}

func TestPageInWindow(t *testing.T) {
	var res searchResult
	_ = json.Unmarshal([]byte(`{"issues": [
		{"id": "1", "fields": {"created": "2023-12-31T23:00:00.000+0000", "updated": "2024-02-01T00:00:00.000+0000"}},
		{"id": "2", "fields": {"created": "2024-01-01T00:00:00.000+0000", "updated": "2024-01-01T00:00:00.000+0000"}},
		{"id": "3", "fields": {"created": "2024-01-05T00:00:00.000+0000", "updated": "2024-02-01T00:00:00.000+0000"}},
		{"id": "4", "fields": {"created": "2024-01-10T00:00:00.000+0000", "updated": "2024-02-01T00:00:00.000+0000"}}
	]}`), &res)
	since := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	until := time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC)
	ids, past := pageInWindow(res, since, &until, nil)
	if !slices.Equal(ids, []string{"2", "3"}) || !past {
		t.Errorf("ids = %v, past = %v", ids, past)
	}
	updated := time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC)
	ids, past = pageInWindow(res, since, nil, &updated)
	if !slices.Equal(ids, []string{"3", "4"}) || past {
		t.Errorf("updated since: ids = %v, past = %v", ids, past)
	}
}

func TestCustomFields(t *testing.T) {
	var fields []restField
	_ = json.Unmarshal([]byte(`[
		{"id": "summary", "schema": {"type": "string", "system": "summary"}},
		{"id": "customfield_10020", "schema": {"type": "array", "custom": "com.pyxis.greenhopper.jira:gh-sprint"}},
		{"id": "customfield_10000", "schema": {"type": "any", "custom": "com.atlassian.jira.plugins.jira-development-integration-plugin:devsummarycf"}},
		{"id": "customfield_10001"}
	]`), &fields)
	f := customFields(fields)
	if !slices.Equal(f.Sprint, []string{"customfield_10020"}) || f.Development != "customfield_10000" {
		t.Errorf("fields = %+v", f)
	}
}

func TestIssueCommits(t *testing.T) {
	var d devDetail
	_ = json.Unmarshal([]byte(`{"errors": [], "detail": [{"repositories": [
		{"url": "https://GitHub.com/org/repo.git/", "commits": [
			{"id": "ABCDEF0123456789abcdef0123456789abcdef01"},
			{"id": "abcdef0123456789abcdef0123456789abcdef01"},
			{"id": "abc123"}
		]},
		{"url": "https://github.com/org/fork", "commits": [{"id": "abcdef0123456789abcdef0123456789abcdef01"}]}
	]}]}`), &d)
	shas, repos := issueCommits([]devDetail{d})
	if len(shas) != 2 || repos[0] != "https://github.com/org/repo" || repos[1] != "https://github.com/org/fork" ||
		shas[0] != "abcdef0123456789abcdef0123456789abcdef01" {
		t.Errorf("shas = %v, repos = %v", shas, repos)
	}
}

// ---- store.go ----

func loadBatch(t *testing.T, commits bool) *batch {
	t.Helper()
	data, err := os.ReadFile("testdata/bulkfetch.json")
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Issues []restIssue `json:"issues"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		t.Fatal(err)
	}
	b := newBatch(Site{SiteID: 1, SiteURL: "https://example.atlassian.net"},
		Fields{Sprint: []string{"customfield_10020"}, Development: "customfield_10000"}, commits)
	for _, is := range res.Issues {
		b.addIssue(is)
	}
	if b.err != nil {
		t.Fatal(b.err)
	}
	return b
}

func TestBatchMapsIssue(t *testing.T) {
	b := loadBatch(t, true)
	if len(b.issues) != 2 {
		t.Fatalf("issues = %d", len(b.issues))
	}
	is := b.issues[0]
	if is.Key != "PROJ-42" || is.ProjectJiraID != "10000" || is.IssueTypeName != "Bug" || is.IsSubtask ||
		*is.ParentJiraID != "10001" || is.StatusName != "In Progress" || *is.StatusCategory != "indeterminate" ||
		*is.PriorityName != "High" || is.ResolutionName != nil || *is.ReporterAccountID != "u-1" ||
		*is.AssigneeAccountID != "u-2" || !slices.Equal(is.LabelNames, []string{"sso", "auth"}) ||
		!slices.Equal(is.ComponentNames, []string{"Backend"}) || !slices.Equal(is.FixVersionNames, []string{"1.2.0"}) ||
		*is.TimeSpentSeconds != 5400 || is.CommentCount != 250 || is.VoteCount != 3 || is.WatchCount != 5 {
		t.Errorf("issue = %+v", is)
	}
	if !is.DueDate.Valid || is.DueDate.Time.Format(time.DateOnly) != "2024-03-01" {
		t.Errorf("due date = %+v", is.DueDate)
	}
	if !is.JiraUpdatedAt.Equal(time.Date(2024, 2, 1, 11, 0, 0, 123e6, time.UTC)) || is.JiraResolvedAt != nil {
		t.Errorf("timestamps: updated %v, resolved %v", is.JiraUpdatedAt, is.JiraResolvedAt)
	}
	wantText := "Steps from @Bob:\nsee https://example.com/x\nopen the page\nclick login ❌\nbrowser\tresult"
	if *is.DescriptionText != wantText {
		t.Errorf("description text:\n got %q\nwant %q", *is.DescriptionText, wantText)
	}
	if strings.Contains(string(is.RawPayload), `"comment"`) || strings.Contains(string(is.RawPayload), `"worklog"`) ||
		!strings.Contains(string(is.RawPayload), "customfield_10016") {
		t.Errorf("raw payload should keep custom fields and drop comments and worklogs: %s", is.RawPayload)
	}

	minimal := b.issues[1]
	if !minimal.IsSubtask || minimal.DescriptionAdf != nil || minimal.DescriptionText != nil || minimal.ReporterAccountID != nil ||
		*minimal.ResolutionName != "Fixed" || minimal.JiraResolvedAt == nil || minimal.LabelNames == nil || minimal.DueDate.Valid {
		t.Errorf("minimal issue = %+v", minimal)
	}
}

func TestBatchMapsNestedData(t *testing.T) {
	b := loadBatch(t, true)

	if len(b.comments) != 1 || *b.comments[0].BodyText != "Reproduced." || *b.comments[0].UpdateAuthorAccountID != "u-1" {
		t.Errorf("comments = %+v", b.comments)
	}
	if len(b.worklogs) != 1 || b.worklogs[0].TimeSpentSeconds != 5400 || *b.worklogs[0].CommentText != "debugging" {
		t.Errorf("worklogs = %+v", b.worklogs)
	}

	// PROJ-42 blocks PROJ-50; PROJ-41 duplicates PROJ-42.
	// Each is written under PROJ-42's snapshot, so an older one can't
	// restore a removed link.
	if l := b.links["500/10042"]; l.OutwardIssueJiraID != "10042" || l.InwardIssueJiraID != "10050" || l.LinkTypeName != "Blocks" ||
		l.IssueJiraID != "10042" || !l.JiraUpdatedAt.Equal(b.issues[0].JiraUpdatedAt) {
		t.Errorf("outward link = %+v", l)
	}
	if l := b.links["501/10042"]; l.OutwardIssueJiraID != "10041" || l.InwardIssueJiraID != "10042" {
		t.Errorf("inward link = %+v", l)
	}
	if len(b.linkSyncs) != 2 || !slices.Equal(b.linkSyncs[0].Keep, []string{"500", "501"}) || b.linkSyncs[1].Keep == nil {
		t.Errorf("link syncs = %+v", b.linkSyncs)
	}

	if s := b.sprints["8"]; s.Name != "Sprint 8" || *s.BoardJiraID != "3" || *s.Goal != "Ship SSO" || s.JiraCompletedAt != nil {
		t.Errorf("sprint = %+v", s)
	}
	if s := b.sprints["7"]; s.Goal != nil || s.JiraCompletedAt == nil {
		t.Errorf("closed sprint = %+v", s)
	}
	if len(b.issueSprint) != 2 || !slices.Equal(b.sprintSyncs[0].Keep, []string{"7", "8"}) ||
		!b.issueSprint[0].JiraUpdatedAt.Equal(b.issues[0].JiraUpdatedAt) {
		t.Errorf("issue sprints = %+v, syncs = %+v", b.issueSprint, b.sprintSyncs)
	}

	if u := b.users["u-2"]; *u.DisplayName != "Bob" || u.EmailAddress != nil {
		t.Errorf("user = %+v", u)
	}
	if len(b.users) != 2 {
		t.Errorf("users = %d, want 2", len(b.users))
	}
}

func TestBatchFansOut(t *testing.T) {
	b := loadBatch(t, true)
	var pages []FetchIssuePageArgs
	var commits []FetchIssueCommitsArgs
	for _, j := range b.jobs {
		switch a := j.Args.(type) {
		case FetchIssuePageArgs:
			pages = append(pages, a)
		case FetchIssueCommitsArgs:
			commits = append(commits, a)
		default:
			t.Errorf("unexpected job %T", a)
		}
	}
	// 250 comments, 1 in the response: chains the next page starting at 1
	// (subsequent pages chain off actual returned counts in fetchIssuePageWorker).
	if len(pages) != 1 || pages[0].StartAt != 1 || pages[0].Resource != ResourceComments {
		t.Errorf("pages = %+v", pages)
	}
	// Only PROJ-42's development field has commits; the other issue's
	// stored commits, if any, are cleared.
	if len(commits) != 1 || commits[0].IssueID != "10042" {
		t.Errorf("commit jobs = %+v", commits)
	}
	if len(b.noCommits) != 1 || b.noCommits[0].IssueJiraID != b.issues[1].JiraID {
		t.Errorf("commit clears = %+v", b.noCommits)
	}
	if b := loadBatch(t, false); slices.ContainsFunc(b.jobs, func(j river.InsertManyParams) bool {
		_, ok := j.Args.(FetchIssueCommitsArgs)
		return ok
	}) {
		t.Error("commits fetched without being requested")
	} else if len(b.noCommits) != 0 {
		t.Error("commits cleared without being requested")
	}
}

func TestAddChangelogs(t *testing.T) {
	var res restChangelogs
	_ = json.Unmarshal([]byte(`{"issueChangeLogs": [{"issueId": "10042", "changeHistories": [
		{"id": "3001", "author": {"accountId": "u-1", "displayName": "Alice"}, "created": "2024-01-16T09:00:00.000+0000",
		 "items": [
			{"field": "status", "fieldtype": "jira", "fieldId": "status", "from": "1", "fromString": "To Do", "to": "3", "toString": "In Progress"},
			{"field": "assignee", "fieldtype": "jira", "fieldId": "assignee", "from": null, "fromString": null, "to": "u-2", "toString": "Bob"}
		 ]}
	]}], "nextPageToken": "abc"}`), &res)
	b := newBatch(Site{SiteID: 1}, Fields{}, false)
	b.addChangelogs(res)
	if len(b.changes) != 1 || b.changes[0].IssueJiraID != "10042" || *b.changes[0].AuthorAccountID != "u-1" {
		t.Errorf("changes = %+v", b.changes)
	}
	if len(b.changeItems) != 2 || b.changeItems[1].Position != 1 || b.changeItems[1].FromValue != nil ||
		*b.changeItems[0].ToDisplay != "In Progress" {
		t.Errorf("items = %+v", b.changeItems)
	}
}

func TestHasCommits(t *testing.T) {
	for raw, want := range map[string]bool{
		`null`: false,
		`"{}"`: false,
		`"{repository={count=0, dataType=repository}}"`:                        false,
		`"{repository={count=3, dataType=repository}}"`:                        true,
		`"{json={\"summary\":{\"repository\":{\"overall\":{\"count\":0}}}}}"`:  false,
		`"{json={\"summary\":{\"repository\":{\"overall\":{\"count\":12}}}}}"`: true,
		`"{pullrequest={dataType=pullrequest}}"`:                               false,
		`"{repository=something unexpected}"`:                                  true,
	} {
		if got := hasCommits(json.RawMessage(raw)); got != want {
			t.Errorf("hasCommits(%s) = %v, want %v", raw, got, want)
		}
	}
}

func TestDevStatusInfoCachedSummary(t *testing.T) {
	fresh := json.RawMessage(`"{repository={count=2}, json={\"cachedValue\":{\"errors\":[],\"summary\":{\"repository\":{\"overall\":{\"count\":2},\"byInstanceType\":{\"github\":{\"count\":2},\"gitlab\":{\"count\":0}}}}},\"isStale\":false}}"`)
	ok, apps := devStatusInfo(fresh)
	if !ok || !slices.Equal(apps, []string{"github"}) {
		t.Errorf("fresh devStatusInfo = (%v, %v), want (true, [github])", ok, apps)
	}

	stale := json.RawMessage(`"{repository={count=2}, json={\"cachedValue\":{\"errors\":[],\"summary\":{\"repository\":{\"overall\":{\"count\":2},\"byInstanceType\":{\"github\":{\"count\":2}}}}},\"isStale\":true}}"`)
	ok, apps = devStatusInfo(stale)
	if !ok || len(apps) != 0 {
		t.Errorf("stale devStatusInfo = (%v, %v), want (true, nil)", ok, apps)
	}

	// Missing overall.count with isStale:false must NOT falsely report zero commits.
	partial := json.RawMessage(`"{repository={count=2}, json={\"cachedValue\":{\"errors\":[],\"summary\":{\"repository\":{}}},\"isStale\":false}}"`)
	ok, apps = devStatusInfo(partial)
	if !ok || len(apps) != 0 {
		t.Errorf("partial devStatusInfo = (%v, %v), want (true, nil)", ok, apps)
	}

	// Inconsistent byInstanceType sum vs overall.count falls back to live /summary.
	inconsistent := json.RawMessage(`"{repository={count=3}, json={\"cachedValue\":{\"errors\":[],\"summary\":{\"repository\":{\"overall\":{\"count\":3},\"byInstanceType\":{\"github\":{\"count\":1}}}}},\"isStale\":false}}"`)
	ok, apps = devStatusInfo(inconsistent)
	if !ok || len(apps) != 0 {
		t.Errorf("inconsistent devStatusInfo = (%v, %v), want (true, nil)", ok, apps)
	}
}

func TestADFTextPlainString(t *testing.T) {
	if got := adfText(json.RawMessage(`"plain"`)); got != "plain" {
		t.Errorf("got %q", got)
	}
}

// ---- handlers.go ----

func TestDeleteUnknownPart(t *testing.T) {
	// Unknown keys fail before any query, so no database is needed.
	err := deletePart(context.Background(), nil, 1, "10000", "users")
	if !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("deletePart(users) = %v, want ErrNotFound", err)
	}
}

// ---- dashboard.go ----

func TestParseEntity(t *testing.T) {
	s, err := parseEntity("3:10000")
	if err != nil || *s.siteID != 3 || *s.projectID != "10000" {
		t.Errorf("parseEntity = %+v, %v", s, err)
	}
	if s, err := parseEntity(""); err != nil || s.siteID != nil {
		t.Errorf("empty entity = %+v, %v", s, err)
	}
	for _, bad := range []string{"3", "x:1", "0:1", "3:"} {
		if _, err := parseEntity(bad); err == nil {
			t.Errorf("parseEntity(%q) should fail", bad)
		}
	}
}

// ---- datasets.go ----

func TestDatasetsAreValid(t *testing.T) {
	for _, d := range (&Platform{}).Datasets() {
		if err := d.Validate(); err != nil {
			t.Error(err)
		}
	}
}

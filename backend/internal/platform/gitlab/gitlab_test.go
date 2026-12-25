package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"raise/internal/apperr"
	"raise/internal/jobkit"
	"raise/internal/platform"
	"raise/internal/platform/git"
	"raise/internal/platform/gitlab/sqlc"
)

// ---- client.go ----

// fakePool holds credentials by ID, with the state leases record.
type fakePool struct {
	creds       map[int64]platform.Credential
	limited     map[int64]time.Time
	invalidated map[int64]bool
	reported    []platform.Quota
	leased      []int64
}

type fakeLease struct {
	pool *fakePool
	cred platform.Credential
}

func newPool(creds ...platform.Credential) *fakePool {
	p := &fakePool{creds: map[int64]platform.Credential{}, limited: map[int64]time.Time{}, invalidated: map[int64]bool{}}
	for i, c := range creds {
		c.ID = int64(i + 1)
		p.creds[c.ID] = c
	}
	return p
}

func cred(baseURL, token string) platform.Credential {
	c := platform.Credential{Public: map[string]string{}, Secret: map[string]string{"token": token}}
	if baseURL != "" {
		c.Public["base_url"] = baseURL
	}
	return c
}

func (p *fakePool) Lease(context.Context, platform.ID, string) (platform.Lease, error) {
	return nil, errors.New("gitlab must lease credentials of the right host by ID")
}

func (p *fakePool) Candidates(context.Context, platform.ID) ([]int64, error) {
	var ids []int64
	for id := range p.creds {
		if !p.invalidated[id] {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (p *fakePool) LeaseID(_ context.Context, _ platform.ID, _ string, id int64) (platform.Lease, error) {
	if p.invalidated[id] {
		return nil, jobkit.ErrNoCredential
	}
	if at, ok := p.limited[id]; ok {
		return nil, &jobkit.RateLimitedError{Platform: string(ID), ResetAt: at}
	}
	p.leased = append(p.leased, id)
	return &fakeLease{pool: p, cred: p.creds[id]}, nil
}

func (l *fakeLease) Credential() platform.Credential { return l.cred }
func (l *fakeLease) Report(_ context.Context, q platform.Quota) error {
	l.pool.reported = append(l.pool.reported, q)
	return nil
}
func (l *fakeLease) Cooldown(_ context.Context, until time.Time) error {
	l.pool.limited[l.cred.ID] = until
	return nil
}
func (l *fakeLease) Invalidate(context.Context, string) error {
	l.pool.invalidated[l.cred.ID] = true
	return nil
}

// instance is a fake GitLab, answering GraphQL requests with handler.
func instance(t *testing.T, handler http.HandlerFunc) (srv *httptest.Server, host string) {
	t.Helper()
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/graphql" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, strings.TrimPrefix(srv.URL, "https://")
}

func TestQueryUsesOnlyTheHostsCredentials(t *testing.T) {
	var tokens []string
	srv, host := instance(t, func(w http.ResponseWriter, r *http.Request) {
		tokens = append(tokens, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"data": {}}`))
	})
	// Whatever the shuffled order, only the instance's own token is sent.
	pool := newPool(cred("", "gitlab.com"), cred(srv.URL+"/", "own"), cred("https://other.example.com", "other"), cred("not a url", "bad"))
	c := NewClient(srv.Client(), pool, []string{defaultHost, host})
	for range 20 {
		if err := c.Query(t.Context(), host, "{}", nil, &struct{}{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tok := range tokens {
		if tok != "Bearer own" {
			t.Fatalf("sent %q to another instance", tok)
		}
	}
	// Other credentials are leased at most once, to learn their host.
	others := 0
	for _, id := range pool.leased {
		if id != 2 {
			others++
		}
	}
	if others > 3 {
		t.Errorf("leased credentials of other hosts %d times", others)
	}

	if err := c.Query(t.Context(), "evil.example.com", "{}", nil, &struct{}{}); !errors.Is(err, jobkit.ErrPermanent) {
		t.Errorf("host outside GITLAB_HOSTS: err = %v, want ErrPermanent", err)
	}
	c = NewClient(srv.Client(), newPool(cred("", "x")), []string{host})
	if err := c.Query(t.Context(), host, "{}", nil, &struct{}{}); !errors.Is(err, jobkit.ErrNoCredential) {
		t.Errorf("no credential for the host: err = %v, want ErrNoCredential", err)
	}
}

func TestQueryRotatesOnRejectedAndLimitedTokens(t *testing.T) {
	srv, host := instance(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer revoked":
			w.WriteHeader(http.StatusUnauthorized)
		case "Bearer limited":
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			h := w.Header()
			h.Set("RateLimit-Limit", "84")
			h.Set("RateLimit-Observed", "10")
			h.Set("RateLimit-Remaining", "4990")
			h.Set("RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
			_, _ = w.Write([]byte(`{"data": {"currentUser": {"username": "alice"}}}`))
		}
	})
	pool := newPool(cred(srv.URL, "revoked"), cred(srv.URL, "limited"), cred(srv.URL, "good"))
	c := NewClient(srv.Client(), pool, []string{host})
	var out struct {
		CurrentUser gqlActor `json:"currentUser"`
	}
	for range 10 {
		if err := c.Query(t.Context(), host, queryCurrentUser, nil, &out); err != nil || out.CurrentUser.Username != "alice" {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
	}
	// The per-minute RateLimit-Limit isn't the hourly window's limit.
	if q := pool.reported[0]; q.RequestLimit != 5000 || q.RequestsRemaining != 4990 || q.Scope != host {
		t.Errorf("quota = %+v", q)
	}

	// With every credential limited, the job snoozes until the first reset.
	pool = newPool(cred(srv.URL, "limited"))
	c = NewClient(srv.Client(), pool, []string{host})
	err := c.Query(t.Context(), host, "{}", nil, &out)
	var rl *jobkit.RateLimitedError
	if !errors.As(err, &rl) || time.Until(rl.ResetAt) < 25*time.Second || time.Until(rl.ResetAt) > 30*time.Second {
		t.Errorf("err = %v, want RateLimitedError ~30s", err)
	}
}

func TestQueryErrorClassification(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		want   error
	}{
		"gateway timeout": {http.StatusGatewayTimeout, ``, ErrQueryTooLarge},
		"timeout":         {http.StatusOK, `{"errors": [{"message": "Timeout on Note.author"}], "data": null}`, ErrQueryTooLarge},
		"complexity":      {http.StatusOK, `{"errors": [{"message": "Query has complexity of 254, which exceeds max complexity of 200"}]}`, ErrQueryTooLarge},
		"no permission":   {http.StatusOK, `{"errors": [{"message": "The resource that you are attempting to access does not exist or you don't have permission to perform this action"}], "data": {"users": null}}`, jobkit.ErrPermanent},
		"scope":           {http.StatusForbidden, `{"error": "insufficient_scope"}`, jobkit.ErrPermanent},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv, host := instance(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			c := NewClient(srv.Client(), newPool(cred(srv.URL, "t")), []string{host})
			if err := c.Query(t.Context(), host, "{}", nil, &struct{}{}); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestRedirectsStayOnTheInstance(t *testing.T) {
	var target string
	srv, host := instance(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery == "moved" {
			_, _ = w.Write([]byte(`{"data": {}}`))
			return
		}
		http.Redirect(w, r, target, http.StatusTemporaryRedirect)
	})
	c := NewClient(srv.Client(), newPool(cred(srv.URL, "t")), []string{host})
	var out struct{}
	target = srv.URL + "/api/graphql?moved"
	if err := c.Query(t.Context(), host, "{}", nil, &out); err != nil {
		t.Errorf("same host: %v", err)
	}
	for _, target = range []string{"https://sub." + host + "/api/graphql?moved", "http://" + host + "/api/graphql?moved"} {
		if err := c.Query(t.Context(), host, "{}", nil, &out); !errors.Is(err, jobkit.ErrPermanent) {
			t.Errorf("redirect to %s: %v, want ErrPermanent", target, err)
		}
	}
}

func TestCredentialHost(t *testing.T) {
	for in, want := range map[string]string{
		"":                              "gitlab.com",
		"https://GitLab.example.com/":   "gitlab.example.com",
		"http://gitlab.example.com":     "",
		"https://example.com/gitlab":    "",
		"https://user@gitlab.com":       "",
		"gitlab.example.com":            "",
		"https://gitlab.com?x=1":        "",
		" https://gitlab.example.com  ": "gitlab.example.com",
	} {
		got, err := credentialHost(cred(in, "t"))
		if got != want || (err == nil) != (want != "") {
			t.Errorf("credentialHost(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

// ---- credential.go ----

func TestTestCredential(t *testing.T) {
	srv, host := instance(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data": {"currentUser": {"username": "alice"}}}`))
	})
	p := &Platform{cfg: Config{Hosts: []string{host}}, client: NewClient(srv.Client(), newPool(), []string{host})}
	for name, tc := range map[string]struct {
		cred platform.Credential
		ok   bool
	}{
		"valid":        {cred(srv.URL, "good"), true},
		"rejected":     {cred(srv.URL, "bad"), false},
		"foreign host": {cred("https://evil.example.com", "good"), false},
		"bad URL":      {cred("http://"+host, "good"), false},
	} {
		r, err := p.TestCredential(t.Context(), tc.cred)
		if err != nil || r.OK != tc.ok || (!r.OK && r.Reason == "") || (r.OK && r.Identity != "alice") {
			t.Errorf("%s: %+v, %v", name, r, err)
		}
	}
}

// ---- enricher.go ----

func TestMatchRemote(t *testing.T) {
	p := New(platform.Deps{}, Config{Hosts: []string{"gitlab.com", " GitLab.Example.com"}})
	for _, c := range []struct{ host, path, owner, name string }{
		{"gitlab.com", "group/project", "group", "project"},
		{"gitlab.example.com", "a/b/c/project", "a/b/c", "project"},
	} {
		if ref, ok := p.MatchRemote(c.host, c.path); !ok || ref.Owner != c.owner || ref.Name != c.name {
			t.Errorf("MatchRemote(%s, %s) = %+v, %v", c.host, c.path, ref, ok)
		}
	}
	for _, c := range [][2]string{{"github.com", "a/b"}, {"gitlab.com", "a"}} {
		if _, ok := p.MatchRemote(c[0], c[1]); ok {
			t.Errorf("MatchRemote(%q, %q) should not match", c[0], c[1])
		}
	}
}

func TestStartEnrichmentRejectsUnknownResources(t *testing.T) {
	p := &Platform{}
	for _, resources := range [][]string{nil, {ResourceIssues, "pull_requests"}} {
		err := p.StartEnrichment(t.Context(), nil, jobkit.Enqueuer{}, git.Repository{}, git.RepoRef{}, git.EnrichRequest{Resources: resources})
		if !errors.Is(err, apperr.ErrInvalid) {
			t.Errorf("resources %v: err = %v, want ErrInvalid", resources, err)
		}
	}
}

// ---- jobs.go ----

// Args embed Project and ListWindow, whose fields must stay at the top level.
func TestArgsAreFlat(t *testing.T) {
	b, err := json.Marshal(ListIssuesArgs{
		Project:    Project{RepositoryID: 1, Host: "gitlab.com", Path: "a/b", Users: true},
		ListWindow: ListWindow{Cursor: "c"},
	})
	if want := `{"repository_id":1,"host":"gitlab.com","path":"a/b","users":true,"cursor":"c"}`; err != nil || string(b) != want {
		t.Errorf("args = %s, %v; want %s", b, err, want)
	}
}

// ---- workers.go ----

func TestListFiltersTheCreationWindow(t *testing.T) {
	var vars map[string]any
	srv, host := instance(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		vars = body.Variables
		_, _ = w.Write([]byte(`{"data": {"project": {"items": {"pageInfo": {"hasNextPage": true, "endCursor": "next"},
			"nodes": [{"iid": "7", "createdAt": "2024-01-01T00:00:00Z"}, {"iid": "9", "createdAt": "2024-02-01T00:00:00Z"}]}}}}`))
	})
	p := &Platform{client: NewClient(srv.Client(), newPool(cred(srv.URL, "t")), []string{host})}
	since, until := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)
	numbers, next, err := p.list(t.Context(), Project{Host: host, Path: "a/b"}, ListWindow{CreatedSince: &since, CreatedUntil: &until}, queryListIssues)
	if err != nil || next != "next" || !slices.Equal(numbers, []int32{7}) {
		t.Errorf("list = %v, %q, %v; the item created at the exclusive end must be dropped", numbers, next, err)
	}
	if vars["path"] != "a/b" || vars["createdAfter"] != "2024-01-01T00:00:00Z" || vars["updatedAfter"] != nil {
		t.Errorf("variables = %v", vars)
	}
}

// GitLab scores a query by $first, so half a batch must ask for half as many.
func TestSplitBatchesFitTheComplexityLimit(t *testing.T) {
	srv, host := instance(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string `json:"query"`
			Variables struct {
				IIDs  []string `json:"iids"`
				First int      `json:"first"`
			} `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if !strings.Contains(body.Query, "(iids: $iids, first: $first)") || body.Variables.First != len(body.Variables.IIDs) {
			t.Errorf("first = %d for %d items", body.Variables.First, len(body.Variables.IIDs))
		}
		if body.Variables.First > 2 {
			_, _ = w.Write([]byte(`{"errors": [{"message": "Query has complexity of 300, which exceeds max complexity of 250"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"data": {"project": {"items": {"nodes": []}}}}`))
	})
	c, project := NewClient(srv.Client(), newPool(cred(srv.URL, "t")), []string{host}), Project{Host: host, Path: "a/b"}
	fetch := map[string]func([]int32) error{
		"issues": func(n []int32) error {
			_, err := fetchBatch[gqlIssue](t.Context(), c, project, queryFetchIssues, n)
			return err
		},
		"merge requests": func(n []int32) error {
			_, err := fetchBatch[gqlMergeRequest](t.Context(), c, project, queryFetchMergeRequests, n)
			return err
		},
	}
	numbers := []int32{1, 2, 3}
	jobs := halves(numbers, func(n []int32) river.JobArgs { return FetchIssuesArgs{Project: project, Numbers: n} })
	var split []int32
	for name, f := range fetch {
		if err := f(numbers); !errors.Is(err, ErrQueryTooLarge) {
			t.Errorf("%s: full batch: %v, want ErrQueryTooLarge", name, err)
		}
		split = nil
		for _, j := range jobs {
			half := j.Args.(FetchIssuesArgs).Numbers
			split = append(split, half...)
			if err := f(half); err != nil {
				t.Errorf("%s: half %v: %v", name, half, err)
			}
		}
	}
	if len(jobs) != 2 || !slices.Equal(split, numbers) {
		t.Errorf("halves of %v = %+v", numbers, jobs)
	}
}

func TestMissingProjectIsPermanent(t *testing.T) {
	srv, host := instance(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data": {"project": null}}`))
	})
	c := NewClient(srv.Client(), newPool(cred(srv.URL, "t")), []string{host})
	_, err := queryItems[listedItem](t.Context(), c, Project{Host: host, Path: "a/b"}, queryListIssues, map[string]any{})
	if !errors.Is(err, jobkit.ErrPermanent) {
		t.Errorf("err = %v, want ErrPermanent", err)
	}
}

// ---- store.go ----

// A merge request as queryFetchMergeRequests returns it. Its notes have
// another page; its commits don't.
const mergeRequestFixture = `{
  "id": "gid://gitlab/MergeRequest/159993011", "iid": "1000", "title": "Add flag", "description": "", "state": "merged",
  "webUrl": "https://gitlab.com/o/r/-/merge_requests/1000", "author": {"username": "alice"},
  "assignees": {"nodes": [{"username": "alice"}]}, "labels": {"nodes": [{"title": "type::feature"}]},
  "milestone": {"title": "v1"}, "userNotesCount": 75, "upvotes": 2, "downvotes": 1,
  "createdAt": "2024-01-01T00:00:00Z", "updatedAt": "2024-01-03T00:00:00Z", "closedAt": null,
  "draft": false, "mergedAt": "2024-01-02T00:00:00Z", "mergeUser": {"username": "carol"},
  "reviewers": {"nodes": [{"username": "bob"}]}, "approvedBy": {"nodes": [{"username": "bob"}]},
  "sourceBranch": "feat", "targetBranch": "main", "sourceProject": null,
  "diffHeadSha": "aaaa", "mergeCommitSha": null, "squash": true, "commitCount": 2,
  "diffStatsSummary": {"additions": 10, "deletions": 2, "fileCount": 3},
  "commits": {"pageInfo": {"hasNextPage": false, "endCursor": "Mg"}, "nodes": [{"sha": "aaaa"}, {"sha": "1111"}]},
  "notes": {"pageInfo": {"hasNextPage": true, "endCursor": "N1"}, "nodes": [
    {"id": "gid://gitlab/DiffNote/1155214844", "system": false, "internal": false, "body": "nit", "author": {"username": "bob"},
     "systemNoteMetadata": null, "discussion": {"id": "gid://gitlab/Discussion/c330c8"}, "resolvable": true, "resolved": false,
     "position": {"filePath": "main.go", "oldLine": null, "newLine": 27},
     "createdAt": "2024-01-01T01:00:00Z", "updatedAt": "2024-01-01T01:00:00Z"},
    {"id": "gid://gitlab/Note/2434383065", "system": true, "internal": null, "body": "approved this merge request", "author": null,
     "systemNoteMetadata": {"action": "approved"}, "discussion": null, "resolvable": false, "resolved": false, "position": null,
     "createdAt": "2024-01-01T02:00:00Z", "updatedAt": "2024-01-01T02:00:00Z"}]}
}`

func mergeRequestBatch(t *testing.T, fixture string) *batch {
	t.Helper()
	var n node[gqlMergeRequest]
	if err := json.Unmarshal([]byte(fixture), &n); err != nil {
		t.Fatal(err)
	}
	b := &batch{project: Project{RepositoryID: 7, Host: "gitlab.com", Path: "o/r"}}
	b.addMergeRequest(n)
	if b.err != nil {
		t.Fatal(b.err)
	}
	return b
}

func TestBatchMapsMergeRequest(t *testing.T) {
	b := mergeRequestBatch(t, mergeRequestFixture)
	mr := b.mergeRequests[0]
	if mr.GitlabID != 159993011 || mr.Number != 1000 || mr.State != "merged" || mr.Description != nil ||
		*mr.MergedByUsername != "carol" || !slices.Equal(mr.ApproverUsernames, []string{"bob"}) ||
		mr.SourcePathWithNamespace != nil || mr.MergeCommitSha != nil || *mr.LinesAdded != 10 || *mr.FilesChanged != 3 ||
		*mr.MilestoneTitle != "v1" || mr.CommentCount != 75 {
		t.Errorf("merge request row = %+v", mr)
	}
	raw := string(mr.RawPayload)
	if strings.Contains(raw, `"notes"`) || strings.Contains(raw, `"commits"`) || !strings.Contains(raw, `"squash"`) {
		t.Errorf("raw_payload = %s", raw)
	}
	if len(b.commits) != 2 || b.commits[1].Position != 1 || b.commits[1].Sha != "1111" ||
		len(b.commitTrims) != 1 || b.commitTrims[0].CommitCount != 2 {
		t.Errorf("commits = %+v, trims = %+v", b.commits, b.commitTrims)
	}

	if len(b.notes) != 2 {
		t.Fatalf("notes = %+v", b.notes)
	}
	if n := b.notes[0]; n.GitlabID != 1155214844 || n.NoteableType != noteableMergeRequest || n.NoteableNumber != 1000 ||
		*n.DiscussionGitlabID != "c330c8" || *n.DiffPath != "main.go" || *n.DiffLine != 27 || n.DiffOldLine != nil ||
		n.IsResolved == nil || *n.IsResolved || n.SystemAction != nil {
		t.Errorf("diff note = %+v", n)
	}
	if n := b.notes[1]; !n.IsSystem || *n.SystemAction != "approved" || n.AuthorUsername != nil || n.IsResolved != nil || n.DiffPath != nil {
		t.Errorf("system note = %+v", n)
	}

	want := FetchConnectionArgs{Project: b.project, Connection: ConnMergeRequestNotes, Number: 1000, Cursor: "N1"}
	if len(b.jobs) != 1 || b.jobs[0].Args != want {
		t.Errorf("jobs = %+v, want %+v", b.jobs, want)
	}
	names := b.usernames()
	slices.Sort(names)
	if want := []string{"alice", "alice", "bob", "bob", "bob", "carol"}; !slices.Equal(names, want) {
		t.Errorf("usernames = %v, want %v", names, want)
	}

	// Before the merge, mergeUser is who set it to auto-merge.
	open := mergeRequestBatch(t, strings.Replace(mergeRequestFixture, `"state": "merged"`, `"state": "opened"`, 1))
	if u := open.mergeRequests[0].MergedByUsername; u != nil {
		t.Errorf("open merge request merged by %s", *u)
	}

	// GitLab reports 0 files for some merge requests that change lines.
	unknown := mergeRequestBatch(t, strings.Replace(mergeRequestFixture, `"fileCount": 3`, `"fileCount": 0`, 1))
	if n := unknown.mergeRequests[0].FilesChanged; n != nil {
		t.Errorf("files_changed = %d, want unknown", *n)
	}
}

func TestCommitPagesTrimOnlyAfterTheLast(t *testing.T) {
	b, updated := &batch{}, time.Date(2024, 1, 3, 0, 0, 0, 0, time.UTC)
	b.addCommits(1, updated, 0, conn[gqlCommitRef]{PageInfo: gqlPageInfo{HasNextPage: true, EndCursor: "MTAw"}, Nodes: make([]gqlCommitRef, 100)})
	want := FetchConnectionArgs{Connection: ConnMergeRequestCommits, Number: 1, Cursor: "MTAw", Offset: 100, ParentUpdatedAt: updated}
	if len(b.commitTrims) != 0 || len(b.jobs) != 1 || b.jobs[0].Args != want {
		t.Fatalf("first page: trims %+v, jobs %+v", b.commitTrims, b.jobs)
	}
	b.addCommits(1, updated, 100, conn[gqlCommitRef]{Nodes: make([]gqlCommitRef, 5)})
	if len(b.commitTrims) != 1 || b.commitTrims[0].CommitCount != 105 || b.commits[104].Position != 104 {
		t.Errorf("last page: trims %+v", b.commitTrims)
	}
}

func TestBatchMapsIssue(t *testing.T) {
	var n node[gqlIssue]
	err := json.Unmarshal([]byte(`{"id": "gid://gitlab/Issue/105226061", "iid": "5", "title": "Bug", "description": "text",
		"state": "closed", "type": "INCIDENT", "confidential": true, "author": {"username": "alice"},
		"assignees": {"nodes": []}, "labels": {"nodes": []}, "milestone": null, "userNotesCount": 0,
		"createdAt": "2024-01-01T00:00:00Z", "updatedAt": "2024-01-02T00:00:00Z", "closedAt": "2024-01-02T00:00:00Z",
		"notes": {"pageInfo": {"hasNextPage": false, "endCursor": null}, "nodes": []}}`), &n)
	if err != nil {
		t.Fatal(err)
	}
	b := &batch{project: Project{RepositoryID: 7}}
	b.addIssue(n)
	is := b.issues[0]
	if is.Number != 5 || is.IssueType != "incident" || !is.IsConfidential || *is.Description != "text" ||
		is.LabelNames == nil || is.AssigneeUsernames == nil || is.GitlabClosedAt == nil || len(b.jobs) != 0 {
		t.Errorf("issue row = %+v, jobs = %+v", is, b.jobs)
	}
}

func TestProjectRow(t *testing.T) {
	var n node[gqlProject]
	err := json.Unmarshal([]byte(`{"id": "gid://gitlab/Project/34675721", "fullPath": "g/s/cli", "description": "",
		"visibility": "public", "isForked": true, "forkedFrom": {"fullPath": "up/cli"}, "topics": null,
		"languages": [{"name": "Go", "share": 99.39}], "repository": {"rootRef": "main"}, "starCount": 3, "forksCount": 1,
		"openIssuesCount": null, "openMergeRequestsCount": 0,
		"createdAt": "2024-01-01T00:00:00Z", "updatedAt": "2024-01-02T00:00:00Z", "lastActivityAt": null}`), &n)
	if err != nil {
		t.Fatal(err)
	}
	r, err := projectRow(7, n)
	if err != nil || r.GitlabID != 34675721 || r.Description != nil || *r.ParentPathWithNamespace != "up/cli" ||
		r.TopicNames == nil || string(r.LanguagePercentages) != `{"Go":99.39}` || *r.DefaultBranch != "main" ||
		r.OpenIssueCount != nil || *r.OpenMergeRequestCount != 0 {
		t.Errorf("row = %+v, %v", r, err)
	}
}

func TestUserRowsReportsMissing(t *testing.T) {
	rows, missing := userRows("gitlab.com", []node[gqlUser]{{V: gqlUser{ID: 1, Username: "Alice"}}}, []string{"alice", "gone"})
	if len(rows) != 1 || rows[0].Host != "gitlab.com" || !slices.Equal(missing, []string{"gone"}) {
		t.Errorf("rows = %+v, missing = %v", rows, missing)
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

// ---- PostgreSQL ----

// TestStore verifies against PostgreSQL that writes converge (retries, late
// older snapshots, force pushes), that profiles are per instance, and that
// removing a data part leaves the others. Set TEST_DATABASE_URL to a migrated
// database to run it; everything is rolled back.
func TestStore(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	p := New(platform.Deps{DB: pool}, Config{})
	q := p.q.WithTx(tx)

	scan := func(sql string, args ...any) (out string) {
		t.Helper()
		if err := tx.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	var repoID int64
	if err := tx.QueryRow(ctx, `INSERT INTO repositories (url, host, path) VALUES ('https://gitlab.test/o/r', 'gitlab.test', 'o/r') RETURNING id`).Scan(&repoID); err != nil {
		t.Fatal(err)
	}
	write := func(fixture string) {
		t.Helper()
		var n node[gqlMergeRequest]
		if err := json.Unmarshal([]byte(fixture), &n); err != nil {
			t.Fatal(err)
		}
		b := &batch{project: Project{RepositoryID: repoID}}
		b.addMergeRequest(n)
		if err := b.write(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	write(mergeRequestFixture)
	write(mergeRequestFixture)
	pushed := strings.NewReplacer(`"updatedAt": "2024-01-03`, `"updatedAt": "2024-01-04`, `"Add flag"`, `"Renamed"`,
		`{"sha": "aaaa"}, {"sha": "1111"}`, `{"sha": "2222"}`).Replace(mergeRequestFixture)
	write(pushed)
	if got := scan(`SELECT string_agg(sha, ',' ORDER BY position) FROM gitlab_merge_request_commits WHERE repository_id = $1`, repoID); got != "2222" {
		t.Errorf("commits after a force push = %s", got)
	}
	// A late older snapshot, a further page of its commits, and one from when
	// the merge request had none.
	write(mergeRequestFixture)
	late, older := &batch{project: Project{RepositoryID: repoID}}, time.Date(2024, 1, 3, 0, 0, 0, 0, time.UTC)
	late.addCommits(1000, older, 2, conn[gqlCommitRef]{Nodes: []gqlCommitRef{{Sha: "3333"}}})
	late.addCommits(1000, older, 0, conn[gqlCommitRef]{})
	if err := late.write(ctx, q); err != nil {
		t.Fatal(err)
	}
	if got := scan(`SELECT coalesce(string_agg(sha, ',' ORDER BY position), '') FROM gitlab_merge_request_commits WHERE repository_id = $1`, repoID); got != "2222" {
		t.Errorf("commits after a late older snapshot = %s, want the newer snapshot's", got)
	}
	if got := scan(`SELECT title FROM gitlab_merge_requests WHERE repository_id = $1`, repoID); got != "Renamed" {
		t.Errorf("title = %s, want the newer snapshot's", got)
	}
	if got := scan(`SELECT count(*)::text FROM gitlab_notes WHERE repository_id = $1`, repoID); got != "2" {
		t.Errorf("notes = %s, want 2", got)
	}

	// The same account ID on two instances is two accounts; a username freed
	// by a rename moves to its new account.
	user := func(host string, id int64, name string) sqlc.UpsertUserParams {
		return sqlc.UpsertUserParams{Host: host, GitlabID: id, Username: name, State: "active", RawPayload: json.RawMessage(`{}`)}
	}
	for _, u := range []sqlc.UpsertUserParams{user("a.test", 1, "Bob"), user("b.test", 1, "bob"), user("a.test", 2, "bob")} {
		if err := writeUsers(ctx, q, u.Host, []sqlc.UpsertUserParams{u}, []string{"alice"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := scan(`SELECT string_agg(host || gitlab_id, ',' ORDER BY host) FROM gitlab_users WHERE host IN ('a.test', 'b.test')`); got != "a.test2,b.test1" {
		t.Errorf("users = %s", got)
	}
	jobs, err := unminedUserJobs(ctx, q, 99, "a.test", []string{"BOB", "alice", "Carol", "carol"})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs = %+v, %v; want one drain", jobs, err)
	}
	jobs, _, err = claimUserJobs(ctx, q, 99, "a.test", 1)
	if err != nil || len(jobs) != 1 || !slices.Equal(jobs[0].Args.(FetchUsersArgs).Usernames, []string{"carol"}) {
		t.Errorf("drained jobs = %+v, %v; known and missing accounts must be skipped", jobs, err)
	}

	// An issue shares the merge request's number; removing issues keeps the
	// merge request's notes.
	issues := &batch{project: Project{RepositoryID: repoID}}
	issues.addIssue(node[gqlIssue]{V: gqlIssue{gqlItem: gqlItem{ID: 1, IID: 1000, State: "opened", Notes: conn[node[gqlNote]]{
		Nodes: []node[gqlNote]{{V: gqlNote{ID: 5}, Raw: json.RawMessage(`{}`)}}}}}, Raw: json.RawMessage(`{}`)})
	if err := issues.write(ctx, q); err != nil {
		t.Fatal(err)
	}
	remove := func(key string) error {
		return pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error { return p.DeleteRepositoryData(ctx, tx, repoID, key) })
	}
	if err := remove(ResourceIssues); err != nil {
		t.Fatal(err)
	}
	c, err := q.RepositoryDataCounts(ctx, repoID)
	if err != nil || c.IssueCount != 0 || c.MergeRequestCount != 1 {
		t.Errorf("counts = %+v, %v", c, err)
	}
	if got := scan(`SELECT count(*)::text FROM gitlab_notes WHERE repository_id = $1`, repoID); got != "2" {
		t.Errorf("notes after removing issues = %s, want the merge request's 2", got)
	}
	if err := remove(ResourceUsers); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("removing users: %v, want ErrNotFound", err)
	}
}

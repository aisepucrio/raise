package stackoverflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"raise/internal/jobkit"
	"raise/internal/platform"
	"raise/internal/platform/stackoverflow/sqlc"
)

// ---- client.go ----

type fakeLease struct {
	id          int64
	token       string
	reported    []platform.Quota
	invalidated bool
}

func (l *fakeLease) Credential() platform.Credential {
	secret := map[string]string{"key": "k" + strconv.FormatInt(l.id, 10)}
	if l.token != "" {
		secret["access_token"] = l.token
	}
	return platform.Credential{ID: l.id, Secret: secret}
}
func (l *fakeLease) Report(_ context.Context, q platform.Quota) error {
	l.reported = append(l.reported, q)
	return nil
}
func (l *fakeLease) Invalidate(context.Context, string) error { l.invalidated = true; return nil }

// fakeLeaser leases credentials 1..n in turn, skipping invalidated ones.
type fakeLeaser struct {
	n      int64
	next   int64
	token  string // every credential's access token, if set
	leases []*fakeLease
}

func (f *fakeLeaser) Lease(context.Context, platform.ID, string) (platform.Lease, error) {
	for range f.n {
		f.next = f.next%f.n + 1
		if !slices.ContainsFunc(f.leases, func(l *fakeLease) bool { return l.id == f.next && l.invalidated }) {
			l := &fakeLease{id: f.next, token: f.token}
			f.leases = append(f.leases, l)
			return l, nil
		}
	}
	return nil, fmt.Errorf("%w for platform %s", jobkit.ErrNoCredential, ID)
}

func (f *fakeLeaser) Candidates(context.Context, platform.ID) ([]int64, error) {
	return nil, errors.New("stackoverflow leases from the pool")
}

func (f *fakeLeaser) LeaseID(context.Context, platform.ID, string, int64) (platform.Lease, error) {
	return nil, errors.New("stackoverflow leases from the pool")
}

func testClient(t *testing.T, n int64, handler http.HandlerFunc) (*Client, *fakeLeaser) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	leaser := &fakeLeaser{n: n}
	return NewClient(srv.Client(), srv.URL, leaser), leaser
}

func TestClientGet(t *testing.T) {
	c, leaser := testClient(t, 1, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/questions" || q.Get("site") != "stackoverflow" || q.Get("key") != "k1" || q.Get("tagged") != "go" {
			t.Errorf("request = %s", r.URL)
		}
		if q.Has("access_token") {
			t.Error("access_token sent for a credential without one")
		}
		_, _ = w.Write([]byte(`{"items":[{"question_id":1}],"has_more":true,"quota_max":10000,"quota_remaining":9000}`))
	})
	var out []struct {
		QuestionID int64 `json:"question_id"`
	}
	hasMore, err := c.Get(context.Background(), "/questions", "/questions", map[string][]string{"tagged": {"go"}}, &out)
	if err != nil || !hasMore || len(out) != 1 || out[0].QuestionID != 1 {
		t.Fatalf("Get = %v, %v, %+v", hasMore, err, out)
	}
	got := leaser.leases[0].reported
	if len(got) != 1 || got[0].RequestsRemaining != 9000 || got[0].RequestLimit != 10000 || got[0].Scope != scope ||
		got[0].ResetsAt.Hour() != 0 || !got[0].ResetsAt.After(time.Now()) {
		t.Errorf("reported quota = %+v", got)
	}
}

func TestClientRotatesOnRejectedKey(t *testing.T) {
	c, leaser := testClient(t, 2, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") == "k1" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error_id":400,"error_name":"bad_parameter","error_message":"key is not valid"}`))
			return
		}
		_, _ = w.Write([]byte(`{"items":[],"has_more":false,"quota_max":10000,"quota_remaining":1}`))
	})
	if _, err := c.Get(context.Background(), "/info", "/info", nil, &[]struct{}{}); err != nil {
		t.Fatal(err)
	}
	if len(leaser.leases) != 2 || !leaser.leases[0].invalidated || leaser.leases[1].invalidated {
		t.Errorf("leases = %+v, want key 1 invalidated, then key 2", leaser.leases)
	}
}

func TestClientErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body  string
		status      int
		check       func(error) bool
		invalidated bool
	}{
		{"bad parameter", `{"error_id":400,"error_name":"bad_parameter","error_message":"sort"}`, 400,
			func(err error) bool { return errors.Is(err, jobkit.ErrPermanent) }, false},
		{"no method", `{"error_id":404,"error_name":"no_method","error_message":"x"}`, 400,
			func(err error) bool { return errors.Is(err, jobkit.ErrPermanent) }, false},
		{"invalid token", `{"error_id":402,"error_name":"invalid_access_token","error_message":"x"}`, 400,
			// The only key is invalidated, so the pool has none left.
			func(err error) bool { return errors.Is(err, jobkit.ErrNoCredential) }, true},
		{"unavailable", `{"error_id":503,"error_name":"temporarily_unavailable","error_message":"x"}`, 400,
			func(err error) bool { var rl *jobkit.RateLimitedError; return errors.As(err, &rl) }, false},
		{"internal", `{"error_id":500,"error_name":"internal_error","error_message":"x"}`, 400,
			func(err error) bool {
				var rl *jobkit.RateLimitedError
				return err != nil && !errors.Is(err, jobkit.ErrPermanent) && !errors.As(err, &rl)
			}, false},
		{"gateway", `<html>bad gateway</html>`, 502,
			func(err error) bool { return err != nil && !errors.Is(err, jobkit.ErrPermanent) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, leaser := testClient(t, 1, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			_, err := c.Get(context.Background(), "/m", "/m", nil, &[]struct{}{})
			if !tc.check(err) {
				t.Errorf("err = %v", err)
			}
			if leaser.leases[0].invalidated != tc.invalidated {
				t.Errorf("invalidated = %v, want %v", leaser.leases[0].invalidated, tc.invalidated)
			}
		})
	}
}

func TestClientThrottleViolation(t *testing.T) {
	c, leaser := testClient(t, 1, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error_id":502,"error_name":"throttle_violation","error_message":"too many requests from this IP, more requests available in 3600 seconds"}`))
	})
	_, err := c.Get(context.Background(), "/m", "/m", nil, &[]struct{}{})
	var rl *jobkit.RateLimitedError
	if !errors.As(err, &rl) || time.Until(rl.ResetAt) < 59*time.Minute {
		t.Fatalf("err = %v, want a rate limit for an hour", err)
	}
	if got := leaser.leases[0].reported; len(got) != 1 || got[0].RequestsRemaining != 0 || !got[0].ResetsAt.Equal(rl.ResetAt) {
		t.Errorf("reported = %+v, want the key exhausted until the reset", got)
	}
}

func TestClientBackoff(t *testing.T) {
	calls := 0
	c, _ := testClient(t, 1, func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"items":[],"has_more":false,"backoff":10,"quota_max":10000,"quota_remaining":1}`))
	})
	ctx := context.Background()
	if _, err := c.Get(ctx, "/questions", "/questions", nil, &[]struct{}{}); err != nil {
		t.Fatal(err)
	}
	// The same method waits; another doesn't.
	_, err := c.Get(ctx, "/questions", "/questions", nil, &[]struct{}{})
	var rl *jobkit.RateLimitedError
	if !errors.As(err, &rl) || time.Until(rl.ResetAt) < 9*time.Second {
		t.Errorf("err = %v, want a 10s back-off", err)
	}
	if _, err := c.Get(ctx, "/users/{ids}", "/users/1", nil, &[]struct{}{}); err != nil {
		t.Errorf("other method: %v", err)
	}
	// Once the back-off has passed, the method is called again.
	c.now = func() time.Time { return time.Now().Add(11 * time.Second) }
	if _, err := c.Get(ctx, "/questions", "/questions", nil, &[]struct{}{}); err != nil {
		t.Errorf("after back-off: %v", err)
	}
	if calls != 3 {
		t.Errorf("calls = %d, want 3", calls)
	}
}

// secretKey and secretToken are credential values that must never appear
// in an error: job errors are stored and served by the API.
const (
	secretKey   = "sEcReTkEy((xyz"
	secretToken = "sEcReTtOkEn))abc"
)

func secretCredential() platform.Credential {
	return platform.Credential{ID: 9, Secret: map[string]string{"key": secretKey, "access_token": secretToken}}
}

func assertNoSecret(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, v := range []string{secretKey, secretToken, url.QueryEscape(secretKey), url.QueryEscape(secretToken), "key=", "access_token="} {
		if strings.Contains(err.Error(), v) {
			t.Errorf("error exposes %q: %v", v, err)
		}
	}
}

// secretLeaser leases secretCredential.
type secretLeaser struct{ fakeLeaser }

func (f *secretLeaser) Lease(context.Context, platform.ID, string) (platform.Lease, error) {
	return secretLease{}, nil
}

type secretLease struct{}

func (secretLease) Credential() platform.Credential              { return secretCredential() }
func (secretLease) Report(context.Context, platform.Quota) error { return nil }
func (secretLease) Invalidate(context.Context, string) error     { return nil }

func TestClientTransportErrorsHideCredential(t *testing.T) {
	// Connection refused: a server that has gone.
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	c := NewClient(gone.Client(), gone.URL, &secretLeaser{})
	_, err := c.Get(context.Background(), "/questions", "/questions", url.Values{"tagged": {"go"}}, &[]struct{}{})
	assertNoSecret(t, err)
	if !strings.Contains(err.Error(), "/questions") {
		t.Errorf("error lost the path: %v", err)
	}

	// A client timeout, whose error also quotes the URL.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(slow.Close)
	hc := slow.Client()
	hc.Timeout = 50 * time.Millisecond
	c = NewClient(hc, slow.URL, &secretLeaser{})
	_, err = c.Get(context.Background(), "/questions", "/questions", nil, &[]struct{}{})
	assertNoSecret(t, err)

	// Cancellation stays recognisable.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c = NewClient(slow.Client(), slow.URL, &secretLeaser{})
	_, err = c.Get(ctx, "/questions", "/questions", nil, &[]struct{}{})
	assertNoSecret(t, err)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}

	// A malformed base URL fails building the request, also quoting it.
	c = NewClient(http.DefaultClient, "http://bad host", &secretLeaser{})
	_, err = c.Get(context.Background(), "/questions", "/questions", nil, &[]struct{}{})
	assertNoSecret(t, err)
}

func TestRedactErrorScrubsSecretsInCause(t *testing.T) {
	// A cause that quotes a secret itself (not a *url.Error) is scrubbed.
	err := redactError("/info", fmt.Errorf("dial failed for key=%s&access_token=%s", secretKey, url.QueryEscape(secretToken)), secretCredential())
	if strings.Contains(err.Error(), secretKey) || strings.Contains(err.Error(), url.QueryEscape(secretToken)) ||
		!strings.Contains(err.Error(), "[REDACTED]") {
		t.Errorf("err = %v", err)
	}
}

func TestTestCredentialTransportErrorHidesCredential(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	p := &Platform{deps: platform.Deps{HTTP: gone.Client()}, client: NewClient(gone.Client(), gone.URL, &fakeLeaser{})}
	_, err := p.TestCredential(context.Background(), secretCredential())
	assertNoSecret(t, err)
}

// ---- platform.go ----

func TestParseParams(t *testing.T) {
	p, err := parseParams(json.RawMessage(`{"tags":[" Go ","c#","go","node.js"],"users":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Tags, []string{"go", "c#", "node.js"}) || !p.Users {
		t.Errorf("params = %+v", p)
	}
	for _, raw := range []string{
		`{}`,
		`{"tags":[]}`,
		`{"tags":["has space"]}`,
		`{"tags":["go"],"unknown":1}`,
		`{"tags":["go"],"created_since":"2024-01-01T00:00:00Z","created_until":"2023-01-01T00:00:00Z"}`,
		`{"tags":["` + strings.Repeat("a", 36) + `"]}`,
	} {
		if _, err := parseParams(json.RawMessage(raw)); err == nil {
			t.Errorf("parseParams(%s) accepted", raw)
		}
	}
}

// ---- workers.go ----

func TestListWindows(t *testing.T) {
	start := time.Date(2020, 6, 1, 0, 0, 0, 0, time.UTC)
	now := start.Add(2*listWindow + time.Hour)
	open := listWindows(start, nil, now)
	if len(open) != 3 || open[2].End != nil || !open[1].End.Equal(start.Add(2*listWindow)) {
		t.Errorf("open windows = %+v", open)
	}
	until := start.Add(listWindow / 2)
	if w := listWindows(start, &until, now); len(w) != 1 || !w[0].End.Equal(until) {
		t.Errorf("bounded windows = %+v", w)
	}
	if w := listWindows(now, nil, start); len(w) != 1 || w[0].End != nil {
		t.Errorf("start after now = %+v, want one open window", w)
	}
	if w := listWindows(until, &start, now); w != nil {
		t.Errorf("empty range = %+v", w)
	}
}

func TestListQuery(t *testing.T) {
	since := time.Unix(1_700_000_000, 0)
	until := time.Unix(1_600_000_000, 500)
	a := ListQuestionsArgs{Tag: "go", CreatedSince: time.Unix(1_500_000_000, 0), CreatedUntil: &until}
	q, sort, minimum := listQuery(a)
	if sort != "creation" || minimum != 0 || q.Has("min") || q.Get("fromdate") != "1500000000" ||
		q.Get("todate") != "1600000001" || q.Get("order") != "asc" || q.Get("page") != "1" || q.Get("tagged") != "go" {
		t.Errorf("first page: %s, %s, %d", q.Encode(), sort, minimum)
	}
	a.After, a.Page = 1_550_000_000, 3
	if q, _, minimum := listQuery(a); q.Get("min") != "1550000000" || minimum != a.After || q.Get("page") != "3" {
		t.Errorf("next page: %s", q.Encode())
	}
	a.Since, a.After, a.Page = &since, 0, 0
	if q, sort, minimum := listQuery(a); sort != "activity" || q.Get("sort") != "activity" || minimum != since.Unix() {
		t.Errorf("incremental: %s", q.Encode())
	}
	a.After = since.Unix() + 60
	if _, _, minimum := listQuery(a); minimum != a.After {
		t.Errorf("incremental next page min = %d", minimum)
	}
}

func TestCeilUnix(t *testing.T) {
	exact := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	if got := ceilUnix(exact); got != exact.Unix() {
		t.Errorf("exact = %d", got)
	}
	if got := ceilUnix(exact.Add(500 * time.Millisecond)); got != exact.Unix()+1 {
		t.Errorf("fractional = %d", got)
	}
	if got := ceilUnix(exact.Add(time.Nanosecond)); got != exact.Unix()+1 {
		t.Errorf("a nanosecond past = %d", got)
	}
}

// Stack Exchange dates are whole seconds; fromdate and min are inclusive,
// todate exclusive (checked against the live API).
func TestBoundsAtFractionalSeconds(t *testing.T) {
	noon := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	half := noon.Add(500 * time.Millisecond)
	for _, tc := range []struct {
		name         string
		since, until time.Time
		from, to     int64
	}{
		// created_since 12:00:00.5 excludes a question at 12:00:00;
		// created_until 12:00:00.5 includes it.
		{"fractional", half, half.Add(time.Hour), noon.Unix() + 1, noon.Unix() + 3601},
		// Exact seconds map unchanged: since includes 12:00:00, until
		// excludes 13:00:00.
		{"exact", noon, noon.Add(time.Hour), noon.Unix(), noon.Unix() + 3600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, _, _ := listQuery(ListQuestionsArgs{Tag: "go", CreatedSince: tc.since, CreatedUntil: &tc.until})
			if q.Get("fromdate") != strconv.FormatInt(tc.from, 10) || q.Get("todate") != strconv.FormatInt(tc.to, 10) {
				t.Errorf("fromdate = %s, todate = %s, want %d, %d", q.Get("fromdate"), q.Get("todate"), tc.from, tc.to)
			}
			// The activity lower bound is rounded the same way.
			since := tc.since
			q, _, minimum := listQuery(ListQuestionsArgs{Tag: "go", CreatedSince: noon.Add(-time.Hour), Since: &since})
			if minimum != tc.from || q.Get("min") != strconv.FormatInt(tc.from, 10) {
				t.Errorf("min = %s, want %d", q.Get("min"), tc.from)
			}
		})
	}
}

func TestNextPage(t *testing.T) {
	qs := []restQuestion{{CreationDate: 10, LastActivityDate: 50}, {CreationDate: 20, LastActivityDate: 40}}
	if after, page := nextPage(qs, "creation", 5, 0); after != 20 || page != 0 {
		t.Errorf("creation = %d, %d", after, page)
	}
	if after, page := nextPage(qs, "activity", 5, 0); after != 40 || page != 0 {
		t.Errorf("activity = %d, %d", after, page)
	}
	// A page entirely within min's second pages within that second.
	if after, page := nextPage(qs, "creation", 20, 0); after != 20 || page != 2 {
		t.Errorf("stuck page = %d, %d", after, page)
	}
	if after, page := nextPage(qs, "creation", 20, 2); after != 20 || page != 3 {
		t.Errorf("stuck page 2 = %d, %d", after, page)
	}
	// Past that second, the cursor moves again from the first page.
	if after, page := nextPage(qs, "creation", 15, 3); after != 20 || page != 0 {
		t.Errorf("unstuck = %d, %d", after, page)
	}
}

func TestUserJobs(t *testing.T) {
	ids := make([]int64, 250)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	jobs := userJobs(ids)
	if len(jobs) != 3 || len(jobs[2].Args.(FetchUsersArgs).UserIDs) != 50 {
		t.Errorf("jobs = %d", len(jobs))
	}
	if userJobs(nil) != nil {
		t.Error("jobs for no users")
	}
}

// ---- store.go ----

func loadQuestions(t *testing.T) []node[restQuestion] {
	t.Helper()
	b, err := os.ReadFile("testdata/questions.json")
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		Items []node[restQuestion] `json:"items"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	return w.Items
}

// fetched is a request time with sub-microsecond digits, which the batch
// truncates to PostgreSQL's precision.
var fetched = time.Date(2026, 12, 19, 12, 0, 0, 123456789, time.UTC)

func TestBatchMapsQuestion(t *testing.T) {
	b := newBatch(fetched)
	b.addQuestion(loadQuestions(t)[0])
	if b.err != nil {
		t.Fatal(b.err)
	}
	if len(b.questions) != 1 {
		t.Fatalf("questions = %d", len(b.questions))
	}
	q := b.questions[0].question
	if want := fetched.Truncate(time.Microsecond); !q.LastMinedAt.Equal(want) {
		t.Errorf("last_mined_at = %v, want the request time %v", q.LastMinedAt, want)
	}
	if q.StackoverflowID != 11227809 || q.Title == "" || q.BodyHTML == "" || q.BodyMarkdown == "" ||
		!slices.Contains(q.TagNames, "java") || q.ViewCount == 0 || q.UpVoteCount == 0 || q.AnswerCount != 25 ||
		q.AcceptedAnswerStackoverflowID == nil || q.OwnerStackoverflowID == nil ||
		!q.StackoverflowCreatedAt.Equal(time.Unix(1340805096, 0)) || q.StackoverflowLastEditedAt == nil {
		t.Errorf("question = %+v", q)
	}
	var raw map[string]any
	if err := json.Unmarshal(q.RawPayload, &raw); err != nil || raw["answers"] != nil || raw["comments"] != nil || raw["title"] == nil {
		t.Errorf("raw payload keeps nested lists or lost fields: %v", err)
	}
}

func TestBatchMapsNestedData(t *testing.T) {
	b := newBatch(fetched)
	b.addQuestion(loadQuestions(t)[0])
	r := b.questions[0]
	if len(r.answers) != 2 || len(r.comments) != 5 {
		t.Fatalf("answers = %d, comments = %d", len(r.answers), len(r.comments))
	}
	a := r.answers[0]
	if !a.LastMinedAt.Equal(r.question.LastMinedAt) || !r.comments[0].LastMinedAt.Equal(r.question.LastMinedAt) {
		t.Error("answers and comments must carry their question snapshot's request time")
	}
	if a.StackoverflowID != 11227877 || a.QuestionStackoverflowID != 11227809 || a.Link == "" || a.BodyMarkdown == "" || a.CommentCount != 13 {
		t.Errorf("answer = %+v", a)
	}
	var raw map[string]any
	if err := json.Unmarshal(a.RawPayload, &raw); err != nil || raw["comments"] != nil {
		t.Errorf("answer raw payload keeps comments: %v", err)
	}
	var onAnswer, deleted, replies int
	for _, c := range r.comments {
		if c.QuestionStackoverflowID != 11227809 || c.BodyHTML == "" {
			t.Errorf("comment = %+v", c)
		}
		if c.PostType == "answer" {
			onAnswer++
			if c.PostStackoverflowID != 11227877 {
				t.Errorf("answer comment's post = %d", c.PostStackoverflowID)
			}
		}
		if c.OwnerStackoverflowID == nil {
			deleted++
		}
		if c.ReplyToStackoverflowID != nil {
			replies++
		}
	}
	if onAnswer != 2 || deleted != 1 || replies != 2 {
		t.Errorf("answer comments = %d, deleted owners = %d, replies = %d", onAnswer, deleted, replies)
	}
	// Users: every card with a user ID, once.
	ids := b.userIDs()
	if len(ids) == 0 || !slices.IsSorted(ids) || len(ids) != len(b.cards) {
		t.Errorf("user ids = %v", ids)
	}
	for _, card := range b.cards {
		if card.UserType == "" || card.DisplayName == nil {
			t.Errorf("card = %+v", card)
		}
	}
}

func TestBatchQuestionWithoutAnswers(t *testing.T) {
	b := newBatch(fetched)
	b.addQuestion(node[restQuestion]{
		V:   restQuestion{QuestionID: 7, CreationDate: 1, LastActivityDate: 2},
		Raw: json.RawMessage(`{"question_id":7}`),
	})
	if r := b.questions[0]; b.err != nil || len(r.answers) != 0 || len(r.comments) != 0 || r.question.TagNames == nil {
		t.Errorf("batch = %+v", b)
	}
}

// TestSnapshotsOutOfOrder verifies against PostgreSQL that a question
// snapshot older than the stored one writes nothing under the question, so a
// late job can't bring back answers and comments a newer snapshot deleted,
// also at equal activity (deleting an answer or a comment doesn't bump the
// question). Set TEST_DATABASE_URL to a migrated database to run it.
func TestSnapshotsOutOfOrder(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	q := sqlc.New(pool)

	// IDs unlikely to clash with mined data in a shared test database.
	qid := 9_000_000_000 + time.Now().UnixNano()%1_000_000
	aKeep, aGone, cKeep, cGone := qid*10+1, qid*10+2, qid*10+3, qid*10+4
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, table := range []string{"stackoverflow_comments", "stackoverflow_answers"} {
			_, _ = pool.Exec(ctx, "DELETE FROM "+table+" WHERE question_stackoverflow_id = $1", qid)
		}
		_, _ = pool.Exec(ctx, "DELETE FROM stackoverflow_questions WHERE stackoverflow_id = $1", qid)
	})

	answer := func(id int64) string {
		return fmt.Sprintf(`{"answer_id":%d,"question_id":%d,"body":"a","body_markdown":"a","link":"l","creation_date":10,"last_activity_date":10}`, id, qid)
	}
	comment := func(id, post int64, typ string) string {
		return fmt.Sprintf(`{"comment_id":%d,"post_id":%d,"post_type":%q,"body":"c","body_markdown":"c","creation_date":20}`, id, post, typ)
	}
	snapshot := func(score, activity int, answers, comments []string) node[restQuestion] {
		raw := fmt.Sprintf(`{"question_id":%d,"title":"t","body":"b","body_markdown":"b","link":"l","tags":["go"],
			"score":%d,"creation_date":1,"last_activity_date":%d,"answers":[%s],"comments":[%s]}`,
			qid, score, activity, strings.Join(answers, ","), strings.Join(comments, ","))
		var n node[restQuestion]
		if err := json.Unmarshal([]byte(raw), &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	write := func(fetchedAt time.Time, n node[restQuestion]) {
		t.Helper()
		b := newBatch(fetchedAt)
		b.addQuestion(n)
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return b.write(ctx, q.WithTx(tx)) }); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	state := func() (score int, answers, comments []int64) {
		t.Helper()
		if err := pool.QueryRow(ctx, "SELECT score FROM stackoverflow_questions WHERE stackoverflow_id = $1", qid).Scan(&score); err != nil {
			t.Fatal(err)
		}
		ids := func(table string) []int64 {
			rows, err := pool.Query(ctx, "SELECT stackoverflow_id FROM "+table+" WHERE question_stackoverflow_id = $1 ORDER BY 1", qid)
			if err != nil {
				t.Fatal(err)
			}
			out, err := pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		return score, ids("stackoverflow_answers"), ids("stackoverflow_comments")
	}

	t0 := time.Now().Add(-time.Hour)
	// Job A requests the question with two answers and two comments...
	old := snapshot(1, 100, []string{answer(aKeep), answer(aGone)},
		[]string{comment(cKeep, qid, "question"), comment(cGone, aGone, "answer")})
	// ...then an answer (with its comment) is deleted, which doesn't bump
	// the question, and job B requests it and commits first.
	newer := snapshot(2, 100, []string{answer(aKeep)}, []string{comment(cKeep, qid, "question")})
	write(t0.Add(time.Second), newer)
	write(t0, old) // A commits late
	score, answers, comments := state()
	if score != 2 || !slices.Equal(answers, []int64{aKeep}) || !slices.Equal(comments, []int64{cKeep}) {
		t.Errorf("after a late older snapshot: score %d, answers %v, comments %v; want the newer snapshot's", score, answers, comments)
	}

	// An older snapshot with older activity is ignored the same way, even
	// when requested later (a stale cache).
	write(t0.Add(time.Minute), snapshot(3, 50, []string{answer(aKeep), answer(aGone)}, nil))
	if score, answers, comments = state(); score != 2 || len(answers) != 1 || len(comments) != 1 {
		t.Errorf("after older activity: score %d, answers %v, comments %v", score, answers, comments)
	}

	// A newer snapshot replaces everything, and a retry of it converges.
	latest := snapshot(4, 200, nil, []string{comment(cGone, qid, "question")})
	write(t0.Add(2*time.Minute), latest)
	write(t0.Add(2*time.Minute), latest)
	if score, answers, comments = state(); score != 4 || len(answers) != 0 || !slices.Equal(comments, []int64{cGone}) {
		t.Errorf("after the newest snapshot: score %d, answers %v, comments %v", score, answers, comments)
	}
}

func TestUserRow(t *testing.T) {
	var u node[restUser]
	err := json.Unmarshal([]byte(`{"user_id":22656,"account_id":11683,"display_name":"Jon Skeet","user_type":"registered",
		"location":"Reading, United Kingdom","website_url":"","link":"https://stackoverflow.com/users/22656/jon-skeet",
		"reputation":1500000,"question_count":60,"answer_count":35000,"is_employee":false,"creation_date":1222430705,
		"last_access_date":1700000000,"badge_counts":{"gold":900,"silver":9000,"bronze":9500}}`), &u)
	if err != nil {
		t.Fatal(err)
	}
	r := userRow(u)
	if r.StackoverflowID != 22656 || *r.NetworkAccountID != 11683 || r.WebsiteURL != nil || *r.GoldBadgeCount != 900 ||
		r.StackoverflowCreatedAt == nil || r.StackoverflowLastModifiedAt != nil || *r.AnswerCount != 35000 || r.AboutMe != nil {
		t.Errorf("user = %+v", r)
	}
}

func TestTagRow(t *testing.T) {
	r := tagRow(restTag{Name: "go", Count: 70000, HasSynonyms: true, Synonyms: []string{"golang"}})
	if r.Name != "go" || !slices.Equal(r.SynonymNames, []string{"golang"}) || r.StackoverflowLastActivityAt != nil {
		t.Errorf("tag = %+v", r)
	}
	if r := tagRow(restTag{Name: "x"}); r.SynonymNames == nil {
		t.Error("synonym_names must not be NULL")
	}
}

// ---- datasets.go ----

func TestDatasetsAreValid(t *testing.T) {
	for _, d := range (&Platform{}).Datasets() {
		if err := d.Validate(); err != nil {
			t.Errorf("%s: %v", d.Name, err)
		}
	}
}

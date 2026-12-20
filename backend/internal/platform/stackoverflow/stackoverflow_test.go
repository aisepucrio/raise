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
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"raise/internal/apperr"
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
func (l *fakeLease) Cooldown(context.Context, time.Time) error { return nil }
func (l *fakeLease) Invalidate(context.Context, string) error  { l.invalidated = true; return nil }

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
func (secretLease) Cooldown(context.Context, time.Time) error { return nil }
func (secretLease) Invalidate(context.Context, string) error  { return nil }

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

// ---- handlers.go ----

func TestDeleteUnknownPart(t *testing.T) {
	// Unknown keys fail before any query, so no database is needed.
	err := deletePart(context.Background(), nil, "go", "users")
	if !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("deletePart(users) = %v, want ErrNotFound", err)
	}
}

// TestTagRemoval verifies against PostgreSQL the dashboard's tag scope and
// that removing a tag's data keeps the questions another collected tag also
// has, with everything under them, and deletes users no post refers to any
// more. Set TEST_DATABASE_URL to a migrated database to run it.
func TestTagRemoval(t *testing.T) {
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
	p := &Platform{deps: platform.Deps{DB: pool}, q: sqlc.New(pool)}

	n := time.Now().UnixNano() % 1_000_000
	tagA, tagB, tagC := fmt.Sprintf("rt-a-%d", n), fmt.Sprintf("rt-b-%d", n), fmt.Sprintf("rt-c-%d", n)
	base := 8_000_000_000 + n*100
	// q1 has only tag A; q2 also B (collected), q3 also C (not collected);
	// q4 only B. u1 asked q1 only; u2 asked q2.
	q1, q2, q3, q4 := base+1, base+2, base+3, base+4
	a1, a2, c1 := base+11, base+12, base+21
	u1, u2 := base+31, base+32
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		ids := []int64{q1, q2, q3, q4}
		_, _ = pool.Exec(ctx, "DELETE FROM stackoverflow_comments WHERE question_stackoverflow_id = ANY($1)", ids)
		_, _ = pool.Exec(ctx, "DELETE FROM stackoverflow_answers WHERE question_stackoverflow_id = ANY($1)", ids)
		_, _ = pool.Exec(ctx, "DELETE FROM stackoverflow_questions WHERE stackoverflow_id = ANY($1)", ids)
		_, _ = pool.Exec(ctx, "DELETE FROM stackoverflow_users WHERE stackoverflow_id = ANY($1)", []int64{u1, u2})
		_, _ = pool.Exec(ctx, "DELETE FROM stackoverflow_tags WHERE name = ANY($1)", []string{tagA, tagB, tagC})
	})
	for _, tag := range []string{tagA, tagB} {
		exec(`INSERT INTO stackoverflow_tags (name, question_count, has_synonyms, is_moderator_only, is_required, synonym_names)
		      VALUES ($1, 0, false, false, false, '{}')`, tag)
	}
	created := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, q := range []struct {
		id, owner int64
		tags      []string
	}{{q1, u1, []string{tagA}}, {q2, u2, []string{tagA, tagB}}, {q3, u2, []string{tagA, tagC}}, {q4, u2, []string{tagB}}} {
		exec(`INSERT INTO stackoverflow_questions (stackoverflow_id, owner_stackoverflow_id, title, body_html, body_markdown,
		          link, tag_names, score, up_vote_count, down_vote_count, view_count, favorite_count, answer_count,
		          comment_count, is_answered, stackoverflow_created_at, stackoverflow_last_activity_at, raw_payload)
		      VALUES ($1, $2, 't', 'b', 'b', 'l', $3, 0, 0, 0, 0, 0, 0, 0, true, $4, $4, '{}')`, q.id, q.owner, q.tags, created)
	}
	for _, a := range [][2]int64{{a1, q1}, {a2, q2}} {
		exec(`INSERT INTO stackoverflow_answers (stackoverflow_id, question_stackoverflow_id, owner_stackoverflow_id, body_html,
		          body_markdown, link, score, up_vote_count, down_vote_count, comment_count, is_accepted,
		          stackoverflow_created_at, stackoverflow_last_activity_at, raw_payload)
		      VALUES ($1, $2, $3, 'b', 'b', 'l', 0, 0, 0, 0, true, $4, $4, '{}')`, a[0], a[1], u2, created)
	}
	exec(`INSERT INTO stackoverflow_comments (stackoverflow_id, question_stackoverflow_id, post_type, post_stackoverflow_id,
	          owner_stackoverflow_id, body_html, body_markdown, score, is_edited, stackoverflow_created_at, raw_payload)
	      VALUES ($1, $2, 'answer', $3, $4, 'b', 'b', 0, false, $5, '{}')`, c1, q1, a1, u2, created)
	for _, u := range []int64{u1, u2} {
		exec(`INSERT INTO stackoverflow_users (stackoverflow_id, user_type, raw_payload) VALUES ($1, 'registered', '{}')`, u)
	}

	// The dashboard scoped to tag A counts its three questions and the
	// answers and comment under them.
	d, err := p.Dashboard(ctx, platform.DashboardFilter{Entity: tagA})
	if err != nil {
		t.Fatal(err)
	}
	cards := map[string]any{}
	for _, c := range d.Cards {
		cards[c.Key] = c.Value
	}
	if cards["questions"] != int64(3) || cards["answers"] != int64(2) || cards["comments"] != int64(1) || cards["participants"] != int64(2) {
		t.Errorf("tag A cards = %v", cards)
	}
	if _, err := p.Dashboard(ctx, platform.DashboardFilter{Entity: tagC}); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("uncollected tag: %v, want ErrNotFound", err)
	}

	data, err := p.TagData(ctx, tagA)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]int64{}
	for _, part := range data.Parts {
		got[part.Key] = [2]int64{part.ItemCount, part.SharedCount}
	}
	want := map[string][2]int64{"questions": {3, 1}, "answers": {2, 1}, "comments": {1, 0}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("parts (count, shared) = %v, want %v", got, want)
	}

	// Removing answers removes q1's answer with its comment, keeps q2's.
	if _, err := p.DeleteTagData(ctx, tagA, partAnswers); err != nil {
		t.Fatal(err)
	}
	ids := func(sql string) []int64 {
		t.Helper()
		rows, err := pool.Query(ctx, sql, []int64{q1, q2, q3, q4, u1, u2})
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if a := ids("SELECT stackoverflow_id FROM stackoverflow_answers WHERE question_stackoverflow_id = ANY($1) ORDER BY 1"); !slices.Equal(a, []int64{a2}) {
		t.Errorf("answers after removing answers = %v, want [%d]", a, a2)
	}
	if c := ids("SELECT stackoverflow_id FROM stackoverflow_comments WHERE question_stackoverflow_id = ANY($1)"); len(c) != 0 {
		t.Errorf("comments after removing answers = %v", c)
	}

	// Deleting tag A keeps q2 (also B's) and q4, and deletes u1, who only
	// asked q1.
	if err := p.DeleteTag(ctx, tagA); err != nil {
		t.Fatal(err)
	}
	if q := ids("SELECT stackoverflow_id FROM stackoverflow_questions WHERE stackoverflow_id = ANY($1) ORDER BY 1"); !slices.Equal(q, []int64{q2, q4}) {
		t.Errorf("questions after deleting tag A = %v, want [%d %d]", q, q2, q4)
	}
	if u := ids("SELECT stackoverflow_id FROM stackoverflow_users WHERE stackoverflow_id = ANY($1) ORDER BY 1"); !slices.Equal(u, []int64{u2}) {
		t.Errorf("users after deleting tag A = %v, want [%d]", u, u2)
	}
	if _, err := p.TagData(ctx, tagA); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("deleted tag: %v, want ErrNotFound", err)
	}
}

// soDB is a seeded fixture for the database tests below: rows with IDs
// unlikely to clash with mined data, deleted again on cleanup. Set
// TEST_DATABASE_URL to a migrated database to run them.
type soDB struct {
	t     *testing.T
	ctx   context.Context
	pool  *pgxpool.Pool
	p     *Platform
	base  int64
	tags  []string
	posts []int64
	users []int64
}

func newSODB(t *testing.T) *soDB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	db := &soDB{t: t, ctx: ctx, pool: pool, p: &Platform{deps: platform.Deps{DB: pool}, q: sqlc.New(pool)},
		base: 7_000_000_000 + time.Now().UnixNano()%1_000_000*1000}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = pool.Exec(ctx, "DELETE FROM stackoverflow_comments WHERE question_stackoverflow_id = ANY($1)", db.posts)
		_, _ = pool.Exec(ctx, "DELETE FROM stackoverflow_answers WHERE question_stackoverflow_id = ANY($1)", db.posts)
		_, _ = pool.Exec(ctx, "DELETE FROM stackoverflow_questions WHERE stackoverflow_id = ANY($1)", db.posts)
		_, _ = pool.Exec(ctx, "DELETE FROM stackoverflow_users WHERE stackoverflow_id = ANY($1)", db.users)
		_, _ = pool.Exec(ctx, "DELETE FROM stackoverflow_tags WHERE name = ANY($1)", db.tags)
	})
	return db
}

// id returns the fixture's nth ID.
func (db *soDB) id(n int64) int64 { return db.base + n }

func (db *soDB) exec(sql string, args ...any) {
	db.t.Helper()
	if _, err := db.pool.Exec(db.ctx, sql, args...); err != nil {
		db.t.Fatalf("%s: %v", sql, err)
	}
}

// tag returns a unique tag name for name, stored as collected unless
// uncollected.
func (db *soDB) tag(name string, collected bool) string {
	db.t.Helper()
	tag := fmt.Sprintf("%s-%d", name, db.base)
	db.tags = append(db.tags, tag)
	if collected {
		db.exec(`INSERT INTO stackoverflow_tags (name, question_count, has_synonyms, is_moderator_only, is_required, synonym_names)
		         VALUES ($1, 0, false, false, false, '{}')`, tag)
	}
	return tag
}

func (db *soDB) user(id int64) {
	db.t.Helper()
	db.users = append(db.users, id)
	db.exec(`INSERT INTO stackoverflow_users (stackoverflow_id, user_type, raw_payload) VALUES ($1, 'registered', '{}')`, id)
}

func (db *soDB) question(id, owner int64, created time.Time, tags ...string) {
	db.t.Helper()
	db.posts = append(db.posts, id)
	db.exec(`INSERT INTO stackoverflow_questions (stackoverflow_id, owner_stackoverflow_id, title, body_html, body_markdown,
	             link, tag_names, score, up_vote_count, down_vote_count, view_count, favorite_count, answer_count,
	             comment_count, is_answered, stackoverflow_created_at, stackoverflow_last_activity_at, raw_payload)
	         VALUES ($1, $2, 't', 'b', 'b', 'l', $3, 0, 0, 0, 0, 0, 0, 0, true, $4, $4, '{}')`, id, owner, tags, created)
}

func (db *soDB) answer(id, question, owner int64, created time.Time) {
	db.t.Helper()
	db.exec(`INSERT INTO stackoverflow_answers (stackoverflow_id, question_stackoverflow_id, owner_stackoverflow_id, body_html,
	             body_markdown, link, score, up_vote_count, down_vote_count, comment_count, is_accepted,
	             stackoverflow_created_at, stackoverflow_last_activity_at, raw_payload)
	         VALUES ($1, $2, $3, 'b', 'b', 'l', 0, 0, 0, 0, false, $4, $4, '{}')`, id, question, owner, created)
}

// comment stores a comment under question on post (the question or one of
// its answers), by owner, replying to replyTo (0 for none).
func (db *soDB) comment(id, question, post, owner, replyTo int64, created time.Time) {
	db.t.Helper()
	postType := "question"
	if post != question {
		postType = "answer"
	}
	var reply *int64
	if replyTo != 0 {
		reply = &replyTo
	}
	db.exec(`INSERT INTO stackoverflow_comments (stackoverflow_id, question_stackoverflow_id, post_type, post_stackoverflow_id,
	             owner_stackoverflow_id, reply_to_stackoverflow_id, body_html, body_markdown, score, is_edited,
	             stackoverflow_created_at, raw_payload)
	         VALUES ($1, $2, $3, $4, $5, $6, 'b', 'b', 0, false, $7, '{}')`, id, question, postType, post, owner, reply, created)
}

// ids runs sql, which selects IDs, with the given args.
func (db *soDB) ids(sql string, args ...any) []int64 {
	db.t.Helper()
	rows, err := db.pool.Query(db.ctx, sql, args...)
	if err != nil {
		db.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		db.t.Fatal(err)
	}
	return out
}

func (db *soDB) storedUsers() []int64 {
	db.t.Helper()
	return db.ids("SELECT stackoverflow_id FROM stackoverflow_users WHERE stackoverflow_id = ANY($1) ORDER BY 1", db.users)
}

// waitForLockWait waits until a statement touching table waits for a row
// lock, or fails the test.
func (db *soDB) waitForLockWait(table string) {
	db.t.Helper()
	for range 200 {
		var n int
		err := db.pool.QueryRow(db.ctx, `SELECT count(*) FROM pg_stat_activity
		    WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%' || $1 || '%'`, table).Scan(&n)
		if err != nil {
			db.t.Fatal(err)
		}
		if n > 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	db.t.Fatalf("no statement on %s waited for a lock", table)
}

// TestRemovalKeepsQuestionSharedMeanwhile verifies that removing a tag keeps
// a question that a concurrent collection of another tag makes shared, with
// its answers, comments and users, even when that tag is collected in the
// same transaction (after the removal has started).
func TestRemovalKeepsQuestionSharedMeanwhile(t *testing.T) {
	db := newSODB(t)
	tagX, tagY := db.tag("rs-x", true), db.tag("rs-y", false)
	qid, aid, cid, owner := db.id(1), db.id(2), db.id(3), db.id(4)
	db.posts = append(db.posts, qid)
	db.users = append(db.users, owner)
	snapshot := func(activity int, tags ...string) node[restQuestion] {
		tagsJSON, _ := json.Marshal(tags)
		raw := fmt.Sprintf(`{"question_id":%d,"owner":{"user_id":%d,"user_type":"registered"},"title":"t","body":"b",
			"body_markdown":"b","link":"l","tags":%s,"creation_date":1,"last_activity_date":%d,
			"answers":[{"answer_id":%d,"question_id":%d,"owner":{"user_id":%d,"user_type":"registered"},"body":"a",
			  "body_markdown":"a","link":"l","creation_date":2,"last_activity_date":2}],
			"comments":[{"comment_id":%d,"post_id":%d,"post_type":"question","owner":{"user_id":%d,"user_type":"registered"},
			  "body":"c","body_markdown":"c","creation_date":3}]}`,
			qid, owner, tagsJSON, activity, aid, qid, owner, cid, qid, owner)
		var n node[restQuestion]
		if err := json.Unmarshal([]byte(raw), &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	write := func(tx pgx.Tx, fetchedAt time.Time, n node[restQuestion]) {
		t.Helper()
		b := newBatch(fetchedAt)
		b.addQuestion(n)
		if err := b.write(db.ctx, db.p.q.WithTx(tx)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	// The question was collected for tag X alone.
	err := pgx.BeginFunc(db.ctx, db.pool, func(tx pgx.Tx) error {
		write(tx, time.Now().Add(-time.Hour), snapshot(100, tagX))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// A first collection of tag Y writes the tag and a newer snapshot with
	// both tags, and hasn't committed yet.
	tx, err := db.pool.Begin(db.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := db.p.q.WithTx(tx).UpsertTag(db.ctx, sqlc.UpsertTagParams{Name: tagY, SynonymNames: []string{}}); err != nil {
		t.Fatal(err)
	}
	write(tx, time.Now(), snapshot(200, tagX, tagY))

	// Tag X is deleted meanwhile; it waits for the question's row lock...
	done := make(chan error, 1)
	go func() { done <- db.p.DeleteTag(db.ctx, tagX) }()
	db.waitForLockWait("stackoverflow_questions")
	// ...until the collection commits.
	if err := tx.Commit(db.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("DeleteTag: %v", err)
	}

	if q := db.ids("SELECT stackoverflow_id FROM stackoverflow_questions WHERE stackoverflow_id = $1", qid); len(q) != 1 {
		t.Error("the question tag Y made shared was deleted")
	}
	if a := db.ids("SELECT stackoverflow_id FROM stackoverflow_answers WHERE question_stackoverflow_id = $1", qid); !slices.Equal(a, []int64{aid}) {
		t.Errorf("answers = %v, want [%d]", a, aid)
	}
	if c := db.ids("SELECT stackoverflow_id FROM stackoverflow_comments WHERE question_stackoverflow_id = $1", qid); !slices.Equal(c, []int64{cid}) {
		t.Errorf("comments = %v, want [%d]", c, cid)
	}
	if u := db.storedUsers(); !slices.Equal(u, []int64{owner}) {
		t.Errorf("users = %v, want [%d]", u, owner)
	}
	if _, err := db.p.TagData(db.ctx, tagX); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("tag X after deletion: %v, want ErrNotFound", err)
	}
}

// TestRemovalDeletesOnlyUsersWithoutReferences verifies that removing a few
// posts deletes only the users they referred to that no remaining post
// refers to, through any of the four references, and leaves users the
// removed posts didn't refer to alone.
func TestRemovalDeletesOnlyUsersWithoutReferences(t *testing.T) {
	db := newSODB(t)
	tagA, tagB := db.tag("ru-a", true), db.tag("ru-b", true)
	at := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	q1, q2, q3 := db.id(1), db.id(2), db.id(3)
	a1, a2 := db.id(11), db.id(12)
	c1, c2, c3 := db.id(21), db.id(22), db.id(23)
	u := func(n int64) int64 { return db.id(100 + n) }
	for n := int64(1); n <= 8; n++ {
		db.user(u(n))
	}
	// Tag A: q1 by u1, answered (a1) by u2. On a1, u3 replies to u4 (c1);
	// on q1, u5 comments (c2).
	db.question(q1, u(1), at, tagA)
	db.answer(a1, q1, u(2), at)
	db.comment(c1, q1, a1, u(3), u(4), at)
	db.comment(c2, q1, q1, u(5), 0, at)
	// Tag B refers to u2 as a reply target (c3, by u7), to u3 as an answer
	// owner (a2) and to u5 as a question owner (q3). u8 has no posts.
	db.question(q2, u(6), at, tagB)
	db.answer(a2, q2, u(3), at)
	db.comment(c3, q2, q2, u(7), u(2), at)
	db.question(q3, u(5), at, tagB)

	all := []int64{u(1), u(2), u(3), u(4), u(5), u(6), u(7), u(8)}
	// Removing A's comments loses u4's last reference; u3 and u5 keep
	// theirs in tag B.
	if _, err := db.p.DeleteTagData(db.ctx, tagA, partComments); err != nil {
		t.Fatal(err)
	}
	want := slices.DeleteFunc(slices.Clone(all), func(id int64) bool { return id == u(4) })
	if got := db.storedUsers(); !slices.Equal(got, want) {
		t.Errorf("users after removing tag A's comments = %v, want %v", got, want)
	}
	// Deleting tag A loses u1's; u2 is still replied to in tag B. u8, never
	// referred to by a removed post, stays.
	if err := db.p.DeleteTag(db.ctx, tagA); err != nil {
		t.Fatal(err)
	}
	want = slices.DeleteFunc(want, func(id int64) bool { return id == u(1) })
	if got := db.storedUsers(); !slices.Equal(got, want) {
		t.Errorf("users after deleting tag A = %v, want %v", got, want)
	}
}

// TestProfileDoesNotRecreateRemovedUser verifies that a profile fetch
// queued before a removal doesn't bring back the user the removal deleted,
// and still stores the profiles of users that remain.
func TestProfileDoesNotRecreateRemovedUser(t *testing.T) {
	db := newSODB(t)
	tagA, tagB := db.tag("rp-a", true), db.tag("rp-b", true)
	at := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	gone, kept := db.id(101), db.id(102)
	db.user(gone)
	db.user(kept)
	db.question(db.id(1), gone, at, tagA)
	db.question(db.id(2), kept, at, tagA, tagB)

	// The profile fetch is queued (both users had no profile)...
	args := FetchUsersArgs{UserIDs: []int64{gone, kept}}
	// ...then tag A is deleted, with gone's only post.
	if err := db.p.DeleteTag(db.ctx, tagA); err != nil {
		t.Fatal(err)
	}
	if got := db.storedUsers(); !slices.Equal(got, []int64{kept}) {
		t.Fatalf("users after deleting tag A = %v, want [%d]", got, kept)
	}

	// The fetch runs: Stack Overflow returns both profiles, in reverse ID order.
	client, _ := testClient(t, 1, func(w http.ResponseWriter, r *http.Request) {
		profile := func(id int64) string {
			return fmt.Sprintf(`{"user_id":%d,"user_type":"registered","display_name":"u%d","creation_date":1222430705}`, id, id)
		}
		_, _ = fmt.Fprintf(w, `{"items":[%s,%s],"has_more":false,"quota_max":10000,"quota_remaining":9000}`,
			profile(kept), profile(gone))
	})
	db.p.client = client
	w := &fetchUsersWorker{p: db.p}
	if err := w.Work(db.ctx, &river.Job[FetchUsersArgs]{JobRow: &rivertype.JobRow{}, Args: args}); err != nil {
		t.Fatalf("fetch_users: %v", err)
	}
	if got := db.storedUsers(); !slices.Equal(got, []int64{kept}) {
		t.Errorf("users after the profile fetch = %v, want [%d]: the removed user was recreated", got, kept)
	}
	var name *string
	var created *time.Time
	if err := db.pool.QueryRow(db.ctx, "SELECT display_name, stackoverflow_created_at FROM stackoverflow_users WHERE stackoverflow_id = $1",
		kept).Scan(&name, &created); err != nil {
		t.Fatal(err)
	}
	if name == nil || *name != fmt.Sprintf("u%d", kept) || created == nil {
		t.Errorf("remaining user's profile = %v, %v; want it stored", name, created)
	}
}

// ---- dashboard.go ----

func TestParseEntity(t *testing.T) {
	if tag, err := parseEntity("c++"); err != nil || *tag != "c++" {
		t.Errorf("parseEntity(c++) = %v, %v", tag, err)
	}
	if tag, err := parseEntity(""); err != nil || tag != nil {
		t.Errorf("empty entity = %v, %v", tag, err)
	}
	for _, bad := range []string{"Go", "go lang", strings.Repeat("a", 36)} {
		if _, err := parseEntity(bad); !errors.Is(err, apperr.ErrInvalid) {
			t.Errorf("parseEntity(%q) = %v, want ErrInvalid", bad, err)
		}
	}
}

// TestActivityWindowStartsMidInterval verifies that with since in the middle
// of an interval, the activity graph leaves out posts before since in its
// first bucket, while the cumulative totals start with them.
func TestActivityWindowStartsMidInterval(t *testing.T) {
	db := newSODB(t)
	tag := db.tag("rw", true)
	day := func(month time.Month, d int) time.Time { return time.Date(2024, month, d, 12, 0, 0, 0, time.UTC) }
	owner := db.id(100)
	db.user(owner)
	// February, then early March (before since), then after since.
	db.question(db.id(1), owner, day(2, 10), tag)
	db.question(db.id(2), owner, day(3, 2), tag)
	db.question(db.id(3), owner, day(3, 20), tag)
	db.answer(db.id(11), db.id(2), owner, day(3, 3))
	db.answer(db.id(12), db.id(3), owner, day(3, 21))
	db.comment(db.id(21), db.id(2), db.id(2), owner, 0, day(3, 4))
	db.comment(db.id(22), db.id(3), db.id(3), owner, 0, day(4, 5))

	for _, interval := range []platform.Interval{platform.Week, platform.Month} {
		since, until := day(3, 15), day(4, 30)
		g, err := db.p.DashboardGraphs(db.ctx, platform.GraphFilter{
			DashboardFilter: platform.DashboardFilter{Entity: tag, Since: &since, Until: &until}, Interval: interval,
		})
		if err != nil {
			t.Fatal(err)
		}
		series := map[string][]float64{}
		for _, graph := range g.Graphs {
			for _, s := range graph.Series {
				series[graph.Key+"."+s.Key] = s.Values
			}
		}
		// Activity counts only what is in the window: q3, a12 and c22.
		for _, key := range []string{"questions", "answers", "comments"} {
			var n float64
			for _, v := range series["activity."+key] {
				n += v
			}
			if n != 1 {
				t.Errorf("%s: activity %s = %v, want 1", interval, key, series["activity."+key])
			}
		}
		// The totals start with everything before since (q1, q2; a11) and
		// add the activity.
		for key, before := range map[string]float64{"questions": 2, "answers": 1} {
			total, activity := series["growth."+key], series["activity."+key]
			if len(total) == 0 || total[0]-activity[0] != before || total[len(total)-1] != before+1 {
				t.Errorf("%s: total %s = %v with activity %v, want it to start from %v", interval, key, total, activity, before)
			}
		}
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

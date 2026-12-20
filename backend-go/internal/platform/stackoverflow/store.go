package stackoverflow

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"raise/internal/platform/stackoverflow/sqlc"
)

// API response types: the subset of each object that is modelled in
// columns. The object's full JSON is kept in raw_payload.

// node decodes a T and keeps the raw JSON it was decoded from.
type node[T any] struct {
	V   T
	Raw json.RawMessage
}

func (n *node[T]) UnmarshalJSON(b []byte) error {
	n.Raw = append(json.RawMessage(nil), b...)
	return json.Unmarshal(b, &n.V)
}

// epoch is a Stack Exchange date: Unix seconds; zero when absent.
type epoch int64

func (e epoch) time() time.Time { return time.Unix(int64(e), 0).UTC() }

func (e epoch) ptr() *time.Time {
	if e == 0 {
		return nil
	}
	return new(e.time())
}

// shallowUser is the user card embedded in posts. Users that no longer
// exist have no user_id.
type shallowUser struct {
	UserID      *int64  `json:"user_id"`
	AccountID   *int64  `json:"account_id"`
	DisplayName *string `json:"display_name"`
	UserType    string  `json:"user_type"`
	Reputation  *int32  `json:"reputation"`
	AcceptRate  *int32  `json:"accept_rate"`
	Link        *string `json:"link"`
}

type restComment struct {
	CommentID      int64              `json:"comment_id"`
	PostID         int64              `json:"post_id"`
	PostType       string             `json:"post_type"`
	Owner          *node[shallowUser] `json:"owner"`
	ReplyToUser    *node[shallowUser] `json:"reply_to_user"`
	Body           string             `json:"body"`
	BodyMarkdown   string             `json:"body_markdown"`
	Score          int32              `json:"score"`
	Edited         bool               `json:"edited"`
	ContentLicense *string            `json:"content_license"`
	CreationDate   epoch              `json:"creation_date"`
}

type restAnswer struct {
	AnswerID         int64               `json:"answer_id"`
	QuestionID       int64               `json:"question_id"`
	Owner            *node[shallowUser]  `json:"owner"`
	Body             string              `json:"body"`
	BodyMarkdown     string              `json:"body_markdown"`
	Link             string              `json:"link"`
	Score            int32               `json:"score"`
	UpVoteCount      int32               `json:"up_vote_count"`
	DownVoteCount    int32               `json:"down_vote_count"`
	CommentCount     int32               `json:"comment_count"`
	IsAccepted       bool                `json:"is_accepted"`
	ContentLicense   *string             `json:"content_license"`
	CreationDate     epoch               `json:"creation_date"`
	LastActivityDate epoch               `json:"last_activity_date"`
	LastEditDate     epoch               `json:"last_edit_date"`
	Comments         []node[restComment] `json:"comments"`
}

type restQuestion struct {
	QuestionID       int64               `json:"question_id"`
	Owner            *node[shallowUser]  `json:"owner"`
	Title            string              `json:"title"`
	Body             string              `json:"body"`
	BodyMarkdown     string              `json:"body_markdown"`
	Link             string              `json:"link"`
	Tags             []string            `json:"tags"`
	Score            int32               `json:"score"`
	UpVoteCount      int32               `json:"up_vote_count"`
	DownVoteCount    int32               `json:"down_vote_count"`
	ViewCount        int32               `json:"view_count"`
	FavoriteCount    int32               `json:"favorite_count"`
	AnswerCount      int32               `json:"answer_count"`
	CommentCount     int32               `json:"comment_count"`
	IsAnswered       bool                `json:"is_answered"`
	AcceptedAnswerID *int64              `json:"accepted_answer_id"`
	ClosedReason     *string             `json:"closed_reason"`
	ContentLicense   *string             `json:"content_license"`
	CreationDate     epoch               `json:"creation_date"`
	LastActivityDate epoch               `json:"last_activity_date"`
	LastEditDate     epoch               `json:"last_edit_date"`
	ClosedDate       epoch               `json:"closed_date"`
	Answers          []node[restAnswer]  `json:"answers"`
	Comments         []node[restComment] `json:"comments"`
}

type restUser struct {
	UserID           int64   `json:"user_id"`
	AccountID        *int64  `json:"account_id"`
	DisplayName      *string `json:"display_name"`
	UserType         string  `json:"user_type"`
	Location         *string `json:"location"`
	WebsiteURL       *string `json:"website_url"`
	Link             *string `json:"link"`
	AboutMe          *string `json:"about_me"`
	Reputation       *int32  `json:"reputation"`
	AcceptRate       *int32  `json:"accept_rate"`
	QuestionCount    *int32  `json:"question_count"`
	AnswerCount      *int32  `json:"answer_count"`
	ViewCount        *int32  `json:"view_count"`
	UpVoteCount      *int32  `json:"up_vote_count"`
	DownVoteCount    *int32  `json:"down_vote_count"`
	IsEmployee       *bool   `json:"is_employee"`
	CreationDate     epoch   `json:"creation_date"`
	LastAccessDate   epoch   `json:"last_access_date"`
	LastModifiedDate epoch   `json:"last_modified_date"`
	BadgeCounts      *struct {
		Gold   int32 `json:"gold"`
		Silver int32 `json:"silver"`
		Bronze int32 `json:"bronze"`
	} `json:"badge_counts"`
}

type restTag struct {
	Name             string   `json:"name"`
	Count            int32    `json:"count"`
	HasSynonyms      bool     `json:"has_synonyms"`
	IsModeratorOnly  bool     `json:"is_moderator_only"`
	IsRequired       bool     `json:"is_required"`
	Synonyms         []string `json:"synonyms"`
	LastActivityDate epoch    `json:"last_activity_date"`
}

func tagRow(t restTag) sqlc.UpsertTagParams {
	return sqlc.UpsertTagParams{
		Name: t.Name, QuestionCount: t.Count, HasSynonyms: t.HasSynonyms, IsModeratorOnly: t.IsModeratorOnly,
		IsRequired: t.IsRequired, SynonymNames: nonNil(t.Synonyms), StackoverflowLastActivityAt: t.LastActivityDate.ptr(),
	}
}

func userRow(u node[restUser]) sqlc.UpdateUserProfileParams {
	v := u.V
	row := sqlc.UpdateUserProfileParams{
		StackoverflowID: v.UserID, NetworkAccountID: v.AccountID, DisplayName: v.DisplayName, UserType: v.UserType,
		Location: emptyToNil(v.Location), WebsiteURL: emptyToNil(v.WebsiteURL), ProfileURL: v.Link,
		AboutMe: emptyToNil(v.AboutMe), Reputation: v.Reputation, AcceptRate: v.AcceptRate,
		QuestionCount: v.QuestionCount, AnswerCount: v.AnswerCount, ViewCount: v.ViewCount,
		UpVoteCount: v.UpVoteCount, DownVoteCount: v.DownVoteCount, IsEmployee: v.IsEmployee,
		StackoverflowCreatedAt: v.CreationDate.ptr(), StackoverflowLastAccessedAt: v.LastAccessDate.ptr(),
		StackoverflowLastModifiedAt: v.LastModifiedDate.ptr(), RawPayload: u.Raw,
	}
	if b := v.BadgeCounts; b != nil {
		row.GoldBadgeCount, row.SilverBadgeCount, row.BronzeBadgeCount = &b.Gold, &b.Silver, &b.Bronze
	}
	return row
}

// writeProfiles stores full profiles over the users' cards, in ID order
// like the cards. A user deleted since the profile was requested, with the
// last post that referred to it, isn't recreated.
func writeProfiles(ctx context.Context, q *sqlc.Queries, users []node[restUser]) error {
	rows := make([]sqlc.UpdateUserProfileParams, len(users))
	for i, u := range users {
		rows[i] = userRow(u)
	}
	slices.SortFunc(rows, func(x, y sqlc.UpdateUserProfileParams) int {
		return cmp.Compare(x.StackoverflowID, y.StackoverflowID)
	})
	return execBatch(ctx, q.UpdateUserProfile, rows)
}

// batch accumulates the rows of one page of questions, and writes them in
// one transaction.
type batch struct {
	// fetchedAt is when the page was requested: the snapshot's
	// last_mined_at, which orders snapshots of equal activity. PostgreSQL
	// keeps microseconds, so it is truncated to compare equal once stored.
	fetchedAt time.Time
	cards     map[int64]sqlc.UpsertUserCardParams
	questions []questionRows
	err       error
}

// questionRows is one question snapshot: the question and everything under
// it, which is written only if the question is.
type questionRows struct {
	question sqlc.UpsertQuestionParams
	answers  []sqlc.UpsertAnswerParams
	comments []sqlc.UpsertCommentParams
}

func newBatch(fetchedAt time.Time) *batch {
	return &batch{fetchedAt: fetchedAt.UTC().Truncate(time.Microsecond), cards: map[int64]sqlc.UpsertUserCardParams{}}
}

func (b *batch) fail(err error) {
	if err != nil && b.err == nil {
		b.err = err
	}
}

// user records an embedded user card and returns its user ID. Cards are
// written from every snapshot: they describe the user, not the post.
func (b *batch) user(u *node[shallowUser]) *int64 {
	if u == nil || u.V.UserID == nil {
		return nil
	}
	v := u.V
	b.cards[*v.UserID] = sqlc.UpsertUserCardParams{
		StackoverflowID: *v.UserID, NetworkAccountID: v.AccountID, DisplayName: v.DisplayName,
		UserType: v.UserType, ProfileURL: v.Link, Reputation: v.Reputation, AcceptRate: v.AcceptRate,
		RawPayload: u.Raw,
	}
	return v.UserID
}

// userIDs lists the users the batch refers to.
func (b *batch) userIDs() []int64 {
	ids := make([]int64, 0, len(b.cards))
	for id := range b.cards {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// addQuestion maps a question with its answers and comments.
func (b *batch) addQuestion(q node[restQuestion]) {
	v := q.V
	raw, err := withoutKeys(q.Raw, "answers", "comments")
	b.fail(err)
	rows := questionRows{question: sqlc.UpsertQuestionParams{
		StackoverflowID: v.QuestionID, OwnerStackoverflowID: b.user(v.Owner), Title: v.Title, BodyHTML: v.Body,
		BodyMarkdown: v.BodyMarkdown, Link: v.Link, TagNames: nonNil(v.Tags), Score: v.Score,
		UpVoteCount: v.UpVoteCount, DownVoteCount: v.DownVoteCount, ViewCount: v.ViewCount,
		FavoriteCount: v.FavoriteCount, AnswerCount: v.AnswerCount, CommentCount: v.CommentCount,
		IsAnswered: v.IsAnswered, AcceptedAnswerStackoverflowID: v.AcceptedAnswerID, ClosedReason: v.ClosedReason,
		ContentLicense: v.ContentLicense, StackoverflowCreatedAt: v.CreationDate.time(),
		StackoverflowLastActivityAt: v.LastActivityDate.time(), StackoverflowLastEditedAt: v.LastEditDate.ptr(),
		StackoverflowClosedAt: v.ClosedDate.ptr(), RawPayload: raw, LastMinedAt: b.fetchedAt,
	}}
	rows.comments = b.comments(v.QuestionID, v.Comments, rows.comments)
	for _, a := range v.Answers {
		av := a.V
		raw, err := withoutKeys(a.Raw, "comments")
		b.fail(err)
		rows.answers = append(rows.answers, sqlc.UpsertAnswerParams{
			StackoverflowID: av.AnswerID, QuestionStackoverflowID: v.QuestionID, OwnerStackoverflowID: b.user(av.Owner),
			BodyHTML: av.Body, BodyMarkdown: av.BodyMarkdown, Link: av.Link, Score: av.Score,
			UpVoteCount: av.UpVoteCount, DownVoteCount: av.DownVoteCount, CommentCount: av.CommentCount,
			IsAccepted: av.IsAccepted, ContentLicense: av.ContentLicense, StackoverflowCreatedAt: av.CreationDate.time(),
			StackoverflowLastActivityAt: av.LastActivityDate.time(), StackoverflowLastEditedAt: av.LastEditDate.ptr(),
			RawPayload: raw, LastMinedAt: b.fetchedAt,
		})
		rows.comments = b.comments(v.QuestionID, av.Comments, rows.comments)
	}
	b.questions = append(b.questions, rows)
}

// comments maps the comments of a post under question, appended to rows.
func (b *batch) comments(question int64, comments []node[restComment], rows []sqlc.UpsertCommentParams) []sqlc.UpsertCommentParams {
	for _, c := range comments {
		v := c.V
		rows = append(rows, sqlc.UpsertCommentParams{
			StackoverflowID: v.CommentID, QuestionStackoverflowID: question, PostType: v.PostType,
			PostStackoverflowID: v.PostID, OwnerStackoverflowID: b.user(v.Owner),
			ReplyToStackoverflowID: b.user(v.ReplyToUser), BodyHTML: v.Body, BodyMarkdown: v.BodyMarkdown,
			Score: v.Score, IsEdited: v.Edited, ContentLicense: v.ContentLicense,
			StackoverflowCreatedAt: v.CreationDate.time(), RawPayload: c.Raw, LastMinedAt: b.fetchedAt,
		})
	}
	return rows
}

// write stores the batch: user cards, then the questions, then, for the
// question snapshots that were stored (not older than the stored ones),
// their answers and comments, deleting those they no longer list. A stored
// question's row stays locked until commit, so a concurrent newer snapshot
// waits rather than interleaving. Rows are written in ID order, so
// concurrent batches lock shared rows in the same order.
func (b *batch) write(ctx context.Context, q *sqlc.Queries) error {
	if b.err != nil {
		return b.err
	}
	cards := make([]sqlc.UpsertUserCardParams, 0, len(b.cards))
	for _, id := range b.userIDs() {
		cards = append(cards, b.cards[id])
	}
	if err := execBatch(ctx, q.UpsertUserCard, cards); err != nil {
		return err
	}
	slices.SortFunc(b.questions, func(x, y questionRows) int {
		return cmp.Compare(x.question.StackoverflowID, y.question.StackoverflowID)
	})
	questions := make([]sqlc.UpsertQuestionParams, len(b.questions))
	for i, r := range b.questions {
		questions[i] = r.question
	}
	stored, err := upsertQuestions(ctx, q, questions)
	if err != nil {
		return err
	}
	var (
		answers       []sqlc.UpsertAnswerParams
		comments      []sqlc.UpsertCommentParams
		staleAnswers  []sqlc.DeleteStaleAnswersParams
		staleComments []sqlc.DeleteStaleCommentsParams
	)
	for i, r := range b.questions {
		if !stored[i] {
			continue
		}
		id := r.question.StackoverflowID
		answerIDs, commentIDs := []int64{}, []int64{}
		for _, a := range r.answers {
			answerIDs = append(answerIDs, a.StackoverflowID)
		}
		for _, c := range r.comments {
			commentIDs = append(commentIDs, c.StackoverflowID)
		}
		answers = append(answers, r.answers...)
		comments = append(comments, r.comments...)
		staleAnswers = append(staleAnswers, sqlc.DeleteStaleAnswersParams{QuestionID: id, KeepIDs: answerIDs})
		staleComments = append(staleComments, sqlc.DeleteStaleCommentsParams{QuestionID: id, KeepIDs: commentIDs})
	}
	slices.SortFunc(answers, func(x, y sqlc.UpsertAnswerParams) int { return cmp.Compare(x.StackoverflowID, y.StackoverflowID) })
	slices.SortFunc(comments, func(x, y sqlc.UpsertCommentParams) int { return cmp.Compare(x.StackoverflowID, y.StackoverflowID) })
	for _, run := range []func() error{
		func() error { return execBatch(ctx, q.UpsertAnswer, answers) },
		func() error { return execBatch(ctx, q.UpsertComment, comments) },
		func() error { return execBatch(ctx, q.DeleteStaleAnswers, staleAnswers) },
		func() error { return execBatch(ctx, q.DeleteStaleComments, staleComments) },
	} {
		if err := run(); err != nil {
			return err
		}
	}
	return nil
}

// upsertQuestions upserts questions and reports, per question, whether its
// snapshot was stored: UpsertQuestion returns no row for an older one.
func upsertQuestions(ctx context.Context, q *sqlc.Queries, questions []sqlc.UpsertQuestionParams) ([]bool, error) {
	stored := make([]bool, len(questions))
	if len(questions) == 0 {
		return stored, nil
	}
	res := q.UpsertQuestion(ctx, questions)
	var first error
	res.QueryRow(func(i int, _ int64, err error) {
		switch {
		case err == nil:
			stored[i] = true
		case errors.Is(err, pgx.ErrNoRows):
		case first == nil:
			first = err
		}
	})
	if err := res.Close(); err != nil && first == nil {
		first = err
	}
	return stored, first
}

type batchResults interface {
	Exec(func(int, error))
	Close() error
}

// execBatch sends one sqlc :batchexec query for all params and returns the
// first error.
func execBatch[P any, R batchResults](ctx context.Context, send func(context.Context, []P) R, params []P) error {
	if len(params) == 0 {
		return nil
	}
	res := send(ctx, params)
	var first error
	res.Exec(func(_ int, err error) {
		if err != nil && first == nil {
			first = err
		}
	})
	if err := res.Close(); err != nil && first == nil {
		first = err
	}
	return first
}

// withoutKeys returns raw, a JSON object, without keys: nested lists that
// are stored in their own tables.
func withoutKeys(raw json.RawMessage, keys ...string) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decode payload: %w", err)
	}
	for _, k := range keys {
		delete(m, k)
	}
	return json.Marshal(m)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func emptyToNil(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

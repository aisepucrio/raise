package stackoverflow

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"raise/internal/access"
	"raise/internal/apperr"
	"raise/internal/httpapi"
	"raise/internal/jobkit"
	"raise/internal/platform"
	"raise/internal/platform/stackoverflow/sqlc"
)

// Removing data: admins remove a whole tag, or one part of what was mined
// for it, as Jira does for projects (architecture.md §4.5).

// Data part keys of a tag.
const (
	partQuestions = "questions"
	partAnswers   = "answers"
	partComments  = "comments"
)

// StackOverflowTag identifies a collected tag.
type StackOverflowTag struct {
	Name          string    `json:"name"`
	QuestionCount int32     `json:"question_count" doc:"Questions Stack Overflow had with the tag when it was last mined"`
	FirstMinedAt  time.Time `json:"first_mined_at"`
	LastMinedAt   time.Time `json:"last_mined_at"`
}

// StackOverflowTagData is what was mined for a tag, part by part.
type StackOverflowTagData struct {
	Tag   StackOverflowTag    `json:"tag"`
	Parts []platform.DataPart `json:"parts"`
}

type tagPath struct {
	Tag string `path:"tag" example:"go"`
}

const busyDoc = "Refused with 409 while Stack Overflow jobs of the tag are queued or running."

func (p *Platform) RegisterRoutes(api huma.API) {
	tags := []string{"stackoverflow"}

	huma.Register(api, huma.Operation{
		OperationID: "get-stackoverflow-tag-data", Method: http.MethodGet,
		Path:    "/api/stackoverflow/tags/{tag}/data",
		Summary: "Summarise what was mined for a Stack Overflow tag, part by part", Tags: tags,
	}, func(ctx context.Context, in *tagPath) (*struct{ Body StackOverflowTagData }, error) {
		d, err := p.TagData(ctx, in.Tag)
		if err != nil {
			return nil, httpapi.Error(err)
		}
		return &struct{ Body StackOverflowTagData }{d}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-stackoverflow-tag-data", Method: http.MethodDelete,
		Path:    "/api/stackoverflow/tags/{tag}/data/{key}",
		Summary: "Remove one part of what was mined for a Stack Overflow tag",
		Description: "Returns what remains. Questions that also have another collected tag (shared_count) are kept for it, " +
			"with everything under them. Users no remaining post refers to are deleted. " + busyDoc,
		Tags: tags, Metadata: access.Require(access.Admin),
	}, func(ctx context.Context, in *struct {
		Tag string `path:"tag" example:"go"`
		Key string `path:"key" example:"comments"`
	}) (*struct{ Body StackOverflowTagData }, error) {
		d, err := p.DeleteTagData(ctx, in.Tag, in.Key)
		if err != nil {
			return nil, httpapi.Error(err)
		}
		return &struct{ Body StackOverflowTagData }{d}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-stackoverflow-tag", Method: http.MethodDelete,
		Path:    "/api/stackoverflow/tags/{tag}",
		Summary: "Delete a Stack Overflow tag and everything mined for it",
		Description: "Questions that also have another collected tag are kept for it. Users no remaining post refers to are deleted. " +
			busyDoc,
		Tags: tags, Metadata: access.Require(access.Admin), DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *tagPath) (*struct{}, error) {
		return nil, httpapi.Error(p.DeleteTag(ctx, in.Tag))
	})
}

func getTag(ctx context.Context, q *sqlc.Queries, name string) (StackOverflowTag, error) {
	r, err := q.GetTag(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return StackOverflowTag{}, fmt.Errorf("%w: Stack Overflow tag %q", apperr.ErrNotFound, name)
	}
	if err != nil {
		return StackOverflowTag{}, err
	}
	return StackOverflowTag(r), nil
}

// TagData describes what was mined for the tag, one part per kind of data
// that can be removed on its own, empty ones included. Users are left out:
// they belong to their posts, and go with the last of them.
func (p *Platform) TagData(ctx context.Context, name string) (StackOverflowTagData, error) {
	tag, err := getTag(ctx, p.q, name)
	if err != nil {
		return StackOverflowTagData{}, err
	}
	c, err := p.q.TagDataCounts(ctx, name)
	if err != nil {
		return StackOverflowTagData{}, err
	}
	part := func(key, label, doc string, count, shared int64, minedAt any) platform.DataPart {
		return platform.DataPart{
			Platform: ID, Key: key, Label: label, Description: doc,
			ItemCount: count, SharedCount: shared, LastMinedAt: platform.NullTime(minedAt),
		}
	}
	return StackOverflowTagData{Tag: tag, Parts: []platform.DataPart{
		part(partQuestions, "Questions",
			"The questions with the tag. Removing them also removes their answers and comments.",
			c.QuestionCount, c.QuestionSharedCount, c.QuestionLastMinedAt),
		part(partAnswers, "Answers", "The questions' answers, with the comments on them.",
			c.AnswerCount, c.AnswerSharedCount, c.AnswerLastMinedAt),
		part(partComments, "Comments", "Comments on the questions and on their answers.",
			c.CommentCount, c.CommentSharedCount, c.CommentLastMinedAt),
	}}, nil
}

// DeleteTagData removes one part of what was mined for the tag, then
// returns what remains.
func (p *Platform) DeleteTagData(ctx context.Context, name, key string) (StackOverflowTagData, error) {
	if !isPart(key) {
		return StackOverflowTagData{}, fmt.Errorf("%w: Stack Overflow tags have no data part %q", apperr.ErrNotFound, key)
	}
	if _, err := getTag(ctx, p.q, name); err != nil {
		return StackOverflowTagData{}, err
	}
	err := p.deleteOnIdleTag(ctx, name, func(q *sqlc.Queries) error {
		return deletePart(ctx, q, name, key)
	})
	if err != nil {
		return StackOverflowTagData{}, err
	}
	return p.TagData(ctx, name)
}

// DeleteTag removes the tag's questions with everything under them, then
// the tag.
func (p *Platform) DeleteTag(ctx context.Context, name string) error {
	if _, err := getTag(ctx, p.q, name); err != nil {
		return err
	}
	return p.deleteOnIdleTag(ctx, name, func(q *sqlc.Queries) error {
		if err := deletePart(ctx, q, name, partQuestions); err != nil {
			return err
		}
		return q.DeleteTag(ctx, name)
	})
}

func isPart(key string) bool {
	return key == partQuestions || key == partAnswers || key == partComments
}

// deletePart removes one part of the tag's unshared questions, then the
// users that lost their last reference with it. Questions go first and the
// rows under them by question ID: a collection writes those only after
// locking their question, which the deletion holds.
//
// Collections of other tags run meanwhile. Locking the questions, then
// rechecking them in a new statement, keeps any question such a collection
// has made shared, even with a tag collected after the deletion started.
// Users are likewise locked, then checked for remaining references in a new
// statement, so a post committed while the deletion waited keeps its users.
func deletePart(ctx context.Context, q *sqlc.Queries, tag, key string) error {
	if !isPart(key) {
		return fmt.Errorf("%w: Stack Overflow tags have no data part %q", apperr.ErrNotFound, key)
	}
	locked, err := q.LockUnsharedTagQuestions(ctx, tag)
	if err != nil || len(locked) == 0 {
		return err
	}
	ids, err := q.UnsharedQuestionIDs(ctx, sqlc.UnsharedQuestionIDsParams{QuestionIds: locked, Tag: tag})
	if err != nil || len(ids) == 0 {
		return err
	}
	var deletes []func(context.Context, []int64) ([]*int64, error)
	switch key {
	case partQuestions:
		deletes = append(deletes, q.DeleteQuestions, q.DeleteQuestionAnswers, q.DeleteQuestionComments)
	case partAnswers:
		deletes = append(deletes, q.DeleteQuestionAnswers)
	case partComments:
		deletes = append(deletes, q.DeleteQuestionComments)
	}
	var users []int64
	for _, del := range deletes {
		refs, err := del(ctx, ids)
		if err != nil {
			return err
		}
		for _, id := range refs {
			if id != nil {
				users = append(users, *id)
			}
		}
	}
	slices.Sort(users)
	users = slices.Compact(users)
	if len(users) == 0 {
		return nil
	}
	if err := q.LockUsers(ctx, users); err != nil {
		return err
	}
	return q.DeleteUnreferencedUsers(ctx, users)
}

// Advisory lock scopes. A collection takes each tag's lock shared before it
// enqueues; a deletion takes deleteLockScope, then the tag's lock,
// exclusively. Whether a question is shared depends on which other tags
// exist, so deletions of different tags are serialised too: otherwise two
// tags deleted at once could each keep a question for the other.
const (
	tagLockScope    = "stackoverflow_tag"
	deleteLockScope = "stackoverflow_delete"
)

// deleteAttempts bounds the retries of a deletion that lost a deadlock
// (SQLSTATE 40P01): it
// locks questions, then users, while collections lock users, then
// questions, so the two can deadlock when they share rows. PostgreSQL
// aborts one of them; a collection's job is retried by River.
const deleteAttempts = 3

// deleteOnIdleTag runs del in a transaction that holds the tag's lock
// exclusively, and refuses while jobs of the tag are queued or running
// (plan_tag and list_questions carry the tag; fetch_users only updates
// users that exist). Holding the lock, no collection can enqueue jobs for
// the tag between the check and the deletion. A deadlock reruns the whole
// transaction.
func (p *Platform) deleteOnIdleTag(ctx context.Context, tag string, del func(*sqlc.Queries) error) error {
	for attempt := 1; ; attempt++ {
		err := p.deleteOnIdleTagOnce(ctx, tag, del)
		var pgErr *pgconn.PgError
		if attempt == deleteAttempts || !errors.As(err, &pgErr) || pgErr.Code != "40P01" {
			return err
		}
	}
}

func (p *Platform) deleteOnIdleTagOnce(ctx context.Context, tag string, del func(*sqlc.Queries) error) error {
	return pgx.BeginFunc(ctx, p.deps.DB, func(tx pgx.Tx) error {
		if err := jobkit.LockScope(ctx, tx, deleteLockScope, "", true); err != nil {
			return err
		}
		if err := jobkit.LockScope(ctx, tx, tagLockScope, tag, true); err != nil {
			return err
		}
		n, err := jobkit.UnfinishedJobs(ctx, tx, map[string]any{"tag": tag})
		if err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: Stack Overflow tag %q has %d jobs queued or running; wait for its collections to finish or cancel them",
				apperr.ErrConflict, tag, n)
		}
		return del(p.q.WithTx(tx))
	})
}

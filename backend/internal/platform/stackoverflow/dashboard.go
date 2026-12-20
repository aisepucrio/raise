package stackoverflow

import (
	"context"
	"fmt"

	"raise/internal/apperr"
	"raise/internal/platform"
	"raise/internal/platform/stackoverflow/sqlc"
)

var _ platform.Dashboarder = (*Platform)(nil)

// The Stack Overflow dashboard's entities are the collected tags, identified
// by name. A tag's questions are those whose tag_names contain it; answers
// and comments are their question's. The window applies to each post's own
// stackoverflow_created_at, and the date range to the questions'.

func (p *Platform) Dashboard(ctx context.Context, f platform.DashboardFilter) (platform.Dashboard, error) {
	tag, entity, entities, err := p.dashboardScope(ctx, f)
	if err != nil {
		return platform.Dashboard{}, err
	}
	c, err := p.q.DashboardCounts(ctx, sqlc.DashboardCountsParams{Tag: tag, Since: f.Since, Until: f.Until})
	if err != nil {
		return platform.Dashboard{}, err
	}
	lastMined, err := p.q.DashboardLastMinedAt(ctx, tag)
	if err != nil {
		return platform.Dashboard{}, err
	}
	var cards []platform.DashboardCard
	if tag == nil {
		cards = append(cards, platform.IntCard("tags", "Tags", int64(len(entities))).Snapshot())
	}
	cards = append(cards,
		platform.IntCard("questions", "Questions", c.QuestionCount),
		platform.IntCard("answered_questions", "Answered questions", c.AnsweredQuestionCount),
		platform.IntCard("answers", "Answers", c.AnswerCount),
		platform.IntCard("accepted_answers", "Accepted answers", c.AcceptedAnswerCount),
		platform.IntCard("comments", "Comments", c.CommentCount),
		platform.IntCard("participants", "Participants", c.ParticipantCount),
	)
	return platform.Dashboard{
		Entity: entity, Entities: entities, Cards: cards, LastMinedAt: platform.NullTime(lastMined),
	}, nil
}

func (p *Platform) DashboardGraphs(ctx context.Context, f platform.GraphFilter) (platform.DashboardGraphs, error) {
	tag, entity, _, err := p.dashboardScope(ctx, f.DashboardFilter)
	if err != nil {
		return platform.DashboardGraphs{}, err
	}
	rows, err := p.q.DashboardActivity(ctx, sqlc.DashboardActivityParams{
		Tag: tag, Interval: string(f.Interval), Since: f.Since, Until: f.Until,
	})
	if err != nil {
		return platform.DashboardGraphs{}, err
	}
	points := platform.Points{}
	for _, r := range rows {
		points.Add(r.Series, r.Bucket, float64(r.Value))
	}
	return platform.BuildGraphs(f, entity, points,
		platform.GraphSpec{Key: "activity", Label: "Activity", Series: []platform.SeriesSpec{
			{Key: "questions", Label: "Questions"},
			{Key: "answers", Label: "Answers"},
			{Key: "comments", Label: "Comments"},
		}},
		platform.GraphSpec{Key: "growth", Label: "Totals", Cumulative: true, Series: []platform.SeriesSpec{
			{Key: "questions", Label: "Questions"},
			{Key: "answers", Label: "Answers"},
		}},
	)
}

func (p *Platform) DashboardDateRange(ctx context.Context, f platform.DashboardFilter) (platform.DashboardDateRange, error) {
	tag, entity, _, err := p.dashboardScope(ctx, f)
	if err != nil {
		return platform.DashboardDateRange{}, err
	}
	r, err := p.q.DashboardDateRange(ctx, tag)
	if err != nil {
		return platform.DashboardDateRange{}, err
	}
	return platform.DashboardDateRange{Entity: entity, FirstAt: platform.NullTime(r.FirstAt), LastAt: platform.NullTime(r.LastAt)}, nil
}

// parseEntity checks a tag name; nil for an unscoped dashboard.
func parseEntity(e string) (*string, error) {
	if e == "" {
		return nil, nil
	}
	if !tagRE.MatchString(e) {
		return nil, fmt.Errorf("%w: entity must be a Stack Overflow tag name, got %q", apperr.ErrInvalid, e)
	}
	return &e, nil
}

// dashboardScope resolves the filter's tag. Unscoped, it lists the tags as
// entities instead.
func (p *Platform) dashboardScope(ctx context.Context, f platform.DashboardFilter) (*string, *platform.DashboardEntity, []platform.DashboardEntity, error) {
	tag, err := parseEntity(f.Entity)
	if err != nil {
		return nil, nil, nil, err
	}
	names, err := p.q.ListDashboardEntities(ctx, tag)
	if err != nil {
		return nil, nil, nil, err
	}
	entities := make([]platform.DashboardEntity, len(names))
	for i, n := range names {
		entities[i] = platform.DashboardEntity{ID: n, Name: n}
	}
	if tag == nil {
		return nil, nil, entities, nil
	}
	if len(entities) == 0 {
		return nil, nil, nil, fmt.Errorf("%w: Stack Overflow tag %s", apperr.ErrNotFound, f.Entity)
	}
	return tag, &entities[0], nil, nil
}

package jira

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"raise/internal/apperr"
	"raise/internal/platform"
	"raise/internal/platform/jira/sqlc"
)

var _ platform.Dashboarder = (*Platform)(nil)

// The Jira dashboard's entities are projects, identified as
// "<site_id>:<project jira_id>". Its window applies to the issues'
// jira_created_at (comments: their own jira_created_at). Open counts are
// issues created in the window that are not done now.

// scope is a dashboard's project, or all of Jira's data when both are nil.
type scope struct {
	siteID    *int64
	projectID *string
}

func (p *Platform) Dashboard(ctx context.Context, f platform.DashboardFilter) (platform.Dashboard, error) {
	s, entity, entities, err := p.dashboardScope(ctx, f)
	if err != nil {
		return platform.Dashboard{}, err
	}
	counts, err := p.q.DashboardCounts(ctx, sqlc.DashboardCountsParams{
		SiteID: s.siteID, ProjectJiraID: s.projectID, Since: f.Since, Until: f.Until,
	})
	if err != nil {
		return platform.Dashboard{}, err
	}
	lastMined, err := p.q.DashboardLastMinedAt(ctx, sqlc.DashboardLastMinedAtParams{SiteID: s.siteID, ProjectJiraID: s.projectID})
	if err != nil {
		return platform.Dashboard{}, err
	}
	var cards []platform.DashboardCard
	if s.siteID == nil {
		cards = append(cards, platform.IntCard("projects", "Projects", int64(len(entities))).Snapshot())
	}
	cards = append(cards,
		platform.IntCard("issues", "Issues", counts.IssueCount),
		platform.IntCard("open_issues", "Open issues", counts.OpenIssueCount),
		platform.IntCard("resolved_issues", "Resolved issues", counts.ResolvedIssueCount),
		platform.IntCard("comments", "Comments", counts.CommentCount),
		platform.IntCard("reporters", "Reporters", counts.ReporterCount),
		platform.NumberCard("time_spent_hours", "Time spent (hours)", float64(counts.TimeSpentSeconds)/3600),
	)
	return platform.Dashboard{
		Entity: entity, Entities: entities, Cards: cards, LastMinedAt: platform.NullTime(lastMined),
	}, nil
}

func (p *Platform) DashboardGraphs(ctx context.Context, f platform.GraphFilter) (platform.DashboardGraphs, error) {
	s, entity, _, err := p.dashboardScope(ctx, f.DashboardFilter)
	if err != nil {
		return platform.DashboardGraphs{}, err
	}
	rows, err := p.q.DashboardActivity(ctx, sqlc.DashboardActivityParams{
		Interval: string(f.Interval), SiteID: s.siteID, ProjectJiraID: s.projectID, Since: f.Since, Until: f.Until,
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
			{Key: "issues_created", Label: "Issues created"},
			{Key: "issues_resolved", Label: "Issues resolved"},
			{Key: "comments", Label: "Comments"},
		}},
		platform.GraphSpec{Key: "growth", Label: "Totals", Cumulative: true, Series: []platform.SeriesSpec{
			{Key: "issues_created", Label: "Issues created"},
			{Key: "issues_resolved", Label: "Issues resolved"},
		}},
	)
}

func (p *Platform) DashboardDateRange(ctx context.Context, f platform.DashboardFilter) (platform.DashboardDateRange, error) {
	s, entity, _, err := p.dashboardScope(ctx, f)
	if err != nil {
		return platform.DashboardDateRange{}, err
	}
	r, err := p.q.DashboardDateRange(ctx, sqlc.DashboardDateRangeParams{SiteID: s.siteID, ProjectJiraID: s.projectID})
	if err != nil {
		return platform.DashboardDateRange{}, err
	}
	return platform.DashboardDateRange{Entity: entity, FirstAt: platform.NullTime(r.FirstAt), LastAt: platform.NullTime(r.LastAt)}, nil
}

// parseEntity parses "<site_id>:<project jira_id>".
func parseEntity(e string) (scope, error) {
	if e == "" {
		return scope{}, nil
	}
	site, project, ok := strings.Cut(e, ":")
	id, err := strconv.ParseInt(site, 10, 64)
	if !ok || err != nil || id <= 0 || project == "" {
		return scope{}, fmt.Errorf("%w: entity must be <site_id>:<project jira_id>, got %q", apperr.ErrInvalid, e)
	}
	return scope{siteID: &id, projectID: &project}, nil
}

// dashboardScope resolves the filter's project. Unscoped, it lists the
// projects as entities instead.
func (p *Platform) dashboardScope(ctx context.Context, f platform.DashboardFilter) (scope, *platform.DashboardEntity, []platform.DashboardEntity, error) {
	s, err := parseEntity(f.Entity)
	if err != nil {
		return scope{}, nil, nil, err
	}
	rows, err := p.q.ListDashboardEntities(ctx, sqlc.ListDashboardEntitiesParams{SiteID: s.siteID, JiraID: s.projectID})
	if err != nil {
		return scope{}, nil, nil, err
	}
	entities := make([]platform.DashboardEntity, len(rows))
	for i, r := range rows {
		entities[i] = platform.DashboardEntity{
			ID:   strconv.FormatInt(r.SiteID, 10) + ":" + r.JiraID,
			Name: r.Key + " · " + r.Name + " (" + strings.TrimPrefix(r.BaseURL, "https://") + ")",
		}
	}
	if s.siteID == nil {
		return s, nil, entities, nil
	}
	if len(entities) == 0 {
		return scope{}, nil, nil, fmt.Errorf("%w: Jira project %s", apperr.ErrNotFound, f.Entity)
	}
	return s, &entities[0], nil, nil
}

package gitlab

import (
	"context"
	"fmt"
	"strconv"

	"raise/internal/apperr"
	"raise/internal/platform"
	"raise/internal/platform/gitlab/sqlc"
)

var _ platform.Dashboarder = (*Platform)(nil)

// The GitLab dashboard's entities are the repositories hosted on GitLab. Its
// window applies to gitlab_created_at. Open counts are items created in the
// window that are open now.

func (p *Platform) Dashboard(ctx context.Context, f platform.DashboardFilter) (platform.Dashboard, error) {
	repoID, entity, entities, err := p.dashboardScope(ctx, f)
	if err != nil {
		return platform.Dashboard{}, err
	}
	projects, err := p.q.DashboardProjects(ctx, repoID)
	if err != nil {
		return platform.Dashboard{}, err
	}
	counts, err := p.q.DashboardCounts(ctx, sqlc.DashboardCountsParams{RepositoryID: repoID, Since: f.Since, Until: f.Until})
	if err != nil {
		return platform.Dashboard{}, err
	}
	lastMined, err := p.q.DashboardLastMinedAt(ctx, repoID)
	if err != nil {
		return platform.Dashboard{}, err
	}

	// Stars and forks come from the metadata, summed when unscoped, and are
	// unknown until it is mined.
	var stars, forks *int64
	if projects.ProjectCount > 0 {
		stars, forks = &projects.StarCount, &projects.ForkCount
	}

	var cards []platform.DashboardCard
	if repoID == nil {
		cards = append(cards, platform.IntCard("repositories", "Repositories", int64(len(entities))).Snapshot())
	}
	cards = append(cards,
		platform.IntCard("issues", "Issues", counts.IssueCount),
		platform.IntCard("open_issues", "Open issues", counts.OpenIssueCount),
		platform.IntCard("merge_requests", "Merge requests", counts.MergeRequestCount),
		platform.IntCard("open_merge_requests", "Open merge requests", counts.OpenMergeRequestCount),
		platform.IntCard("merged_merge_requests", "Merged merge requests", counts.MergedMergeRequestCount),
		platform.IntCard("comments", "Comments", counts.CommentCount),
		platform.NullableIntCard("stars", "Stars", stars).Snapshot(),
		platform.NullableIntCard("forks", "Forks", forks).Snapshot(),
	)
	return platform.Dashboard{
		Entity:      entity,
		Entities:    entities,
		Cards:       cards,
		LastMinedAt: platform.NullTime(lastMined),
	}, nil
}

func (p *Platform) DashboardGraphs(ctx context.Context, f platform.GraphFilter) (platform.DashboardGraphs, error) {
	repoID, entity, _, err := p.dashboardScope(ctx, f.DashboardFilter)
	if err != nil {
		return platform.DashboardGraphs{}, err
	}
	rows, err := p.q.DashboardActivity(ctx, sqlc.DashboardActivityParams{
		Interval: string(f.Interval), RepositoryID: repoID, Since: f.Since, Until: f.Until,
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
			{Key: "issues_opened", Label: "Issues opened"},
			{Key: "issues_closed", Label: "Issues closed"},
			{Key: "merge_requests_opened", Label: "Merge requests opened"},
			{Key: "merge_requests_merged", Label: "Merge requests merged"},
		}},
		platform.GraphSpec{Key: "growth", Label: "Totals", Cumulative: true, Series: []platform.SeriesSpec{
			{Key: "issues_opened", Label: "Issues"},
			{Key: "merge_requests_opened", Label: "Merge requests"},
		}},
	)
}

func (p *Platform) DashboardDateRange(ctx context.Context, f platform.DashboardFilter) (platform.DashboardDateRange, error) {
	repoID, entity, _, err := p.dashboardScope(ctx, f)
	if err != nil {
		return platform.DashboardDateRange{}, err
	}
	r, err := p.q.DashboardDateRange(ctx, repoID)
	if err != nil {
		return platform.DashboardDateRange{}, err
	}
	return platform.DashboardDateRange{Entity: entity, FirstAt: platform.NullTime(r.FirstAt), LastAt: platform.NullTime(r.LastAt)}, nil
}

// dashboardScope resolves the filter's repository, which must be hosted on
// GitLab. Unscoped, it lists those repositories as entities instead.
func (p *Platform) dashboardScope(ctx context.Context, f platform.DashboardFilter) (*int64, *platform.DashboardEntity, []platform.DashboardEntity, error) {
	repoID, err := f.EntityID()
	if err != nil {
		return nil, nil, nil, err
	}
	rows, err := p.q.ListDashboardEntities(ctx, repoID)
	if err != nil {
		return nil, nil, nil, err
	}
	entities := make([]platform.DashboardEntity, len(rows))
	for i, r := range rows {
		entities[i] = platform.DashboardEntity{ID: strconv.FormatInt(r.RepositoryID, 10), Name: r.Owner + "/" + r.Name}
	}
	if repoID == nil {
		return nil, nil, entities, nil
	}
	if len(entities) == 0 {
		return nil, nil, nil, fmt.Errorf("%w: repository %d on GitLab", apperr.ErrNotFound, *repoID)
	}
	return repoID, &entities[0], nil, nil
}

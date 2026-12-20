import { useMemo, useState } from "react";

import {
  OverviewChartSection,
  OverviewFilters,
  OverviewLayout,
  OverviewStatsSection,
} from "@/components/overview";
import {
  getQueryErrorMessage,
  mergeDateRanges,
  toApiSince,
  toApiUntil,
  useDashboardDateRangeQuery,
  useDashboardGraphQuery,
  useDashboardQuery,
  type DashboardFilter,
} from "@/data";
import {
  buildDashboardCardItems,
  buildLineSeriesFromDashboardGraphs,
  resolveOverviewGraphInterval,
  type DashboardCardPick,
} from "@/sources/shared/OverviewShared";
import { buildSelectOptions } from "@/sources/shared/AllShared";

// The GitHub overview combines two API dashboards scoped to the same
// repository ID: `github` (issues, pull requests, releases, stars, ...) and
// `git` (commits, mined locally). Cards are picked by key; labels come from
// the API.
export default function GithubOverview() {
  // Filters controlled by this screen only (not stored in the URL).
  const [selectedRepositoryId, setSelectedRepositoryId] = useState("");
  const [startDate, setStartDate] = useState("");
  const [endDate, setEndDate] = useState("");

  // Unscoped GitHub dashboard: its entities are the GitHub-hosted repositories.
  const repositoryCatalogQuery = useDashboardQuery("github");
  const repositoryOptions = useMemo(
    () => buildSelectOptions(repositoryCatalogQuery.data?.entities),
    [repositoryCatalogQuery.data?.entities],
  );

  const filter = useMemo<DashboardFilter>(
    () => ({
      ...(selectedRepositoryId ? { entity: selectedRepositoryId } : {}),
      ...(startDate ? { since: toApiSince(startDate) } : {}),
      ...(endDate ? { until: toApiUntil(endDate) } : {}),
    }),
    [selectedRepositoryId, startDate, endDate],
  );
  const githubQuery = useDashboardQuery("github", filter);
  const gitQuery = useDashboardQuery("git", filter);

  // Date pickers are bounded by the data of both platforms.
  const githubRangeQuery = useDashboardDateRangeQuery(
    "github",
    selectedRepositoryId || undefined,
  );
  const gitRangeQuery = useDashboardDateRangeQuery(
    "git",
    selectedRepositoryId || undefined,
  );
  const dateBounds = useMemo(
    () => mergeDateRanges([githubRangeQuery.data, gitRangeQuery.data]),
    [githubRangeQuery.data, gitRangeQuery.data],
  );

  const graphFilter = useMemo(
    () => ({
      ...filter,
      interval: resolveOverviewGraphInterval(startDate, endDate, dateBounds),
    }),
    [filter, startDate, endDate, dateBounds],
  );
  const githubGraphQuery = useDashboardGraphQuery("github", graphFilter);
  const gitGraphQuery = useDashboardGraphQuery("git", graphFilter);

  const graphSeries = useMemo(
    () =>
      buildLineSeriesFromDashboardGraphs([
        { graphs: gitGraphQuery.data, key: "activity", series: ["commits"] },
        { graphs: githubGraphQuery.data, key: "activity" },
      ]),
    [gitGraphQuery.data, githubGraphQuery.data],
  );
  const graphError =
    githubGraphQuery.isError && gitGraphQuery.isError
      ? getQueryErrorMessage(
          githubGraphQuery.error,
          "Failed to load the GitHub and Git activity chart.",
        )
      : githubGraphQuery.isError
        ? `GitHub chart: ${getQueryErrorMessage(githubGraphQuery.error, "Failed to load GitHub activity.")}`
        : gitGraphQuery.isError
          ? `Git chart: ${getQueryErrorMessage(gitGraphQuery.error, "Failed to load Git commit activity.")}`
          : null;

  const isRepositoryScoped = Boolean(selectedRepositoryId);
  const github = githubQuery.data;
  const git = gitQuery.data;
  const cardPicks: DashboardCardPick[] = isRepositoryScoped
    ? [
        {
          dashboard: git,
          key: "commits",
          title: "Commits",
          isLoading: gitQuery.isPending,
          isError: gitQuery.isError,
        },
        {
          dashboard: github,
          key: "issues",
          title: "Issues",
          isLoading: githubQuery.isPending,
          isError: githubQuery.isError,
        },
        {
          dashboard: github,
          key: "pull_requests",
          title: "Pull requests",
          isLoading: githubQuery.isPending,
          isError: githubQuery.isError,
        },
        {
          dashboard: github,
          key: "contributors",
          title: "Contributors",
          isLoading: githubQuery.isPending,
          isError: githubQuery.isError,
        },
        {
          dashboard: github,
          key: "forks",
          title: "Forks",
          isLoading: githubQuery.isPending,
          isError: githubQuery.isError,
        },
        {
          dashboard: github,
          key: "stars",
          title: "Stars",
          isLoading: githubQuery.isPending,
          isError: githubQuery.isError,
        },
      ]
    : [
        {
          dashboard: github,
          key: "repositories",
          title: "Repositories",
          isLoading: githubQuery.isPending,
          isError: githubQuery.isError,
        },
        {
          dashboard: github,
          key: "issues",
          title: "Issues",
          isLoading: githubQuery.isPending,
          isError: githubQuery.isError,
        },
        {
          dashboard: github,
          key: "pull_requests",
          title: "Pull requests",
          isLoading: githubQuery.isPending,
          isError: githubQuery.isError,
        },
        {
          dashboard: git,
          key: "commits",
          title: "Commits",
          isLoading: gitQuery.isPending,
          isError: gitQuery.isError,
        },
        {
          dashboard: github,
          key: "contributors",
          title: "Contributors",
          isLoading: githubQuery.isPending,
          isError: githubQuery.isError,
        },
      ];
  const infoBoxItems = buildDashboardCardItems(
    cardPicks,
    githubQuery.isPending || gitQuery.isPending,
  );
  const statsError =
    githubQuery.isError && gitQuery.isError
      ? getQueryErrorMessage(
          githubQuery.error,
          "Failed to load GitHub and Git metrics.",
        )
      : githubQuery.isError
        ? `GitHub metrics: ${getQueryErrorMessage(githubQuery.error, "Failed to load GitHub metrics.")}`
        : gitQuery.isError
          ? `Git metrics: ${getQueryErrorMessage(gitQuery.error, "Failed to load Git metrics.")}`
          : null;

  // Date range covers creation timestamps; leave maxDate unbounded so users
  // can also filter to later close/merge activity timestamps.
  const filterDateBounds = dateBounds.minDate
    ? { minDate: dateBounds.minDate }
    : undefined;

  return (
    <OverviewLayout
      filters={
        <OverviewFilters
          idPrefix="github-overview"
          sourceFilterLabel="Repository"
          allSourcesOptionLabel="All repositories"
          sourceOptions={repositoryOptions}
          selectedSourceId={selectedRepositoryId}
          onSourceChange={setSelectedRepositoryId}
          startDate={startDate}
          endDate={endDate}
          onStartDateChange={setStartDate}
          onEndDateChange={setEndDate}
          isSourceListPending={repositoryCatalogQuery.isPending}
          sourceListError={
            repositoryCatalogQuery.isError
              ? getQueryErrorMessage(
                  repositoryCatalogQuery.error,
                  "Couldn't load repositories.",
                )
              : null
          }
          onRetrySourceList={() => void repositoryCatalogQuery.refetch()}
          isSourceListRetrying={repositoryCatalogQuery.isFetching}
          dateRange={filterDateBounds}
        />
      }
      chart={
        <OverviewChartSection
          title="GitHub Activity"
          data={graphSeries}
          loading={
            (githubGraphQuery.isPending || gitGraphQuery.isPending) &&
            graphSeries.length === 0 &&
            !graphError
          }
          error={graphError}
          onRetry={() => {
            if (githubGraphQuery.isError) void githubGraphQuery.refetch();
            if (gitGraphQuery.isError) void gitGraphQuery.refetch();
          }}
          isRetrying={githubGraphQuery.isFetching || gitGraphQuery.isFetching}
          emptyMessage="No series found for the selected filters."
        />
      }
      stats={
        <OverviewStatsSection
          items={infoBoxItems}
          error={statsError}
          onRetry={() => {
            if (githubQuery.isError) void githubQuery.refetch();
            if (gitQuery.isError) void gitQuery.refetch();
          }}
          isRetrying={githubQuery.isFetching || gitQuery.isFetching}
        />
      }
    />
  );
}

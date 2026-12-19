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

// Cards of the `jira` dashboard (backend-go architecture.md §9.1), by key;
// labels come from the API, with human-readable fallbacks while loading or on
// error. "projects" is only in the unscoped dashboard.
const CARD_DEFS: readonly { key: string; title: string }[] = [
  { key: "issues", title: "Issues" },
  { key: "open_issues", title: "Open issues" },
  { key: "resolved_issues", title: "Resolved issues" },
  { key: "comments", title: "Comments" },
  { key: "reporters", title: "Reporters" },
  { key: "time_spent_hours", title: "Time spent (hours)" },
];

// The Jira overview: the `jira` dashboard, unscoped or scoped to a project
// (entity `<site_id>:<jira_id>`). Its window applies to when issues and
// comments were created.
export default function JiraOverview() {
  const [selectedProjectId, setSelectedProjectId] = useState("");
  const [startDate, setStartDate] = useState("");
  const [endDate, setEndDate] = useState("");

  // Unscoped dashboard: its entities are the mined projects.
  const projectCatalogQuery = useDashboardQuery("jira");
  const projectOptions = useMemo(
    () => buildSelectOptions(projectCatalogQuery.data?.entities),
    [projectCatalogQuery.data?.entities],
  );

  const filter = useMemo<DashboardFilter>(
    () => ({
      ...(selectedProjectId ? { entity: selectedProjectId } : {}),
      ...(startDate ? { since: toApiSince(startDate) } : {}),
      ...(endDate ? { until: toApiUntil(endDate) } : {}),
    }),
    [selectedProjectId, startDate, endDate],
  );
  const dashboardQuery = useDashboardQuery("jira", filter);

  const rangeQuery = useDashboardDateRangeQuery(
    "jira",
    selectedProjectId || undefined,
  );
  const dateBounds = useMemo(
    () => mergeDateRanges([rangeQuery.data]),
    [rangeQuery.data],
  );

  const graphFilter = useMemo(
    () => ({
      ...filter,
      interval: resolveOverviewGraphInterval(startDate, endDate, dateBounds),
    }),
    [filter, startDate, endDate, dateBounds],
  );
  const graphQuery = useDashboardGraphQuery("jira", graphFilter);
  const graphSeries = useMemo(
    () =>
      buildLineSeriesFromDashboardGraphs([
        { graphs: graphQuery.data, key: "activity" },
      ]),
    [graphQuery.data],
  );

  const dashboard = dashboardQuery.data;
  const cardPicks: DashboardCardPick[] = [
    ...(selectedProjectId ? [] : [{ key: "projects", title: "Projects" }]),
    ...CARD_DEFS,
  ].map(({ key, title }) => ({
    dashboard,
    key,
    title,
    isLoading: dashboardQuery.isPending,
    isError: dashboardQuery.isError,
  }));
  const infoBoxItems = buildDashboardCardItems(
    cardPicks,
    dashboardQuery.isPending,
  );
  const statsError = dashboardQuery.isError
    ? getQueryErrorMessage(
        dashboardQuery.error,
        "Failed to load Jira metrics.",
      )
    : null;

  // Date range covers issue creation timestamps; leave maxDate unbounded so
  // users can also filter to later resolution and comment timestamps.
  const filterDateBounds = dateBounds.minDate
    ? { minDate: dateBounds.minDate }
    : undefined;

  return (
    <OverviewLayout
      filters={
        <OverviewFilters
          idPrefix="jira-overview"
          sourceFilterLabel="Project"
          allSourcesOptionLabel="All projects"
          sourceOptions={projectOptions}
          selectedSourceId={selectedProjectId}
          onSourceChange={setSelectedProjectId}
          startDate={startDate}
          endDate={endDate}
          onStartDateChange={setStartDate}
          onEndDateChange={setEndDate}
          isSourceListPending={projectCatalogQuery.isPending}
          sourceListError={
            projectCatalogQuery.isError
              ? getQueryErrorMessage(
                  projectCatalogQuery.error,
                  "Couldn't load Jira projects.",
                )
              : null
          }
          onRetrySourceList={() => void projectCatalogQuery.refetch()}
          isSourceListRetrying={projectCatalogQuery.isFetching}
          dateRange={filterDateBounds}
        />
      }
      chart={
        <OverviewChartSection
          title="Jira Activity"
          data={graphSeries}
          loading={graphQuery.isPending && !graphQuery.isError}
          error={
            graphQuery.error
              ? getQueryErrorMessage(
                  graphQuery.error,
                  "Failed to load the Jira chart.",
                )
              : null
          }
          onRetry={() => void graphQuery.refetch()}
          isRetrying={graphQuery.isFetching}
          emptyMessage="No series found for the selected filters."
        />
      }
      stats={
        <OverviewStatsSection
          items={infoBoxItems}
          error={statsError}
          onRetry={() => void dashboardQuery.refetch()}
          isRetrying={dashboardQuery.isFetching}
        />
      }
    />
  );
}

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

// Cards of the `stackoverflow` dashboard (backend architecture.md §9.1),
// by key; labels come from the API, with human-readable fallbacks while
// loading or on error. "tags" is only in the unscoped dashboard.
const CARD_DEFS: readonly { key: string; title: string }[] = [
  { key: "questions", title: "Questions" },
  { key: "answered_questions", title: "Answered questions" },
  { key: "answers", title: "Answers" },
  { key: "accepted_answers", title: "Accepted answers" },
  { key: "comments", title: "Comments" },
  { key: "participants", title: "Participants" },
];

// The Stack Overflow overview: the `stackoverflow` dashboard, unscoped or
// scoped to a tag (entity: its name). Its window applies to when questions,
// answers and comments were created.
export default function StackOverflowOverview() {
  const [selectedTag, setSelectedTag] = useState("");
  const [startDate, setStartDate] = useState("");
  const [endDate, setEndDate] = useState("");

  // Unscoped dashboard: its entities are the collected tags.
  const tagCatalogQuery = useDashboardQuery("stackoverflow");
  const tagOptions = useMemo(
    () => buildSelectOptions(tagCatalogQuery.data?.entities),
    [tagCatalogQuery.data?.entities],
  );

  const filter = useMemo<DashboardFilter>(
    () => ({
      ...(selectedTag ? { entity: selectedTag } : {}),
      ...(startDate ? { since: toApiSince(startDate) } : {}),
      ...(endDate ? { until: toApiUntil(endDate) } : {}),
    }),
    [selectedTag, startDate, endDate],
  );
  const dashboardQuery = useDashboardQuery("stackoverflow", filter);

  const rangeQuery = useDashboardDateRangeQuery(
    "stackoverflow",
    selectedTag || undefined,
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
  const graphQuery = useDashboardGraphQuery("stackoverflow", graphFilter);
  const graphSeries = useMemo(
    () =>
      buildLineSeriesFromDashboardGraphs([
        { graphs: graphQuery.data, key: "activity" },
      ]),
    [graphQuery.data],
  );

  const dashboard = dashboardQuery.data;
  const cardPicks: DashboardCardPick[] = [
    ...(selectedTag ? [] : [{ key: "tags", title: "Tags" }]),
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
        "Failed to load Stack Overflow metrics.",
      )
    : null;

  // Date range covers question creation timestamps; leave maxDate unbounded
  // so users can also filter to later answers and comments.
  const filterDateBounds = dateBounds.minDate
    ? { minDate: dateBounds.minDate }
    : undefined;

  return (
    <OverviewLayout
      filters={
        <OverviewFilters
          idPrefix="stackoverflow-overview"
          sourceFilterLabel="Tag"
          allSourcesOptionLabel="All tags"
          sourceOptions={tagOptions}
          selectedSourceId={selectedTag}
          onSourceChange={setSelectedTag}
          startDate={startDate}
          endDate={endDate}
          onStartDateChange={setStartDate}
          onEndDateChange={setEndDate}
          isSourceListPending={tagCatalogQuery.isPending}
          sourceListError={
            tagCatalogQuery.isError
              ? getQueryErrorMessage(
                  tagCatalogQuery.error,
                  "Couldn't load Stack Overflow tags.",
                )
              : null
          }
          onRetrySourceList={() => void tagCatalogQuery.refetch()}
          isSourceListRetrying={tagCatalogQuery.isFetching}
          dateRange={filterDateBounds}
        />
      }
      chart={
        <OverviewChartSection
          title="Stack Overflow Activity"
          data={graphSeries}
          loading={graphQuery.isPending && !graphQuery.isError}
          error={
            graphQuery.error
              ? getQueryErrorMessage(
                  graphQuery.error,
                  "Failed to load the Stack Overflow chart.",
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

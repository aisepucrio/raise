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
import { forges, type ForgeId } from "./forges";

// A forge's overview combines two API dashboards: the forge's own (issues,
// pull or merge requests, stars, ...) and `git`'s (commits, mined locally),
// scoped to the same repository or, for all of them, to the ones the forge
// hosts. Cards are picked by key; labels come from the API.
export function ForgeOverview({ forge }: { forge: ForgeId }) {
  const { label: forgeLabel, repositoryCards, allCards } = forges[forge];

  // Filters controlled by this screen only (not stored in the URL).
  const [selectedRepositoryId, setSelectedRepositoryId] = useState("");
  const [startDate, setStartDate] = useState("");
  const [endDate, setEndDate] = useState("");

  // The unscoped dashboard: its entities are the repositories the forge hosts.
  const repositoryCatalogQuery = useDashboardQuery(forge);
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
  const gitFilter = useMemo<DashboardFilter>(
    () => ({ entity: forge, ...filter }),
    [forge, filter],
  );
  const forgeQuery = useDashboardQuery(forge, filter);
  const gitQuery = useDashboardQuery("git", gitFilter);

  // Date pickers are bounded by the data of both platforms.
  const forgeRangeQuery = useDashboardDateRangeQuery(
    forge,
    selectedRepositoryId || undefined,
  );
  const gitRangeQuery = useDashboardDateRangeQuery(
    "git",
    selectedRepositoryId || forge,
  );
  const dateBounds = useMemo(
    () => mergeDateRanges([forgeRangeQuery.data, gitRangeQuery.data]),
    [forgeRangeQuery.data, gitRangeQuery.data],
  );

  const interval = resolveOverviewGraphInterval(startDate, endDate, dateBounds);
  const forgeGraphQuery = useDashboardGraphQuery(forge, {
    ...filter,
    interval,
  });
  const gitGraphQuery = useDashboardGraphQuery("git", {
    ...gitFilter,
    interval,
  });

  const graphSeries = useMemo(
    () =>
      buildLineSeriesFromDashboardGraphs([
        { graphs: gitGraphQuery.data, key: "activity", series: ["commits"] },
        { graphs: forgeGraphQuery.data, key: "activity" },
      ]),
    [gitGraphQuery.data, forgeGraphQuery.data],
  );
  const graphError =
    forgeGraphQuery.isError && gitGraphQuery.isError
      ? getQueryErrorMessage(
          forgeGraphQuery.error,
          `Failed to load the ${forgeLabel} and Git activity chart.`,
        )
      : forgeGraphQuery.isError
        ? `${forgeLabel} chart: ${getQueryErrorMessage(forgeGraphQuery.error, `Failed to load ${forgeLabel} activity.`)}`
        : gitGraphQuery.isError
          ? `Git chart: ${getQueryErrorMessage(gitGraphQuery.error, "Failed to load Git commit activity.")}`
          : null;

  const cards = selectedRepositoryId ? repositoryCards : allCards;
  const cardPicks = cards.map(({ platform, key, title }): DashboardCardPick => {
    const query = platform === "git" ? gitQuery : forgeQuery;
    return {
      dashboard: query.data,
      key,
      title,
      isLoading: query.isPending,
      isError: query.isError,
    };
  });
  const infoBoxItems = buildDashboardCardItems(
    cardPicks,
    forgeQuery.isPending || gitQuery.isPending,
  );
  const statsError =
    forgeQuery.isError && gitQuery.isError
      ? getQueryErrorMessage(
          forgeQuery.error,
          `Failed to load ${forgeLabel} and Git metrics.`,
        )
      : forgeQuery.isError
        ? `${forgeLabel} metrics: ${getQueryErrorMessage(forgeQuery.error, `Failed to load ${forgeLabel} metrics.`)}`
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
          idPrefix={`${forge}-overview`}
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
          title={`${forgeLabel} Activity`}
          data={graphSeries}
          loading={
            (forgeGraphQuery.isPending || gitGraphQuery.isPending) &&
            graphSeries.length === 0 &&
            !graphError
          }
          error={graphError}
          onRetry={() => {
            if (forgeGraphQuery.isError) void forgeGraphQuery.refetch();
            if (gitGraphQuery.isError) void gitGraphQuery.refetch();
          }}
          isRetrying={forgeGraphQuery.isFetching || gitGraphQuery.isFetching}
          emptyMessage="No series found for the selected filters."
        />
      }
      stats={
        <OverviewStatsSection
          items={infoBoxItems}
          error={statsError}
          onRetry={() => {
            if (forgeQuery.isError) void forgeQuery.refetch();
            if (gitQuery.isError) void gitQuery.refetch();
          }}
          isRetrying={forgeQuery.isFetching || gitQuery.isFetching}
        />
      }
    />
  );
}

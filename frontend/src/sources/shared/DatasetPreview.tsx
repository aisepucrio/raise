import { useCallback, useEffect, useMemo, useState } from "react";

import { InlineErrorAlert } from "@/components/inline-error-alert";
import {
  PreviewCellModal,
  PreviewHeader,
  PreviewTable,
  PreviewWrapper,
  type PreviewSortState,
} from "@/components/preview";
import { SourceSelectFilter } from "@/components/source-select-filter";
import { StartEndDateFilter } from "@/components/start-end-datefilter";
import { toast } from "@/components/toast";
import {
  buildDatasetExportUrl,
  getQueryErrorMessage,
  mergeDateRanges,
  useDashboardDateRangeQuery,
  useDashboardQuery,
  useDatasetCatalogueQuery,
  useDatasetPreviewQuery,
  type DatasetColumn,
  type DatasetFilters,
  type PlatformId,
} from "@/data";
import { buildSelectOptions } from "@/sources/shared/AllShared";
import {
  isPreviewSortInvalid,
  resolvePreviewExportState,
  resolvePreviewOrdering,
  resolvePreviewTableState,
  togglePreviewSortState,
} from "@/sources/shared/PreviewShared";

import {
  ExportFormat,
  PreviewExportModal,
} from "@/components/preview/PreviewExportModal";

// Scopes a dataset to one of its platform's dashboard entities (a
// repository, a Jira project, a Stack Overflow tag), for the datasets whose
// columns allow it.
export type DatasetEntityFilter = {
  label: string;
  allOptionLabel: string;
  // Whether the dataset can be filtered by entity, from its columns.
  appliesTo: (columns: ReadonlyMap<string, DatasetColumn>) => boolean;
  // The column filters that select the entity with this dashboard ID.
  toColumns: (entityId: string) => Record<string, string>;
};

export type DatasetPreviewProps = {
  idPrefix: string;
  // The backend platform and dataset behind this section.
  platform: PlatformId;
  dataset: string;
  entityFilter: DatasetEntityFilter;
  // Narrows "all entities", for a platform that several sources share (git):
  // the dashboard entity that covers the source's part, and the column
  // filters that select it.
  scope?: { entity: string; columns: NonNullable<DatasetFilters["columns"]> };
  // Whether the platform dashboard's date range describes this dataset's
  // time column, so it can bound the date picker. Dashboards span only some
  // tables (git: commits; GitHub: issues and releases; GitLab: issues and
  // merge requests; Jira: issues; Stack Overflow: questions); elsewhere, e.g. comments created after the last issue, the bounds would
  // hide valid dates, so the picker stays unrestricted.
  dateBoundsFromDashboard?: boolean;
  itemsLabel: string;
  emptyStateMessage: string;
  loadErrorMessage: string;
};

type PaginationState = {
  signature: string;
  page: number;
  cursors: (string | undefined)[];
};

// A page of one dataset (backend architecture.md §9.2). Which filters
// apply comes from the dataset catalogue: the entity filter needs the columns
// `entityFilter.appliesTo` asks for, the date filter a time column, and search
// at least one searchable column.
export function DatasetPreview({
  idPrefix,
  platform,
  dataset,
  entityFilter,
  scope,
  dateBoundsFromDashboard = false,
  itemsLabel,
  emptyStateMessage,
  loadErrorMessage,
}: DatasetPreviewProps) {
  // Screen filters.
  const [selectedSourceId, setSelectedSourceId] = useState("");
  const [startDate, setStartDate] = useState("");
  const [endDate, setEndDate] = useState("");
  const [search, setSearch] = useState("");
  const [isSearchPending, setIsSearchPending] = useState(false);

  // Sorting and page size.
  const [rowsPerPage, setRowsPerPage] = useState(10);
  const [sortState, setSortState] = useState<PreviewSortState>(null);

  // Cell preview modal.
  const [isCellModalOpen, setIsCellModalOpen] = useState(false);
  const [selectedCellValue, setSelectedCellValue] = useState<unknown>(null);

  // Hidden columns.
  const [hiddenColumns, setHiddenColumns] = useState<string[]>([]);

  const [isExportModalOpen, setIsExportModalOpen] = useState(false);
  const [selectedFormat, setSelectedFormat] = useState<ExportFormat>("json");

  const catalogueQuery = useDatasetCatalogueQuery(platform);
  const datasetInfo = catalogueQuery.data?.find((d) => d.name === dataset);
  const isDatasetMissing = catalogueQuery.isSuccess && !datasetInfo;

  const columnInfo = useMemo(
    () => new Map(datasetInfo?.columns.map((c) => [c.name, c]) ?? []),
    [datasetInfo],
  );
  const searchableColumns = useMemo(
    () =>
      (datasetInfo?.columns ?? [])
        .filter((c) => c.searchable)
        .map((c) => c.name),
    [datasetInfo],
  );
  const hasEntityFilter = entityFilter.appliesTo(columnInfo);
  const hasDateFilter = Boolean(datasetInfo?.time_column);
  const hasSearch = searchableColumns.length > 0;

  // Entities (repositories, projects, tags) the platform's dashboard can be
  // scoped to.
  const entityCatalogQuery = useDashboardQuery(
    platform,
    scope ? { entity: scope.entity } : undefined,
  );
  const entityOptions = useMemo(
    () => buildSelectOptions(entityCatalogQuery.data?.entities),
    [entityCatalogQuery.data?.entities],
  );

  // The dashboard's date range bounds the date picker, where it describes
  // this dataset (see dateBoundsFromDashboard).
  const boundByDashboard = hasDateFilter && dateBoundsFromDashboard;
  const dateRangeQuery = useDashboardDateRangeQuery(
    platform,
    selectedSourceId || scope?.entity,
    { enabled: boundByDashboard },
  );
  const dateBounds = useMemo(
    () =>
      boundByDashboard ? mergeDateRanges([dateRangeQuery.data]) : undefined,
    [boundByDashboard, dateRangeQuery.data],
  );

  const sort = useMemo(() => resolvePreviewOrdering(sortState), [sortState]);
  const effectiveSearch = hasSearch ? search : "";

  // Key pagination state by the active query signature so filter, sort or
  // page-size changes reset to page 1 synchronously on the same render and
  // never send a request combining new filters with an obsolete cursor.
  const filterSignature = JSON.stringify([
    selectedSourceId,
    scope ?? null,
    startDate,
    endDate,
    effectiveSearch,
    sort ?? "",
    rowsPerPage,
  ]);
  const [pagination, setPagination] = useState<PaginationState>(() => ({
    signature: filterSignature,
    page: 1,
    cursors: [undefined],
  }));
  const currentPage =
    pagination.signature === filterSignature ? pagination.page : 1;
  const cursors =
    pagination.signature === filterSignature ? pagination.cursors : [undefined];

  const handlePageChange = useCallback(
    (nextPage: number) => {
      setPagination((current) => {
        const baseCursors =
          current.signature === filterSignature ? current.cursors : [undefined];
        return {
          signature: filterSignature,
          page: nextPage,
          cursors: baseCursors,
        };
      });
    },
    [filterSignature],
  );

  // Filters shared by the preview and the export, so an export is the
  // currently filtered table.
  const filters = useMemo<DatasetFilters>(
    () => ({
      ...(effectiveSearch ? { search: effectiveSearch } : {}),
      ...(sort ? { sort } : {}),
      // The date inputs are inclusive; the API's until is exclusive, and
      // accepts YYYY-MM-DD as midnight UTC.
      ...(hasDateFilter && startDate ? { since: startDate } : {}),
      ...(hasDateFilter && endDate ? { until: nextDay(endDate) } : {}),
      ...(hasEntityFilter && selectedSourceId
        ? { columns: entityFilter.toColumns(selectedSourceId) }
        : scope
          ? { columns: scope.columns }
          : {}),
    }),
    [
      effectiveSearch,
      sort,
      hasDateFilter,
      startDate,
      endDate,
      hasEntityFilter,
      entityFilter,
      selectedSourceId,
      scope,
    ],
  );

  const pageCursor = cursors[currentPage - 1];
  const previewParams = useMemo(
    () => ({
      ...filters,
      limit: rowsPerPage,
      ...(pageCursor ? { cursor: pageCursor } : {}),
    }),
    [filters, rowsPerPage, pageCursor],
  );

  // Waits for the catalogue so unsupported filters are never sent (a 422).
  const previewQuery = useDatasetPreviewQuery(
    platform,
    dataset,
    previewParams,
    {
      enabled: Boolean(datasetInfo),
    },
  );
  const rows = useMemo(
    () => previewQuery.data?.results ?? [],
    [previewQuery.data],
  );
  const totalItems = previewQuery.data?.count ?? 0;
  const totalPages = Math.max(1, Math.ceil(totalItems / rowsPerPage));

  // Persist the reset whenever filterSignature changes so returning to a
  // previous filter (e.g. clearing a search) never restores an obsolete page.
  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- cursor pagination follows the filter signature and settled responses; see the comment above.
    setPagination((current) =>
      current.signature === filterSignature
        ? current
        : { signature: filterSignature, page: 1, cursors: [undefined] },
    );
  }, [filterSignature]);

  // Records (or trims) the cursor of the page after the current one for
  // settled responses matching the current filter signature.
  const isSettledPreview =
    previewQuery.isSuccess && !previewQuery.isPlaceholderData;
  const nextCursor = isSettledPreview
    ? previewQuery.data?.next_cursor
    : undefined;
  useEffect(() => {
    if (!isSettledPreview) return;
    // eslint-disable-next-line react-hooks/set-state-in-effect -- cursor pagination follows the filter signature and settled responses; see the comment above.
    setPagination((current) => {
      const baseCursors =
        current.signature === filterSignature ? current.cursors : [undefined];
      const basePage = current.signature === filterSignature ? current.page : 1;
      const nextCursors = nextCursor
        ? [...baseCursors.slice(0, basePage), nextCursor]
        : baseCursors.slice(0, basePage);
      if (
        current.signature === filterSignature &&
        current.page === basePage &&
        current.cursors.length === nextCursors.length &&
        current.cursors.every((c, i) => c === nextCursors[i])
      ) {
        return current;
      }
      return {
        signature: filterSignature,
        page: basePage,
        cursors: nextCursors,
      };
    });
  }, [isSettledPreview, nextCursor, filterSignature]);

  // Prevents an invalid page when the total shrinks on a successful response.
  // Never reset pagination based on a failed or placeholder response.
  useEffect(() => {
    if (!previewQuery.isSuccess || previewQuery.isPlaceholderData) return;
    if (currentPage <= totalPages) return;
    // eslint-disable-next-line react-hooks/set-state-in-effect -- cursor pagination follows the filter signature and settled responses; see the comment above.
    handlePageChange(Math.min(totalPages, cursors.length));
  }, [
    previewQuery.isSuccess,
    previewQuery.isPlaceholderData,
    currentPage,
    totalPages,
    cursors.length,
    handlePageChange,
  ]);

  // Derives visible columns and table configuration from row data.
  const { columns, visibleColumns, tableColumns } = useMemo(
    () => resolvePreviewTableState(rows, hiddenColumns),
    [rows, hiddenColumns],
  );

  // Clears sorting when the sorted column disappears or becomes hidden.
  useEffect(() => {
    if (!isPreviewSortInvalid(sortState, columns, hiddenColumns)) return;
    // eslint-disable-next-line react-hooks/set-state-in-effect -- columns come from the response, so the reset must follow it.
    setSortState(null);
  }, [sortState, columns, hiddenColumns]);

  const isColumnSortable = useCallback(
    (column: string) => columnInfo.get(column)?.sortable !== false,
    [columnInfo],
  );

  // Persistent inline error distinguishing catalogue failure, missing dataset,
  // and dataset preview failure.
  const tableErrorMessage = catalogueQuery.isError
    ? getQueryErrorMessage(
        catalogueQuery.error,
        "Failed to load dataset definitions.",
      )
    : isDatasetMissing
      ? `Dataset "${dataset}" is not available on this platform.`
      : previewQuery.isError
        ? getQueryErrorMessage(previewQuery.error, loadErrorMessage)
        : null;

  const handleRetryTable = useCallback(() => {
    if (catalogueQuery.isError || isDatasetMissing) {
      void catalogueQuery.refetch();
      return;
    }
    if (previewQuery.isError) {
      void previewQuery.refetch();
    }
  }, [catalogueQuery, isDatasetMissing, previewQuery]);

  const isTablePending =
    catalogueQuery.isPending ||
    (Boolean(datasetInfo) && previewQuery.isPending);

  const isUpdating =
    !isTablePending &&
    ((hasSearch && isSearchPending) ||
      previewQuery.isFetching ||
      previewQuery.isPlaceholderData);

  const exportState = resolvePreviewExportState({
    isCatalogueError: catalogueQuery.isError,
    isCataloguePending: catalogueQuery.isPending,
    isDatasetMissing,
    isSearchPending: hasSearch && isSearchPending,
    isPreviewPending: previewQuery.isPending,
    isPreviewFetching: previewQuery.isFetching,
    isPlaceholderData: previewQuery.isPlaceholderData,
    isPreviewError: previewQuery.isError,
    rowCount: previewQuery.data?.count,
  });

  // The filters the export applies, in words, for the export dialog.
  const appliedFilters = useMemo(() => {
    const out: string[] = [];
    if (hasEntityFilter && selectedSourceId) {
      const name = entityOptions.find(
        (o) => o.value === selectedSourceId,
      )?.label;
      out.push(`${entityFilter.label}: ${name ?? selectedSourceId}`);
    }
    if (hasDateFilter && (startDate || endDate)) {
      const column = datasetInfo?.time_column ?? "date";
      out.push(
        startDate && endDate
          ? `${column} from ${startDate} to ${endDate}`
          : startDate
            ? `${column} from ${startDate}`
            : `${column} until ${endDate}`,
      );
    }
    if (effectiveSearch) out.push(`Search: "${effectiveSearch}"`);
    if (sortState) {
      out.push(
        `Sorted by ${sortState.field}, ${sortState.direction === "asc" ? "ascending" : "descending"}`,
      );
    }
    return out;
  }, [
    hasEntityFilter,
    entityFilter.label,
    selectedSourceId,
    entityOptions,
    hasDateFilter,
    startDate,
    endDate,
    datasetInfo?.time_column,
    effectiveSearch,
    sortState,
  ]);

  // Exports stream from the API as an attachment; a link downloads them.
  function handleConfirmExport() {
    if (!exportState.canExport) return;
    const link = document.createElement("a");
    link.href = buildDatasetExportUrl(
      platform,
      dataset,
      selectedFormat,
      filters,
    );
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    toast.success(undefined, { description: `Exporting ${itemsLabel}…` });
    setIsExportModalOpen(false);
  }

  // Toggles ascending/descending sort for sortable columns.
  function handleSort(field: string) {
    if (!field || !isColumnSortable(field)) return;
    setSortState((currentSortState) =>
      togglePreviewSortState(currentSortState, field),
    );
  }

  // Opens a modal to view the full cell content.
  function handleOpenCellPreview(value: unknown) {
    setSelectedCellValue(value);
    setIsCellModalOpen(true);
  }

  const searchPlaceholder =
    searchableColumns.length > 0 && searchableColumns.length <= 3
      ? `Search ${searchableColumns.join(", ")}…`
      : "Search…";
  const searchTitle =
    searchableColumns.length > 0
      ? `Searches: ${searchableColumns.join(", ")}`
      : undefined;

  return (
    <PreviewWrapper>
      {/* Fixed header with global actions and source filters. */}
      <PreviewHeader
        idPrefix={idPrefix}
        onSearchChange={setSearch}
        onSearchPendingChange={setIsSearchPending}
        showSearch={hasSearch}
        searchPlaceholder={searchPlaceholder}
        searchTitle={searchTitle}
        columns={columns}
        hiddenColumns={hiddenColumns}
        onHiddenColumnsChange={setHiddenColumns}
        onExport={() => setIsExportModalOpen(true)}
        isExportPending={false}
        isExportDisabled={!exportState.canExport}
        exportDisabledReason={exportState.blockedReason}
        isUpdating={isUpdating}
      >
        {hasEntityFilter ? (
          <div className="flex min-w-0 flex-1 flex-col gap-1 xl:min-w-44">
            <SourceSelectFilter
              id={`${idPrefix}-source`}
              label={entityFilter.label}
              value={selectedSourceId}
              onChange={setSelectedSourceId}
              options={entityOptions}
              allOptionLabel={entityFilter.allOptionLabel}
              isOptionsPending={entityCatalogQuery.isPending}
              wrapperClassName="min-w-0 flex-1"
              className="font-semibold"
            />
            {entityCatalogQuery.isError ? (
              <InlineErrorAlert
                variant="inline"
                message={`Couldn't load ${entityFilter.label.toLowerCase()} list.`}
                onRetry={() => void entityCatalogQuery.refetch()}
                isRetrying={entityCatalogQuery.isFetching}
              />
            ) : null}
          </div>
        ) : null}

        {hasDateFilter ? (
          <div className="shrink-0">
            <StartEndDateFilter
              idPrefix={idPrefix}
              startDate={startDate}
              endDate={endDate}
              onStartDateChange={setStartDate}
              onEndDateChange={setEndDate}
              width="compact"
              dateRange={dateBounds}
            />
          </div>
        ) : null}
      </PreviewHeader>

      {/* Main table with sorting, pagination, and cell previews. */}
      <PreviewTable
        rows={rows}
        visibleColumns={visibleColumns}
        tableColumns={tableColumns}
        sortState={sortState}
        onSort={handleSort}
        isColumnSortable={isColumnSortable}
        onOpenCellPreview={handleOpenCellPreview}
        isTablePending={isTablePending}
        errorMessage={tableErrorMessage}
        onRetry={handleRetryTable}
        isRetrying={catalogueQuery.isFetching || previewQuery.isFetching}
        emptyStateMessage={emptyStateMessage}
        currentPage={currentPage}
        rowsPerPage={rowsPerPage}
        totalItems={totalItems}
        maxReachablePage={cursors.length}
        itemsLabel={itemsLabel}
        onPageChange={handlePageChange}
        onRowsPerPageChange={setRowsPerPage}
      />

      {/* Modal that shows long cell values without breaking table layout. */}
      <PreviewCellModal
        open={isCellModalOpen}
        onClose={() => setIsCellModalOpen(false)}
        value={selectedCellValue}
      />

      <PreviewExportModal
        open={isExportModalOpen}
        selectedFormat={selectedFormat}
        onChangeFormat={setSelectedFormat}
        onClose={() => setIsExportModalOpen(false)}
        onConfirm={handleConfirmExport}
        blockedReason={exportState.blockedReason}
        rowCount={exportState.canExport ? previewQuery.data?.count : undefined}
        appliedFilters={appliedFilters}
      />
    </PreviewWrapper>
  );
}

// YYYY-MM-DD of the day after `date`.
function nextDay(date: string) {
  const next = new Date(`${date}T00:00:00Z`);
  next.setUTCDate(next.getUTCDate() + 1);
  return next.toISOString().slice(0, 10);
}

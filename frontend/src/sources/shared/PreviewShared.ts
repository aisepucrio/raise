export type PreviewRow = Record<string, unknown>;

type PreviewSortStateLike = {
  field: string;
  direction: "asc" | "desc";
} | null;

type PreviewTableState = {
  columns: string[];
  visibleColumns: string[];
  tableColumns: string[];
};

// Detects ISO date strings to improve table display.
export function isIsoDateString(value: string) {
  return /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?$/.test(
    value,
  );
}

// Formats an ISO date using the browser locale, with safe fallback.
export function formatIsoDate(value: string) {
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return value;
  return parsed.toLocaleString();
}

// Converts any cell value into a readable string (UI and modal).
export function toPreviewString(value: unknown) {
  if (value === null || value === undefined) return "";
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") {
    return String(value);
  }
  try {
    return JSON.stringify(value, null, 2);
  } catch {
    return String(value);
  }
}

// Converts sort state to the format expected by the backend.
export function resolvePreviewOrdering(sortState: PreviewSortStateLike) {
  if (!sortState?.field) return undefined;

  return sortState.direction === "asc"
    ? sortState.field
    : `-${sortState.field}`;
}

// Cycles sort state: none → asc → desc → none (3 states).
// Previously only toggled between asc and desc, making it impossible to clear sorting.
export function togglePreviewSortState(
  currentSortState: PreviewSortStateLike,
  field: string,
): PreviewSortStateLike {
  if (!currentSortState || currentSortState.field !== field) {
    return { field, direction: "asc" };
  }

  if (currentSortState.direction === "desc") {
    return null;
  }

  return { field, direction: "desc" };
}

// Resolves available columns from the current payload.
function collectPreviewColumns(rows: PreviewRow[]) {
  const keys = new Set<string>();
  rows.forEach((row) => {
    Object.keys(row).forEach((key) => keys.add(key));
  });
  return Array.from(keys);
}

// Removes columns hidden by the user.
function filterPreviewVisibleColumns(
  columns: string[],
  hiddenColumns: string[],
) {
  return columns.filter((column) => !hiddenColumns.includes(column));
}

// Ensures a fallback when all columns are hidden.
function resolvePreviewTableColumns(visibleColumns: string[]) {
  return visibleColumns.length > 0 ? visibleColumns : ["_fallback"];
}

// Validates whether current sorting still exists among visible columns.
export function isPreviewSortInvalid(
  sortState: PreviewSortStateLike,
  columns: string[],
  hiddenColumns: string[],
) {
  if (!sortState) return false;
  if (columns.length === 0) return false;

  return (
    !columns.includes(sortState.field) ||
    hiddenColumns.includes(sortState.field)
  );
}

// Resolves table columns from rows and hidden-column settings.
export function resolvePreviewTableState(
  rows: PreviewRow[],
  hiddenColumns: string[],
): PreviewTableState {
  const columns = collectPreviewColumns(rows);
  const visibleColumns = filterPreviewVisibleColumns(columns, hiddenColumns);
  const tableColumns = resolvePreviewTableColumns(visibleColumns);

  return {
    columns,
    visibleColumns,
    tableColumns,
  };
}

// Determines whether preview export is currently safe to initiate/confirm,
// guaranteeing that the exported rows match the displayed count and filters.
export function resolvePreviewExportState({
  isCatalogueError,
  isCataloguePending,
  isDatasetMissing,
  isSearchPending,
  isPreviewPending,
  isPreviewFetching,
  isPlaceholderData,
  isPreviewError,
  rowCount,
}: {
  isCatalogueError: boolean;
  isCataloguePending: boolean;
  isDatasetMissing: boolean;
  isSearchPending: boolean;
  isPreviewPending: boolean;
  isPreviewFetching: boolean;
  isPlaceholderData: boolean;
  isPreviewError: boolean;
  rowCount: number | undefined;
}): { canExport: boolean; blockedReason: string | null } {
  if (isCatalogueError || isPreviewError) {
    return {
      canExport: false,
      blockedReason:
        "The current preview failed to load. Retry loading the data before exporting.",
    };
  }
  if (isDatasetMissing) {
    return {
      canExport: false,
      blockedReason: "This dataset is unavailable for export.",
    };
  }
  if (
    isCataloguePending ||
    isPreviewPending ||
    isSearchPending ||
    isPreviewFetching ||
    isPlaceholderData ||
    rowCount === undefined
  ) {
    return {
      canExport: false,
      blockedReason:
        "Updating results for the current filters… Export is available once the table finishes loading.",
    };
  }
  if (rowCount === 0) {
    return {
      canExport: false,
      blockedReason: "No matching rows to export.",
    };
  }
  return { canExport: true, blockedReason: null };
}

// Column-width heuristic by column type to reduce visual clipping.
export function resolveColumnWidth(column: string) {
  const normalized = column.toLowerCase();

  if (
    normalized === "id" ||
    normalized.endsWith("_id") ||
    normalized.endsWith("number")
  ) {
    return "10rem";
  }

  if (
    normalized.includes("date") ||
    normalized.endsWith("_at") ||
    normalized.endsWith("time")
  ) {
    return "14rem";
  }

  return "25rem";
}

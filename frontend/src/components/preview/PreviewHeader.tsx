import type { ReactNode } from "react";
import { Download } from "lucide-react";

import { Button } from "@/components/button";
import { ColumnVisibilityFilter } from "@/components/column-visibility-filter";
import { SearchBar } from "@/components/search-bar";
import { cn } from "@/lib/utils";

export type PreviewHeaderProps = {
  idPrefix: string;
  onSearchChange: (searchTerm: string) => void;
  onSearchPendingChange?: (isPending: boolean) => void;
  // Hidden when the dataset has no searchable columns.
  showSearch?: boolean;
  searchPlaceholder?: string;
  searchTitle?: string;
  columns: string[];
  hiddenColumns: string[];
  onHiddenColumnsChange: (
    nextHiddenColumns:
      | string[]
      | ((currentHiddenColumns: string[]) => string[]),
  ) => void;
  onExport: () => void;
  isExportPending: boolean;
  isExportDisabled?: boolean;
  exportDisabledReason?: string | null;
  // Compact status badge when filters/search/page are updating.
  isUpdating?: boolean;
  children?: ReactNode;
};

export function PreviewHeader({
  idPrefix,
  onSearchChange,
  onSearchPendingChange,
  showSearch = true,
  searchPlaceholder,
  searchTitle,
  columns,
  hiddenColumns,
  onHiddenColumnsChange,
  onExport,
  isExportPending,
  isExportDisabled = false,
  exportDisabledReason,
  isUpdating = false,
  children,
}: PreviewHeaderProps) {
  return (
    <section className="shrink-0 px-1">
      <div
        className={cn(
          "grid gap-3 overflow-visible pb-1 md:items-end",
          showSearch
            ? "md:grid-cols-[minmax(0,1fr)_auto_auto] xl:grid-cols-[minmax(0,1fr)_auto_auto_auto]"
            : "md:grid-cols-[minmax(0,1fr)_auto_auto]",
        )}
      >
        {/* Free area for optional item filters (source/date etc.). */}
        {children ? (
          <div
            className={cn(
              "flex min-w-0 flex-wrap items-end gap-3 xl:flex-nowrap",
              showSearch ? "md:col-span-3 xl:col-span-1" : "md:col-span-1",
            )}
          >
            {children}
          </div>
        ) : !showSearch ? (
          <div className="hidden md:block" aria-hidden="true" />
        ) : null}

        {/* Search is shown only when the dataset has searchable columns. */}
        {showSearch ? (
          <div className="min-w-0 self-end md:col-start-1 xl:col-start-auto">
            <SearchBar
              id={`${idPrefix}-search`}
              onSearchChange={onSearchChange}
              onPendingChange={onSearchPendingChange}
              placeholder={searchPlaceholder}
              title={searchTitle}
              expandable
            />
          </div>
        ) : null}

        <ColumnVisibilityFilter
          className="self-end"
          buttonClassName="h-11 min-h-11 w-full px-3.5 py-0 md:w-auto"
          columns={columns}
          hiddenColumns={hiddenColumns}
          onHiddenColumnsChange={onHiddenColumnsChange}
        />

        <div className="flex items-end gap-2 self-end">
          <span
            role="status"
            aria-live="polite"
            className={cn(
              "pb-3 text-xs whitespace-nowrap text-(--color-secondary-muted)",
              !isUpdating && "sr-only",
            )}
          >
            {isUpdating ? "Updating…" : ""}
          </span>
          <div
            className="w-full md:w-auto"
            title={
              isExportDisabled && exportDisabledReason
                ? exportDisabledReason
                : "Export matching rows"
            }
          >
            <Button
              text={isExportPending ? "Exporting..." : "Export"}
              icon={<Download />}
              fullWidth={false}
              className="h-11 min-h-11 w-full px-3.5 py-0 md:w-auto"
              aria-describedby={
                isExportDisabled && exportDisabledReason
                  ? `${idPrefix}-export-reason`
                  : undefined
              }
              onClick={() => onExport()}
              disabled={isExportPending || isExportDisabled}
            />
            {isExportDisabled && exportDisabledReason ? (
              <span id={`${idPrefix}-export-reason`} className="sr-only">
                {exportDisabledReason}
              </span>
            ) : null}
          </div>
        </div>
      </div>
    </section>
  );
}

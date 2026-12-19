import { InlineErrorAlert } from "@/components/inline-error-alert";
import {
  SourceSelectFilter,
  type SourceSelectOption,
} from "@/components/source-select-filter";
import { StartEndDateFilter } from "@/components/start-end-datefilter";

export type OverviewDateRange = {
  minDate?: string;
  maxDate?: string;
};

export type OverviewFiltersProps = {
  idPrefix: string;
  sourceFilterLabel: string;
  allSourcesOptionLabel: string;
  sourceOptions: SourceSelectOption[];
  selectedSourceId: string;
  onSourceChange: (value: string) => void;
  startDate: string;
  endDate: string;
  onStartDateChange: (value: string) => void;
  onEndDateChange: (value: string) => void;
  isSourceListPending?: boolean;
  sourceListError?: string | null;
  onRetrySourceList?: () => void;
  isSourceListRetrying?: boolean;
  dateRange?: OverviewDateRange;
};

// row of filters shared: source + interval of dates.
export function OverviewFilters({
  idPrefix,
  sourceFilterLabel,
  allSourcesOptionLabel,
  sourceOptions,
  selectedSourceId,
  onSourceChange,
  startDate,
  endDate,
  onStartDateChange,
  onEndDateChange,
  isSourceListPending = false,
  sourceListError = null,
  onRetrySourceList,
  isSourceListRetrying = false,
  dateRange,
}: OverviewFiltersProps) {
  return (
    <div className="grid gap-3 border-b-2 border-(--color-secondary-soft) p-4 md:grid-cols-2 xl:grid-cols-[2fr_minmax(0,2fr)]">
      <div className="min-w-0 space-y-1">
        <SourceSelectFilter
          id={`${idPrefix}-source`}
          label={sourceFilterLabel}
          value={selectedSourceId}
          onChange={onSourceChange}
          options={sourceOptions}
          allOptionLabel={allSourcesOptionLabel}
          isOptionsPending={isSourceListPending}
          wrapperClassName="min-w-0"
        />
        {sourceListError ? (
          <InlineErrorAlert
            variant="inline"
            message={sourceListError}
            onRetry={onRetrySourceList}
            isRetrying={isSourceListRetrying}
          />
        ) : null}
      </div>

      <StartEndDateFilter
        idPrefix={idPrefix}
        startDate={startDate}
        endDate={endDate}
        onStartDateChange={onStartDateChange}
        onEndDateChange={onEndDateChange}
        startLabel="Start date"
        endLabel="End date"
        dateRange={dateRange}
      />
    </div>
  );
}

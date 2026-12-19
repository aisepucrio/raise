import { InlineErrorAlert } from "@/components/inline-error-alert";
import { LineChart, type LineSeries } from "@/components/line-chart";

const OVERVIEW_CHART_COLORS = [
  "var(--color-indigo)",
  "var(--color-teal)",
  "var(--color-amber)",
  "var(--color-secondary)",
  "var(--color-rose)",
  "var(--color-secondary-strong)",
  "var(--color-secondary-muted)",
];

export type OverviewChartSectionProps = {
  title: string;
  data: LineSeries[];
  loading: boolean;
  error: string | null;
  onRetry?: () => void;
  isRetrying?: boolean;
  emptyMessage: string;
};

// Main chart block with default spacing and states. When one platform fails
// while another's series loaded, the chart stays visible under an inline
// error banner with Retry.
export function OverviewChartSection({
  title,
  data,
  loading,
  error,
  onRetry,
  isRetrying = false,
  emptyMessage,
}: OverviewChartSectionProps) {
  const hasPartialData = Boolean(error) && data.length > 0;

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-auto p-2 sm:p-3">
      {error ? (
        <InlineErrorAlert
          className="shrink-0"
          message={
            <>
              {error}
              {hasPartialData ? " Showing available series." : ""}
            </>
          }
          onRetry={onRetry}
          isRetrying={isRetrying}
        />
      ) : null}
      {!error || hasPartialData ? (
        <LineChart
          title={title}
          data={data}
          loading={loading && !hasPartialData}
          yLabel="Items"
          height={430}
          emptyMessage={emptyMessage}
          colors={OVERVIEW_CHART_COLORS}
        />
      ) : null}
    </div>
  );
}

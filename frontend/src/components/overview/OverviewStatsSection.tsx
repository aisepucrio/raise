import { InfoBoxGrid, type InfoBoxGridItem } from "@/components/info-box";
import { InlineErrorAlert } from "@/components/inline-error-alert";
import { getOverviewSidebarGridRowsStyle } from "@/sources/shared/OverviewShared";

export type OverviewStatsSectionProps = {
  items: InfoBoxGridItem[];
  error?: string | null;
  onRetry?: () => void;
  isRetrying?: boolean;
};

// Sidebar with metric cards distributed across available height.
export function OverviewStatsSection({
  items,
  error = null,
  onRetry,
  isRetrying = false,
}: OverviewStatsSectionProps) {
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden p-4">
      {error ? (
        <InlineErrorAlert
          variant="compact"
          className="shrink-0"
          message={error}
          onRetry={onRetry}
          isRetrying={isRetrying}
        />
      ) : null}
      <div className="min-h-0 flex-1 overflow-hidden">
        <InfoBoxGrid
          items={items}
          style={getOverviewSidebarGridRowsStyle(items.length)}
          className="h-full min-h-0 grid-cols-1 p-0 sm:grid-cols-1 xl:grid-cols-1 [&_article]:min-h-0"
        />
      </div>
    </div>
  );
}

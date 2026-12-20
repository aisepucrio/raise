import type { ReactNode } from "react";
import { RefreshCw } from "lucide-react";

import { Button } from "@/components/button";
import { cn } from "@/lib/utils";

export type InlineErrorAlertProps = {
  message: ReactNode;
  onRetry?: () => void;
  isRetrying?: boolean;
  // "banner" for section/table alerts, "compact" for sidebar/modal alerts,
  // "inline" for borderless field-level errors.
  variant?: "banner" | "compact" | "inline";
  className?: string;
};

export function InlineErrorAlert({
  message,
  onRetry,
  isRetrying = false,
  variant = "banner",
  className,
}: InlineErrorAlertProps) {
  const isCompact = variant === "compact";
  const isInline = variant === "inline";

  return (
    <div
      role="alert"
      className={cn(
        "flex flex-wrap items-center gap-2 text-(--color-red)",
        isInline
          ? "text-xs"
          : cn(
              "justify-between rounded-lg border border-(--color-red)",
              isCompact ? "p-2.5 text-xs" : "p-3 text-sm",
            ),
        className,
      )}
    >
      <span>{message}</span>
      {onRetry ? (
        <Button
          fullWidth={false}
          size={isInline || isCompact ? "sm" : undefined}
          className={
            isInline
              ? "min-h-6 px-2 py-0 text-xs"
              : isCompact
                ? "min-h-7 px-2.5 py-0.5 text-xs"
                : "min-h-8.5 px-3 py-1"
          }
          text="Retry"
          icon={
            <RefreshCw
              className={isInline || isCompact ? "size-3" : undefined}
            />
          }
          disabled={isRetrying}
          onClick={onRetry}
        />
      ) : null}
    </div>
  );
}

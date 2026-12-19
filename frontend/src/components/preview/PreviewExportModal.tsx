import { Button } from "@/components/button";
import { WarningBox } from "@/components/warning-box";
import { ModalShell } from "../modal-shell/modalShell";

export type ExportFormat = "json" | "csv";

type ExportFormatModalProps = {
  open: boolean;
  selectedFormat: ExportFormat;
  onChangeFormat: (format: ExportFormat) => void;
  onClose: () => void;
  onConfirm: () => void;
  isPending?: boolean;
  // Set when the underlying query is updating, failed, or empty; blocks
  // confirmation so the exported rows always match the shown count/filters.
  blockedReason?: string | null;
  // When given, the dialog says what the export contains: the number of
  // matching rows and the filters applied (e.g. "Search: fix").
  rowCount?: number;
  appliedFilters?: string[];
};

export function PreviewExportModal({
  open,
  selectedFormat,
  onChangeFormat,
  onClose,
  onConfirm,
  isPending = false,
  blockedReason = null,
  rowCount,
  appliedFilters,
}: ExportFormatModalProps) {
  if (!open) return null;

  return (
    <ModalShell open={open} onClose={onClose} title="Export format">
      <div className="space-y-4">
        {blockedReason ? (
          <WarningBox variant="warning" text={blockedReason} />
        ) : appliedFilters ? (
          <div className="space-y-2 rounded-lg border border-(--color-secondary-soft) p-3 text-sm text-(--color-secondary)">
            <p>
              {rowCount === undefined
                ? "Exports every matching row"
                : `Exports all ${rowCount.toLocaleString("en-US")} matching row${rowCount === 1 ? "" : "s"}`}
              {appliedFilters.length > 0
                ? ", with the current filters:"
                : ". No filters are applied."}
            </p>
            {appliedFilters.length > 0 ? (
              <ul className="list-disc space-y-0.5 pl-5">
                {appliedFilters.map((filter) => (
                  <li key={filter} className="wrap-break-word">
                    {filter}
                  </li>
                ))}
              </ul>
            ) : null}
            <p className="text-xs text-(--color-secondary-muted)">
              Every column is exported, including hidden ones.
            </p>
          </div>
        ) : null}

        {/* Format options */}
        <div className="space-y-3">
          <label className="flex cursor-pointer items-center gap-2 text-sm text-(--color-secondary)">
            <input
              type="radio"
              name="export-format"
              value="json"
              checked={selectedFormat === "json"}
              onChange={() => onChangeFormat("json")}
              disabled={isPending || Boolean(blockedReason)}
              className="accent-(--color-secondary)"
            />
            JSON
          </label>

          <label className="flex cursor-pointer items-center gap-2 text-sm text-(--color-secondary)">
            <input
              type="radio"
              name="export-format"
              value="csv"
              checked={selectedFormat === "csv"}
              onChange={() => onChangeFormat("csv")}
              disabled={isPending || Boolean(blockedReason)}
              className="accent-(--color-secondary)"
            />
            CSV
          </label>
        </div>

        {/* Footer actions */}
        <div className="flex justify-between gap-2 pt-2">
          <Button text="Cancel" onClick={onClose} className="w-[48%] px-4" />

          <Button
            text={isPending ? "Exporting..." : "Confirm"}
            onClick={onConfirm}
            disabled={isPending || Boolean(blockedReason)}
            className="w-[48%] px-4"
          />
        </div>
      </div>
    </ModalShell>
  );
}

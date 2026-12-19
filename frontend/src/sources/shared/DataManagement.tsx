import { useRef, useState, type FormEvent } from "react";
import { Trash2 } from "lucide-react";

import { Button } from "@/components/button";
import { FormatDateItem } from "@/components/format-date-item";
import { FormInput } from "@/components/form";
import { ModalShell } from "@/components/modal-shell";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/table";
import { WarningBox } from "@/components/warning-box";
import type { DataPart } from "@/data";

// Shared pieces of the entities pages (repositories, Jira projects), where
// admins see what was mined, part by part, and remove it.

export const formatCount = new Intl.NumberFormat("en-US").format;

export const PLATFORM_LABELS: Record<string, string> = {
  git: "Git",
  github: "GitHub",
  gitlab: "GitLab",
  jira: "Jira",
};

export function platformLabel(platform: string) {
  return PLATFORM_LABELS[platform] ?? platform;
}

// "Remove X (n) from Y? …" for window.confirm before removing one part.
export function confirmRemovePart(
  part: DataPart,
  entityName: string,
  sharedWith: string,
) {
  const kept =
    part.shared_count > 0
      ? ` ${formatCount(part.shared_count)} that ${sharedWith} also contain will be kept for them.`
      : "";
  return window.confirm(
    `Remove ${platformLabel(part.platform)} "${part.label}" (${formatCount(part.item_count)}) ` +
      `from ${entityName}?${kept} This can't be undone; collect again to restore it.`,
  );
}

export type DataPartsTableProps = {
  parts: readonly DataPart[];
  // Names the entity in the remove buttons' accessible labels.
  entityName: string;
  // Explains `shared_count`, as the tooltip of "n shared".
  sharedTitle: string;
  // Shows each part's platform beside its label (repositories combine git
  // and forges).
  showPlatform?: boolean;
  isRemovePending: boolean;
  onRemove: (part: DataPart) => void;
};

// Each part with its item count, shared count, last collection and a
// remove button.
export function DataPartsTable({
  parts,
  entityName,
  sharedTitle,
  showPlatform = false,
  isRemovePending,
  onRemove,
}: DataPartsTableProps) {
  return (
    <div className="overflow-auto rounded-xl border-2 border-(--color-secondary-soft) p-2">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Data</TableHead>
            <TableHead className="text-right">Items</TableHead>
            <TableHead>Last collected</TableHead>
            <TableHead className="text-right">Remove</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {parts.map((part) => (
            <TableRow key={`${part.platform}/${part.key}`}>
              <TableCell className="max-w-96 whitespace-normal">
                <span className="font-semibold">{part.label}</span>
                {showPlatform ? (
                  <>
                    {" "}
                    <span className="text-xs text-(--color-secondary-muted)">
                      {platformLabel(part.platform)}
                    </span>
                  </>
                ) : null}
                <span className="block text-xs text-(--color-secondary-muted)">
                  {part.description}
                </span>
              </TableCell>
              <TableCell className="text-right whitespace-nowrap">
                {formatCount(part.item_count)}
                {part.shared_count > 0 ? (
                  <span
                    className="block text-xs text-(--color-secondary-muted)"
                    title={sharedTitle}
                  >
                    {formatCount(part.shared_count)} shared
                  </span>
                ) : null}
              </TableCell>
              <TableCell>
                {part.last_mined_at ? (
                  <FormatDateItem value={part.last_mined_at} />
                ) : (
                  "-"
                )}
              </TableCell>
              <TableCell className="text-right">
                <Button
                  fullWidth={false}
                  className="w-9 min-h-8.5 px-0 py-0"
                  icon={<Trash2 />}
                  aria-label={`Remove ${part.label} from ${entityName}`}
                  title={part.item_count > 0 ? "Remove" : "Nothing collected"}
                  disabled={part.item_count === 0 || isRemovePending}
                  onClick={() => onRemove(part)}
                />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

export type TypedDeleteModalProps = {
  open: boolean;
  title: string;
  subtitle?: string;
  // What will be deleted, in words.
  warning: string;
  // The text the admin types to confirm (a path, a project key, a host).
  confirmValue: string;
  inputId: string;
  submitText: string;
  isPending: boolean;
  // Shown under the input, e.g. a 409 while jobs run.
  error: string | null;
  // Set when deleting isn't possible yet (e.g. what it would delete is
  // still unknown): shown instead of the warning, and the submit is off.
  blockedReason?: string | null;
  // Resolves when deleted; the modal then closes. Rejections leave it open,
  // with `error` set by the caller.
  onConfirm: () => Promise<void>;
  onClose: () => void;
};

// Deleting shared data can't be undone, so the admin types the entity's
// name to confirm.
export function TypedDeleteModal({
  open,
  title,
  subtitle,
  warning,
  confirmValue,
  inputId,
  submitText,
  isPending,
  error,
  blockedReason,
  onConfirm,
  onClose,
}: TypedDeleteModalProps) {
  const [typed, setTyped] = useState("");
  const inputRef = useRef<HTMLInputElement | null>(null);

  function close() {
    setTyped("");
    onClose();
  }

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (typed !== confirmValue || blockedReason) return;
    try {
      await onConfirm();
      setTyped("");
    } catch {
      // The caller shows the error.
    }
  }

  return (
    <ModalShell
      open={open}
      onClose={close}
      title={title}
      subtitle={subtitle}
      initialFocusRef={inputRef}
    >
      <form className="space-y-4" onSubmit={(event) => void handleSubmit(event)}>
        <WarningBox
          variant={blockedReason ? "warning" : "error"}
          text={blockedReason ?? warning}
        />
        <FormInput
          ref={inputRef}
          id={inputId}
          label={`Type ${confirmValue} to confirm`}
          autoComplete="off"
          value={typed}
          onChange={(event) => setTyped(event.target.value)}
        />
        {error ? (
          <p role="alert" className="text-sm text-(--color-red)">
            {error}
          </p>
        ) : null}
        <div className="flex justify-end gap-2">
          <Button fullWidth={false} text="Cancel" onClick={close} />
          <Button
            type="submit"
            fullWidth={false}
            text={isPending ? "Deleting…" : submitText}
            icon={<Trash2 />}
            disabled={typed !== confirmValue || isPending || Boolean(blockedReason)}
          />
        </div>
      </form>
    </ModalShell>
  );
}

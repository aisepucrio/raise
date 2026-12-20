import {
  type KeyboardEvent,
  type ReactNode,
  useId,
  useLayoutEffect,
  useRef,
} from "react";
import { X } from "lucide-react";

export type ModalShellProps = {
  open: boolean;
  onClose: () => void;
  title: string;
  subtitle?: string;
  initialFocusRef?: { current: HTMLElement | null };
  // "lg" for long content such as logs; it scrolls inside the dialog.
  size?: "md" | "lg";
  // When false, Escape, backdrop clicks and the close button are ignored
  // (e.g. while a destructive mutation is in flight).
  dismissible?: boolean;
  children: ReactNode;
};

// Keep Tab at the edges of the dialog from moving to the browser toolbar.
function wrapTab(event: KeyboardEvent<HTMLDialogElement>) {
  if (event.key !== "Tab" || event.defaultPrevented) return;
  const dialog = event.currentTarget;
  const controls = Array.from(
    dialog.querySelectorAll<HTMLElement>(
      "button, input, select, textarea, a[href], [tabindex]",
    ),
  ).filter(
    (el) =>
      el.tabIndex >= 0 &&
      !el.matches(":disabled") &&
      el.getClientRects().length,
  );
  const first = controls[0];
  const last = controls[controls.length - 1];
  if (
    event.target === dialog ||
    event.target === (event.shiftKey ? first : last)
  ) {
    event.preventDefault();
    (event.shiftKey ? last : first)?.focus();
  }
}

export function ModalShell({
  open,
  onClose,
  title,
  subtitle,
  initialFocusRef,
  size = "md",
  dismissible = true,
  children,
}: ModalShellProps) {
  const titleId = useId();
  const dialogRef = useRef<HTMLDialogElement>(null);

  // Native modal dialogs make the page behind them inert and restore focus
  // on close. A pending submission must not close and reopen the dialog.
  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    if (!open || !dialog) return;
    if (!dialog.open) dialog.showModal();
    initialFocusRef?.current?.focus();
    return () => {
      if (dialog.open) dialog.close();
    };
  }, [open, initialFocusRef]);

  // Disabling the focused submit button can leave focus on the document.
  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    if (dialog && !dialog.contains(document.activeElement)) dialog.focus();
  }, [open, dismissible]);

  if (!open) return null;

  return (
    <dialog
      ref={dialogRef}
      tabIndex={-1}
      aria-labelledby={titleId}
      className="fixed inset-0 m-auto h-dvh max-h-none w-full max-w-none bg-transparent p-4 text-inherit outline-none backdrop:bg-black/45 open:grid open:place-items-center"
      onKeyDown={wrapTab}
      onCancel={(event) => {
        event.preventDefault();
        if (dismissible) onClose();
      }}
      onMouseDown={(event) => {
        if (dismissible && event.target === event.currentTarget) onClose();
      }}
    >
      <div
        className={
          size === "lg"
            ? "flex max-h-[85dvh] w-full max-w-3xl flex-col rounded-xl border-2 border-(--color-secondary-soft) bg-(--color-primary) p-4 shadow-lg outline-none"
            : "flex max-h-[85dvh] w-full max-w-md flex-col rounded-xl border-2 border-(--color-secondary-soft) bg-(--color-primary) p-4 shadow-lg outline-none"
        }
      >
        <div className="mb-3 flex shrink-0 items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <h2
              id={titleId}
              className="text-base font-semibold wrap-break-word text-(--color-secondary)"
            >
              {title}
            </h2>
            {subtitle ? (
              <p className="text-sm wrap-break-word text-(--color-secondary-muted)">
                {subtitle}
              </p>
            ) : null}
          </div>

          <button
            type="button"
            disabled={!dismissible}
            onClick={onClose}
            aria-label="Close dialog"
            className="inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-(--color-secondary-soft) text-(--color-secondary) hover:bg-(--color-secondary-subtle) disabled:cursor-not-allowed disabled:opacity-50"
          >
            <X className="size-4" />
          </button>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto">{children}</div>
      </div>
    </dialog>
  );
}

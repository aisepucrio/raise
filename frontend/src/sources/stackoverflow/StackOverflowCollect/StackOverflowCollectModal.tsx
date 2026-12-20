import { useRef, useState } from "react";

import { CollectFormModal } from "@/components/collect";
import { FormInput } from "@/components/form";
import { InlineErrorAlert } from "@/components/inline-error-alert";
import { SelectionButton } from "@/components/selection-button";
import { parseStackOverflowTagsInput } from "./stackoverflowCollectParameters";

type StackOverflowCollectModalProps = {
  open: boolean;
  tags: readonly string[];
  // Tags Raise already has, to pick without typing.
  knownTags: readonly string[];
  isKnownTagsLoading?: boolean;
  knownTagsError?: string | null;
  isRetryingKnownTags?: boolean;
  onRetryKnownTags?: () => void;
  onClose: () => void;
  onAddTags: (tags: string[]) => void;
};

// Adds tags by name (several at once, separated by commas or spaces) or by a
// Stack Overflow tag URL.
export default function StackOverflowCollectModal({
  open,
  tags,
  knownTags,
  isKnownTagsLoading = false,
  knownTagsError = null,
  isRetryingKnownTags = false,
  onRetryKnownTags,
  onClose,
  onAddTags,
}: StackOverflowCollectModalProps) {
  const inputRef = useRef<HTMLInputElement | null>(null);
  const [input, setInput] = useState("");
  const [error, setError] = useState<string | null>(null);
  const pickable = knownTags.filter((tag) => !tags.includes(tag));

  // Clears the draft when the modal closes (adjusting state during render,
  // not in an effect, avoids an extra render with the stale draft).
  const [wasOpen, setWasOpen] = useState(open);
  if (open !== wasOpen) {
    setWasOpen(open);
    if (!open) {
      setInput("");
      setError(null);
    }
  }

  function add(newTags: string[]) {
    const fresh = newTags.filter((tag) => !tags.includes(tag));
    if (fresh.length === 0) {
      setError(
        newTags.length === 1 ? "Tag already added." : "Tags already added.",
      );
      return;
    }
    onAddTags(fresh);
    setError(null);
    onClose();
  }

  function handleConfirm() {
    const { tags: parsed, invalid } = parseStackOverflowTagsInput(input);
    if (invalid.length > 0) {
      setError(
        `${invalid.map((tag) => `"${tag}"`).join(", ")} ${invalid.length === 1 ? "isn't a tag" : "aren't tags"}: use lower-case letters, digits and + # . - (at most 35 characters).`,
      );
      return;
    }
    if (parsed.length === 0) {
      setError("Type a tag (e.g. go) or paste a Stack Overflow tag URL.");
      return;
    }
    add(parsed);
  }

  return (
    <CollectFormModal
      open={open}
      onClose={onClose}
      title="Add tags"
      subtitle="Type one or more tags, separated by commas or spaces, or paste a Stack Overflow tag URL."
      initialFocusRef={inputRef}
      onConfirm={handleConfirm}
    >
      <FormInput
        id="stackoverflow-collect-tag-input"
        ref={inputRef}
        label="Tags"
        value={input}
        onChange={(event) => {
          setInput(event.target.value);
          if (error) setError(null);
        }}
        placeholder="go, rust or https://stackoverflow.com/questions/tagged/go"
        error={error ?? undefined}
      />

      <div className="mt-4 space-y-2">
        <p className="text-xs font-semibold text-(--color-secondary)">
          Or pick a tag already in Raise
        </p>

        {isKnownTagsLoading ? (
          <p
            role="status"
            aria-live="polite"
            className="text-xs text-(--color-secondary-muted)"
          >
            Loading known tags…
          </p>
        ) : knownTagsError ? (
          <InlineErrorAlert
            variant="compact"
            message={`${knownTagsError} You can still type tags above.`}
            onRetry={onRetryKnownTags}
            isRetrying={isRetryingKnownTags}
          />
        ) : knownTags.length === 0 ? (
          <p className="text-xs text-(--color-secondary-muted)">
            No tags in Raise yet.
          </p>
        ) : pickable.length === 0 ? (
          <p className="text-xs text-(--color-secondary-muted)">
            All tags already in Raise have been added.
          </p>
        ) : (
          <div className="flex max-h-40 flex-wrap gap-2 overflow-auto">
            {pickable.map((tag) => (
              <SelectionButton
                key={tag}
                size="sm"
                fullWidth={false}
                pressed={false}
                text={tag}
                onPressedChange={() => add([tag])}
              />
            ))}
          </div>
        )}
      </div>
    </CollectFormModal>
  );
}

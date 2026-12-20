import { useRef, useState } from "react";

import { CollectFormModal } from "@/components/collect";
import { FormInput } from "@/components/form";
import { InlineErrorAlert } from "@/components/inline-error-alert";
import { SelectionButton } from "@/components/selection-button";
import { getQueryErrorMessage, useRepositoriesQuery } from "@/data";
import { parseGithubRepositoryInput } from "@/sources/shared/parseCollectUrl";
import { containsItemIgnoreCase } from "@/sources/shared/CollectShared";

type GithubCollectModalProps = {
  open: boolean;
  repositories: readonly string[];
  onClose: () => void;
  onAddRepository: (repository: string) => void;
};

export default function GithubCollectModal({
  open,
  repositories,
  onClose,
  onAddRepository,
}: GithubCollectModalProps) {
  const addRepositoryInputRef = useRef<HTMLInputElement | null>(null);
  // Repositories Raise already knows, to refresh them without typing.
  const repositoriesQuery = useRepositoriesQuery();
  const allKnownGithubRepositories = (repositoriesQuery.data ?? [])
    .filter((repository) => repository.host === "github.com")
    .map((repository) => repository.path);
  const knownRepositories = allKnownGithubRepositories.filter(
    (path) => !containsItemIgnoreCase(repositories, path),
  );
  const [repositoryInput, setRepositoryInput] = useState("");
  const [addRepositoryError, setAddRepositoryError] = useState<string | null>(
    null,
  );

  // Clears the draft when the modal closes (adjusting state during render,
  // not in an effect, avoids an extra render with the stale draft).
  const [wasOpen, setWasOpen] = useState(open);
  if (open !== wasOpen) {
    setWasOpen(open);
    if (!open) {
      setRepositoryInput("");
      setAddRepositoryError(null);
    }
  }

  function handleConfirmAddRepository() {
    if (!repositoryInput.trim()) {
      setAddRepositoryError("Type a repository in the format owner/repo.");
      return;
    }

    const normalizedRepository = parseGithubRepositoryInput(repositoryInput);

    if (!normalizedRepository) {
      setAddRepositoryError(
        "Invalid format. Use owner/repo or paste a github.com URL.",
      );
      return;
    }

    if (containsItemIgnoreCase(repositories, normalizedRepository)) {
      setAddRepositoryError("Repository already added.");
      return;
    }

    onAddRepository(normalizedRepository);
    setAddRepositoryError(null);
    onClose();
  }

  return (
    <CollectFormModal
      open={open}
      onClose={onClose}
      title="Add repository"
      subtitle="Use owner/repo or paste a GitHub URL."
      initialFocusRef={addRepositoryInputRef}
      onConfirm={handleConfirmAddRepository}
    >
      <FormInput
        id="github-collect-repository-input"
        ref={addRepositoryInputRef}
        label="Repository"
        value={repositoryInput}
        onChange={(event) => {
          setRepositoryInput(event.target.value);
          if (addRepositoryError) setAddRepositoryError(null);
        }}
        placeholder="owner/repo or paste a GitHub URL"
        error={addRepositoryError ?? undefined}
      />

      <div className="mt-4 space-y-2">
        <p className="text-xs font-semibold text-(--color-secondary)">
          Or pick one already in Raise
        </p>

        {repositoriesQuery.isPending ? (
          <p
            role="status"
            aria-live="polite"
            className="text-xs text-(--color-secondary-muted)"
          >
            Loading known repositories…
          </p>
        ) : repositoriesQuery.isError ? (
          <InlineErrorAlert
            variant="compact"
            message={`${getQueryErrorMessage(
              repositoriesQuery.error,
              "Couldn't load repositories already in Raise.",
            )} You can still type or paste one above.`}
            onRetry={() => void repositoriesQuery.refetch()}
            isRetrying={repositoriesQuery.isFetching}
          />
        ) : allKnownGithubRepositories.length === 0 ? (
          <p className="text-xs text-(--color-secondary-muted)">
            No GitHub repositories in Raise yet.
          </p>
        ) : knownRepositories.length === 0 ? (
          <p className="text-xs text-(--color-secondary-muted)">
            All GitHub repositories already in Raise have been added.
          </p>
        ) : (
          <div className="flex max-h-40 flex-wrap gap-2 overflow-auto">
            {knownRepositories.map((path) => (
              <SelectionButton
                key={path}
                size="sm"
                fullWidth={false}
                pressed={false}
                text={path}
                onPressedChange={() => {
                  onAddRepository(path);
                  onClose();
                }}
              />
            ))}
          </div>
        )}
      </div>
    </CollectFormModal>
  );
}

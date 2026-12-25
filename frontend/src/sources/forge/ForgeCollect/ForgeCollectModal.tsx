import { useRef, useState } from "react";

import { CollectFormModal } from "@/components/collect";
import { FormInput } from "@/components/form";
import { InlineErrorAlert } from "@/components/inline-error-alert";
import { SelectionButton } from "@/components/selection-button";
import { getQueryErrorMessage, useRepositoriesQuery } from "@/data";
import { forges, type ForgeId } from "../forges";
import {
  isSameRepository,
  parseRepositoryInput,
  repositoryLabel,
  type RepositoryRef,
} from "../parseRepositoryInput";
import { useForgeHosts } from "../useForgeHosts";

type ForgeCollectModalProps = {
  open: boolean;
  // The forge being collected from. Bare paths are read as its repositories;
  // a URL can name one on another forge, which the page then switches to.
  forge: ForgeId;
  repositories: readonly RepositoryRef[];
  onClose: () => void;
  onAddRepository: (repository: RepositoryRef) => void;
};

export default function ForgeCollectModal({
  open,
  forge,
  repositories,
  onClose,
  onAddRepository,
}: ForgeCollectModalProps) {
  const { label: forgeLabel, pathFormat } = forges[forge];
  const hosts = useForgeHosts();
  const addRepositoryInputRef = useRef<HTMLInputElement | null>(null);
  // Repositories Raise already knows, to refresh them without typing.
  const repositoriesQuery = useRepositoriesQuery();
  const allKnownRepositories = (repositoriesQuery.data ?? [])
    .filter(({ host }) => hosts[forge].includes(host))
    .map(({ host, path }): RepositoryRef => ({ forge, host, path }));
  const isAdded = (repository: RepositoryRef) =>
    repositories.some((added) => isSameRepository(added, repository));
  const knownRepositories = allKnownRepositories.filter((r) => !isAdded(r));
  const [repositoryInput, setRepositoryInput] = useState("");
  const [addRepositoryError, setAddRepositoryError] = useState<string | null>(
    null,
  );

  // The repository typed so far, to announce a switch to its forge.
  const typedRepository = parseRepositoryInput(repositoryInput, forge, hosts);
  const typedForge = typedRepository && forges[typedRepository.forge];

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
      setAddRepositoryError(
        `Paste a repository's URL, or type it as ${pathFormat}.`,
      );
      return;
    }

    if (!typedRepository) {
      setAddRepositoryError(
        `Not a repository Raise can read. Use ${pathFormat}, or paste a URL on ${[...hosts.github, ...hosts.gitlab].join(", ")}.`,
      );
      return;
    }

    if (isAdded(typedRepository)) {
      setAddRepositoryError("Repository already added.");
      return;
    }

    onAddRepository(typedRepository);
    setAddRepositoryError(null);
    onClose();
  }

  return (
    <CollectFormModal
      open={open}
      onClose={onClose}
      title="Add repository"
      subtitle={`Paste a GitHub or GitLab URL, or use ${pathFormat} for ${forgeLabel}.`}
      initialFocusRef={addRepositoryInputRef}
      onConfirm={handleConfirmAddRepository}
    >
      <FormInput
        id="forge-collect-repository-input"
        ref={addRepositoryInputRef}
        label="Repository"
        value={repositoryInput}
        onChange={(event) => {
          setRepositoryInput(event.target.value);
          if (addRepositoryError) setAddRepositoryError(null);
        }}
        placeholder={`${pathFormat} or a repository URL`}
        error={addRepositoryError ?? undefined}
      />
      <p
        role="status"
        aria-live="polite"
        className="mt-1 min-h-4 text-xs text-(--color-secondary-muted)"
      >
        {typedForge && typedForge.id !== forge
          ? `This is a ${typedForge.label} repository: adding it switches to the ${typedForge.label} options.`
          : null}
      </p>

      <div className="mt-3 space-y-2">
        <p className="text-xs font-semibold text-(--color-secondary)">
          Or pick a {forgeLabel} one already in Raise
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
        ) : allKnownRepositories.length === 0 ? (
          <p className="text-xs text-(--color-secondary-muted)">
            No {forgeLabel} repositories in Raise yet.
          </p>
        ) : knownRepositories.length === 0 ? (
          <p className="text-xs text-(--color-secondary-muted)">
            All {forgeLabel} repositories already in Raise have been added.
          </p>
        ) : (
          <div className="flex max-h-40 flex-wrap gap-2 overflow-auto">
            {knownRepositories.map((repository) => (
              <SelectionButton
                key={repositoryLabel(repository, hosts)}
                size="sm"
                fullWidth={false}
                pressed={false}
                text={repositoryLabel(repository, hosts)}
                onPressedChange={() => {
                  onAddRepository(repository);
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

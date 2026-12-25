import { useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { ExternalLink, Trash2 } from "lucide-react";

import { Button } from "@/components/button";
import { FormatDateItem } from "@/components/format-date-item";
import { FormInput } from "@/components/form";
import { InlineErrorAlert } from "@/components/inline-error-alert";
import { Loader } from "@/components/loader";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/table";
import { toast } from "@/components/toast";
import {
  getQueryErrorMessage,
  useDeleteRepositoryMutation,
  useRemoveRepositoryDataMutation,
  useRepositoriesQuery,
  useRepositoryDataQuery,
  type DataPart,
  type Repository,
  type RepositoryData,
} from "@/data";
import {
  DataPartsTable,
  TypedDeleteModal,
  confirmRemovePart,
  formatCount,
  resolveDestructiveBlockReason,
} from "@/sources/shared/DataManagement";
import { platformLabel } from "@/sources";
import { forgeOfHost, forges, type ForgeId } from "./forges";
import { useForgeHosts } from "./useForgeHosts";

// A forge's entities page (/entities?source=github): its registered
// repositories and what was mined for each (backend README,
// Managing repositories). Admins remove a repository with everything mined
// for it, or one part of its data. Commits are shared between forks, so
// items another repository also contains are kept for it.
export function ForgeRepositories({ forge }: { forge: ForgeId }) {
  const { label: forgeLabel } = forges[forge];
  const hosts = useForgeHosts();
  const [searchParams, setSearchParams] = useSearchParams();
  const [filter, setFilter] = useState("");
  const repositoriesQuery = useRepositoriesQuery();

  // The selected repository lives in the URL, so it survives reloads.
  const urlId = Number(searchParams.get("repository")) || null;
  function select(id: number | null) {
    setSearchParams(
      (current) => {
        const next = new URLSearchParams(current);
        if (id === null) next.delete("repository");
        else next.set("repository", String(id));
        return next;
      },
      { replace: true },
    );
  }

  const hasList = repositoriesQuery.data !== undefined;
  const isPending = !hasList && repositoriesQuery.isPending;
  const loadError = repositoriesQuery.error;

  const forgeRepositories = useMemo(
    () =>
      (repositoriesQuery.data ?? []).filter(
        (r) => forgeOfHost(r.host, hosts) === forge,
      ),
    [repositoriesQuery.data, hosts, forge],
  );
  const repositories = useMemo(() => {
    const term = filter.trim().toLowerCase();
    return term
      ? forgeRepositories.filter((r) => r.url.toLowerCase().includes(term))
      : forgeRepositories;
  }, [forgeRepositories, filter]);
  // Switching the source keeps the URL's repository, which isn't this
  // forge's: nothing is selected then.
  const selectedId =
    hasList && !forgeRepositories.some((r) => r.id === urlId) ? null : urlId;

  return (
    <section className="flex min-h-0 flex-col gap-4">
      <div className="grid min-h-0 gap-4 xl:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
        <section className="space-y-2" aria-label="Repository list">
          <div className="flex items-end justify-between gap-2">
            <FormInput
              id="repositories-filter"
              label="Filter"
              placeholder={`${forges[forge].pathFormat} or host`}
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
              wrapperClassName="min-w-0 flex-1"
            />
            {hasList && repositoriesQuery.isFetching && !loadError ? (
              <span
                role="status"
                aria-live="polite"
                className="pb-2 text-xs text-(--color-secondary-muted)"
              >
                Refreshing…
              </span>
            ) : null}
          </div>
          {loadError ? (
            <InlineErrorAlert
              message={
                <>
                  {getQueryErrorMessage(
                    loadError,
                    "Failed to load repositories.",
                  )}
                  {hasList ? " Showing the last loaded list." : ""}
                </>
              }
              onRetry={() => void repositoriesQuery.refetch()}
              isRetrying={repositoriesQuery.isFetching}
            />
          ) : null}
          <div className="overflow-auto rounded-xl border-2 border-(--color-secondary-soft) p-2">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Repository</TableHead>
                  <TableHead>Registered</TableHead>
                  <TableHead>Last synced</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {isPending ? (
                  <TableRow>
                    <TableCell colSpan={3}>
                      <div className="h-12">
                        <Loader />
                      </div>
                    </TableCell>
                  </TableRow>
                ) : null}
                {!hasList && !isPending ? (
                  <TableRow>
                    <TableCell
                      colSpan={3}
                      className="py-6 text-center text-(--color-secondary-muted)"
                    >
                      The repository list couldn't be loaded.
                    </TableCell>
                  </TableRow>
                ) : null}
                {hasList && repositories.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={3} className="py-6 text-center">
                      {filter.trim()
                        ? "No repository matches the filter."
                        : `No ${forgeLabel} repositories yet. Collections register them.`}
                    </TableCell>
                  </TableRow>
                ) : null}
                {(hasList ? repositories : []).map((repository) => (
                  <RepositoryRow
                    key={repository.id}
                    repository={repository}
                    selected={repository.id === selectedId}
                    onSelect={() =>
                      select(
                        repository.id === selectedId ? null : repository.id,
                      )
                    }
                  />
                ))}
              </TableBody>
            </Table>
          </div>
        </section>

        {selectedId === null ? (
          <p className="self-start rounded-xl border-2 border-dashed border-(--color-secondary-soft) p-6 text-center text-sm text-(--color-secondary-muted)">
            Select a repository to see what was collected for it.
          </p>
        ) : (
          <RepositoryDetail
            key={selectedId}
            id={selectedId}
            forgeLabel={forgeLabel}
            onDeleted={() => select(null)}
          />
        )}
      </div>
    </section>
  );
}

function RepositoryRow({
  repository,
  selected,
  onSelect,
}: {
  repository: Repository;
  selected: boolean;
  onSelect: () => void;
}) {
  return (
    <TableRow
      aria-selected={selected}
      className={selected ? "bg-(--color-secondary-subtle)" : "cursor-pointer"}
      onClick={onSelect}
    >
      <TableCell className="max-w-72 whitespace-normal wrap-break-word">
        <button
          type="button"
          className="text-left font-semibold underline-offset-2 hover:underline"
          onClick={(event) => {
            event.stopPropagation();
            onSelect();
          }}
        >
          {repository.path}
        </button>
        <span className="block text-xs text-(--color-secondary-muted)">
          {repository.host}
        </span>
      </TableCell>
      <TableCell>
        <FormatDateItem value={repository.created_at} />
      </TableCell>
      <TableCell>
        {repository.mirror_last_synced_at ? (
          <FormatDateItem value={repository.mirror_last_synced_at} />
        ) : (
          "-"
        )}
      </TableCell>
    </TableRow>
  );
}

function RepositoryDetail({
  id,
  forgeLabel,
  onDeleted,
}: {
  id: number;
  forgeLabel: string;
  onDeleted: () => void;
}) {
  const dataQuery = useRepositoryDataQuery(id);
  const removeMutation = useRemoveRepositoryDataMutation();
  const [isDeleteOpen, setIsDeleteOpen] = useState(false);

  const hasData = dataQuery.data !== undefined;
  const destructiveBlockedReason = resolveDestructiveBlockReason({
    isError: dataQuery.isError,
    isFetching: dataQuery.isFetching,
    hasData,
  });

  if (!hasData && dataQuery.isPending) {
    return (
      <div className="h-24">
        <Loader />
      </div>
    );
  }
  if (!hasData && dataQuery.isError) {
    return (
      <InlineErrorAlert
        className="self-start rounded-xl p-4"
        message={getQueryErrorMessage(
          dataQuery.error,
          "Failed to load the repository's data.",
        )}
        onRetry={() => void dataQuery.refetch()}
        isRetrying={dataQuery.isFetching}
      />
    );
  }
  if (!dataQuery.data) return null;

  const { repository, parts } = dataQuery.data;
  const fullRepoLabel = `${repository.host}/${repository.path}`;

  async function handleRemove(part: DataPart) {
    if (destructiveBlockedReason) return;
    const cascadeNote =
      part.platform === "git" && part.key === "commits"
        ? "Removing Git commits also removes their changed files, file diffs, branches, tags, and any forge commit data for this repository."
        : undefined;
    if (
      !confirmRemovePart(part, fullRepoLabel, "other repositories", cascadeNote)
    ) {
      return;
    }
    try {
      await removeMutation.mutateAsync({
        id,
        platform: part.platform,
        key: part.key,
      });
      toast.success(undefined, {
        description: `Removed ${platformLabel(part.platform)} "${part.label}" from ${fullRepoLabel}.`,
      });
    } catch (error) {
      toast.error(undefined, {
        description: getQueryErrorMessage(
          error,
          `Couldn't remove ${platformLabel(part.platform)} "${part.label}".`,
        ),
      });
    }
  }

  return (
    <section
      className="space-y-3 self-start"
      aria-label={`Data of ${fullRepoLabel}`}
    >
      {dataQuery.isError ? (
        <InlineErrorAlert
          message={`${getQueryErrorMessage(
            dataQuery.error,
            "Failed to refresh the repository's data.",
          )} Showing the last loaded data; destructive actions are disabled until it reloads.`}
          onRetry={() => void dataQuery.refetch()}
          isRetrying={dataQuery.isFetching}
        />
      ) : null}

      <div className="flex flex-wrap items-start justify-between gap-3 rounded-xl border-2 border-(--color-secondary-soft) p-4">
        <div className="min-w-0 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-lg font-bold wrap-break-word">
              {repository.path}
            </h2>
            {dataQuery.isFetching && !dataQuery.isError ? (
              <span
                role="status"
                aria-live="polite"
                className="text-xs text-(--color-secondary-muted)"
              >
                Refreshing…
              </span>
            ) : null}
          </div>
          <a
            href={repository.url}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1 text-sm break-all text-(--color-secondary-muted) hover:underline"
          >
            {repository.url}
            <ExternalLink className="size-3.5 shrink-0" aria-hidden="true" />
          </a>
          <p className="text-xs text-(--color-secondary-muted)">
            #{repository.id} · {repository.host} · hosted on{" "}
            {repository.remotes.length > 0
              ? repository.remotes
                  .map((r) => platformLabel(r.platform))
                  .join(", ")
              : "no known forge"}
          </p>
        </div>
        <Button
          fullWidth={false}
          text="Delete repository"
          icon={<Trash2 />}
          title={destructiveBlockedReason ?? "Delete repository"}
          disabled={
            removeMutation.isPending || Boolean(destructiveBlockedReason)
          }
          onClick={() => setIsDeleteOpen(true)}
        />
      </div>

      <DataPartsTable
        parts={parts}
        entityName={fullRepoLabel}
        sharedTitle="Also contained by other repositories (forks); removing keeps them for those"
        showPlatform
        isRemovePending={removeMutation.isPending}
        removeDisabledReason={destructiveBlockedReason}
        onRemove={(part) => void handleRemove(part)}
      />
      <p className="text-xs text-(--color-secondary-muted)">
        {forgeLabel} user profiles aren't tied to one repository, so they aren't
        listed here. Data can't be removed while a collection of the repository
        is running.
      </p>

      <DeleteRepositoryModal
        open={isDeleteOpen}
        data={dataQuery.data}
        forgeLabel={forgeLabel}
        blockedReason={destructiveBlockedReason}
        onClose={() => setIsDeleteOpen(false)}
        onDeleted={onDeleted}
      />
    </section>
  );
}

// Deleting a repository can't be undone, so the admin types its path to
// confirm, as with other destructive actions on shared data.
function DeleteRepositoryModal({
  open,
  data,
  forgeLabel,
  blockedReason,
  onClose,
  onDeleted,
}: {
  open: boolean;
  data: RepositoryData;
  forgeLabel: string;
  blockedReason: string | null;
  onClose: () => void;
  onDeleted: () => void;
}) {
  const deleteMutation = useDeleteRepositoryMutation();
  const { repository, parts } = data;
  const fullRepoLabel = `${repository.host}/${repository.path}`;
  const collected = parts.filter((p) => p.item_count > 0);
  const hasShared = parts.some((p) => p.shared_count > 0);

  function close() {
    deleteMutation.reset();
    onClose();
  }

  async function handleConfirm() {
    await deleteMutation.mutateAsync(repository.id);
    toast.success(undefined, {
      description: `Deleted ${fullRepoLabel} and its data.`,
    });
    close();
    onDeleted();
  }

  const sharedNote = hasShared
    ? " Commits and diffs that other repositories (forks) also contain are kept for them."
    : " Commits that other repositories also contain are kept for them.";

  return (
    <TypedDeleteModal
      open={open}
      title="Delete repository"
      subtitle={`${fullRepoLabel} (${repository.url})`}
      warning={
        collected.length > 0
          ? `This deletes ${fullRepoLabel} and everything collected for it: ${collected
              .map(
                (p) =>
                  `${platformLabel(p.platform)} ${p.label} (${formatCount(p.item_count)})`,
              )
              .join(
                ", ",
              )}.${sharedNote} ${forgeLabel} user profiles are shared across repositories and are kept. It can't be undone.`
          : `Nothing was collected for ${fullRepoLabel} yet. Deleting it removes its registration. It can't be undone.`
      }
      blockedReason={blockedReason}
      confirmValue={repository.path}
      inputId="delete-repository-confirm"
      submitText="Delete repository"
      isPending={deleteMutation.isPending}
      error={
        deleteMutation.isError
          ? getQueryErrorMessage(
              deleteMutation.error,
              "Couldn't delete the repository.",
            )
          : null
      }
      onConfirm={handleConfirm}
      onClose={close}
    />
  );
}

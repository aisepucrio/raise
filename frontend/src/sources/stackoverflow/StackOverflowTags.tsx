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
  useDeleteStackOverflowTagMutation,
  useRemoveStackOverflowTagDataMutation,
  useStackOverflowTagDataQuery,
  useStackOverflowTagsQuery,
  type DataPart,
  type StackOverflowTagData,
} from "@/data";
import {
  DataPartsTable,
  TypedDeleteModal,
  confirmRemovePart,
  formatCount,
  resolveDestructiveBlockReason,
} from "@/sources/shared/DataManagement";
import { platformLabel } from "@/sources";

function tagUrl(tag: string) {
  return `https://stackoverflow.com/questions/tagged/${encodeURIComponent(tag)}`;
}

// The Stack Overflow source's entities page (/entities?source=stackoverflow):
// collected tags and what was mined for each (backend architecture.md
// §4.5). Admins remove a tag with everything mined for it, or one part of
// its data. Questions that also have another collected tag are kept for it.
export default function StackOverflowTags() {
  const [searchParams, setSearchParams] = useSearchParams();
  const [filter, setFilter] = useState("");
  const tagsQuery = useStackOverflowTagsQuery();

  // The selected tag lives in the URL, so it survives reloads.
  const selected = searchParams.get("tag") || null;
  function select(tag: string | null) {
    setSearchParams(
      (current) => {
        const next = new URLSearchParams(current);
        if (tag === null) next.delete("tag");
        else next.set("tag", tag);
        return next;
      },
      { replace: true },
    );
  }

  const tags = useMemo(() => {
    const term = filter.trim().toLowerCase();
    return (tagsQuery.data ?? []).filter((t) => !term || t.name.includes(term));
  }, [tagsQuery.data, filter]);

  const hasList = tagsQuery.data !== undefined;

  return (
    <section className="flex min-h-0 flex-col gap-4">
      <div className="grid min-h-0 gap-4 xl:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
        <section className="space-y-2" aria-label="Tag list">
          <div className="flex items-end justify-between gap-2">
            <FormInput
              id="stackoverflow-tags-filter"
              label="Filter"
              placeholder="Tag"
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
              wrapperClassName="min-w-0 flex-1"
            />
            {hasList && tagsQuery.isFetching && !tagsQuery.isError ? (
              <span
                role="status"
                aria-live="polite"
                className="pb-2 text-xs text-(--color-secondary-muted)"
              >
                Refreshing…
              </span>
            ) : null}
          </div>
          {tagsQuery.isError ? (
            <InlineErrorAlert
              message={
                <>
                  {getQueryErrorMessage(
                    tagsQuery.error,
                    "Failed to load Stack Overflow tags.",
                  )}
                  {hasList ? " Showing the last loaded list." : ""}
                </>
              }
              onRetry={() => void tagsQuery.refetch()}
              isRetrying={tagsQuery.isFetching}
            />
          ) : null}
          <div className="overflow-auto rounded-xl border-2 border-(--color-secondary-soft) p-2">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Tag</TableHead>
                  <TableHead>Last collected</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {!hasList && tagsQuery.isPending ? (
                  <TableRow>
                    <TableCell colSpan={2}>
                      <div className="h-12">
                        <Loader />
                      </div>
                    </TableCell>
                  </TableRow>
                ) : null}
                {hasList && tags.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={2} className="py-6 text-center">
                      {filter
                        ? "No tag matches the filter."
                        : "No Stack Overflow tags yet. Collections register them."}
                    </TableCell>
                  </TableRow>
                ) : null}
                {!hasList && !tagsQuery.isPending ? (
                  <TableRow>
                    <TableCell
                      colSpan={2}
                      className="py-6 text-center text-(--color-secondary-muted)"
                    >
                      The list couldn't be loaded.
                    </TableCell>
                  </TableRow>
                ) : null}
                {tags.map((tag) => {
                  const isSelected = tag.name === selected;
                  const toggle = () => select(isSelected ? null : tag.name);
                  return (
                    <TableRow
                      key={tag.name}
                      aria-selected={isSelected}
                      className={
                        isSelected
                          ? "bg-(--color-secondary-subtle)"
                          : "cursor-pointer"
                      }
                      onClick={toggle}
                    >
                      <TableCell className="max-w-72 whitespace-normal wrap-break-word">
                        <button
                          type="button"
                          className="text-left font-semibold underline-offset-2 hover:underline"
                          onClick={(event) => {
                            event.stopPropagation();
                            toggle();
                          }}
                        >
                          {tag.name}
                        </button>
                        {typeof tag.question_count === "number" ? (
                          <span className="block text-xs text-(--color-secondary-muted)">
                            {formatCount(tag.question_count)} questions on Stack
                            Overflow
                          </span>
                        ) : null}
                      </TableCell>
                      <TableCell>
                        <FormatDateItem value={tag.last_mined_at} />
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </div>
        </section>

        {selected === null ? (
          <p className="self-start rounded-xl border-2 border-dashed border-(--color-secondary-soft) p-6 text-center text-sm text-(--color-secondary-muted)">
            Select a tag to see what was collected for it.
          </p>
        ) : (
          <TagDetail
            key={selected}
            tag={selected}
            onDeleted={() => select(null)}
          />
        )}
      </div>
    </section>
  );
}

function TagDetail({ tag, onDeleted }: { tag: string; onDeleted: () => void }) {
  const dataQuery = useStackOverflowTagDataQuery(tag);
  const removeMutation = useRemoveStackOverflowTagDataMutation();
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
          "Failed to load the tag's data.",
        )}
        onRetry={() => void dataQuery.refetch()}
        isRetrying={dataQuery.isFetching}
      />
    );
  }
  if (!dataQuery.data) return null;

  const { tag: info, parts } = dataQuery.data;
  const tagLabel = `[${info.name}]`;

  async function handleRemove(part: DataPart) {
    if (destructiveBlockedReason) return;
    const cascadeNote =
      part.key === "questions"
        ? "Removing Stack Overflow questions also removes their answers and comments."
        : part.key === "answers"
          ? "Removing answers also removes the comments on them."
          : undefined;
    if (
      !confirmRemovePart(
        part,
        tagLabel,
        "questions of other collected tags",
        cascadeNote,
      )
    ) {
      return;
    }
    try {
      await removeMutation.mutateAsync({ tag, key: part.key });
      toast.success(undefined, {
        description: `Removed ${platformLabel(part.platform)} "${part.label}" from ${tagLabel}.`,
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
      aria-label={`Data of ${tagLabel}`}
    >
      {dataQuery.isError ? (
        <InlineErrorAlert
          message={`${getQueryErrorMessage(
            dataQuery.error,
            "Failed to refresh the tag's data.",
          )} Showing the last loaded data; destructive actions are disabled until it reloads.`}
          onRetry={() => void dataQuery.refetch()}
          isRetrying={dataQuery.isFetching}
        />
      ) : null}

      <div className="flex flex-wrap items-start justify-between gap-3 rounded-xl border-2 border-(--color-secondary-soft) p-4">
        <div className="min-w-0 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-lg font-bold wrap-break-word">{info.name}</h2>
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
            href={tagUrl(info.name)}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1 text-sm break-all text-(--color-secondary-muted) hover:underline"
          >
            stackoverflow.com
            <ExternalLink className="size-3.5 shrink-0" aria-hidden="true" />
          </a>
          <p className="text-xs text-(--color-secondary-muted)">
            First collected <FormatDateItem value={info.first_mined_at} />
          </p>
        </div>
        <Button
          fullWidth={false}
          text="Delete tag"
          icon={<Trash2 />}
          title={destructiveBlockedReason ?? "Delete tag"}
          disabled={
            removeMutation.isPending || Boolean(destructiveBlockedReason)
          }
          onClick={() => setIsDeleteOpen(true)}
        />
      </div>

      <DataPartsTable
        parts={parts}
        entityName={tagLabel}
        sharedTitle="Under questions that also have another collected tag; removing keeps them for it"
        isRemovePending={removeMutation.isPending}
        removeDisabledReason={destructiveBlockedReason}
        onRemove={(part) => void handleRemove(part)}
      />
      <p className="text-xs text-(--color-secondary-muted)">
        Users aren't listed: they belong to their posts, and removing data also
        removes the users no remaining post refers to. Data can't be removed
        while a collection of the tag is running.
      </p>

      <DeleteTagModal
        open={isDeleteOpen}
        data={dataQuery.data}
        blockedReason={destructiveBlockedReason}
        onClose={() => setIsDeleteOpen(false)}
        onDeleted={onDeleted}
      />
    </section>
  );
}

function DeleteTagModal({
  open,
  data,
  blockedReason,
  onClose,
  onDeleted,
}: {
  open: boolean;
  data: StackOverflowTagData;
  blockedReason: string | null;
  onClose: () => void;
  onDeleted: () => void;
}) {
  const deleteMutation = useDeleteStackOverflowTagMutation();
  const { tag, parts } = data;
  const collected = parts.filter((p) => p.item_count > 0);

  function close() {
    deleteMutation.reset();
    onClose();
  }

  async function handleConfirm() {
    await deleteMutation.mutateAsync(tag.name);
    toast.success(undefined, {
      description: `Deleted [${tag.name}] and its data.`,
    });
    close();
    onDeleted();
  }

  return (
    <TypedDeleteModal
      open={open}
      title="Delete tag"
      subtitle={tag.name}
      warning={
        collected.length > 0
          ? `This deletes [${tag.name}] and everything collected for it: ${collected
              .map(
                (p) =>
                  `${platformLabel(p.platform)} ${p.label} (${formatCount(p.item_count)})`,
              )
              .join(
                ", ",
              )}. Questions that also have another collected tag are kept for it, with their answers and comments, and users no remaining post refers to are deleted. It can't be undone.`
          : `Nothing but the tag's details was collected for [${tag.name}]. Deleting it removes them. It can't be undone.`
      }
      blockedReason={blockedReason}
      confirmValue={tag.name}
      inputId="delete-stackoverflow-tag-confirm"
      submitText="Delete tag"
      isPending={deleteMutation.isPending}
      error={
        deleteMutation.isError
          ? getQueryErrorMessage(
              deleteMutation.error,
              "Couldn't delete the tag.",
            )
          : null
      }
      onConfirm={handleConfirm}
      onClose={close}
    />
  );
}

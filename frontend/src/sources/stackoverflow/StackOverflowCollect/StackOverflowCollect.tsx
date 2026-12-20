import { useState } from "react";
import { useNavigate } from "react-router-dom";

import {
  CollectActions,
  CollectHeader,
  CollectTagsSection,
  CollectWrapper,
} from "@/components/collect";
import { FormDateSelector } from "@/components/form";
import { SelectionButton } from "@/components/selection-button";
import { StartEndDateFilter } from "@/components/start-end-datefilter";
import {
  getQueryErrorMessage,
  useStackOverflowTagsQuery,
  useStartCollectionMutation,
} from "@/data";
import { runCollectWithFeedback } from "@/sources/shared/CollectShared";
import {
  CollectRoleNotice,
  MissingCredentialNotice,
  useCollectAccess,
} from "@/sources/shared/CollectNotices";
import StackOverflowCollectModal from "./StackOverflowCollectModal";
import {
  MAX_COLLECTION_TAGS,
  buildStackOverflowCollectionParameters,
} from "./stackoverflowCollectParameters";

// Starts a `stackoverflow` collection (backend architecture.md §4.5): the
// questions of one or more tags, with their answers and comments, and
// optionally the profiles of the users involved.
export default function StackOverflowCollect() {
  const navigate = useNavigate();
  const collectMutation = useStartCollectionMutation();
  const { canCollect, hasCredential } = useCollectAccess("stackoverflow");
  const tagsQuery = useStackOverflowTagsQuery();

  const [tags, setTags] = useState<string[]>([]);
  const [users, setUsers] = useState(false);
  const [createdFrom, setCreatedFrom] = useState("");
  const [createdTo, setCreatedTo] = useState("");
  const [updatedSince, setUpdatedSince] = useState("");
  const [isAddModalOpen, setIsAddModalOpen] = useState(false);

  const knownTags = (tagsQuery.data ?? []).map((tag) => tag.name);

  const showKeyWarning = hasCredential === false;

  async function handleCollect() {
    const parameters = buildStackOverflowCollectionParameters(tags, {
      users,
      createdFrom,
      createdTo,
      updatedSince,
    });
    await runCollectWithFeedback({
      execute: () =>
        collectMutation.mutateAsync({ platform: "stackoverflow", parameters }),
      source: "stackoverflow",
      navigate,
    });
  }

  // A plain-language description of what the button will do.
  const filters: string[] = [];
  if (createdFrom || createdTo) {
    filters.push(
      `created ${createdFrom ? `from ${createdFrom}` : ""}${createdFrom && createdTo ? " " : ""}${createdTo ? `until ${createdTo}` : ""}`,
    );
  }
  if (updatedSince) filters.push(`bumped since ${updatedSince}`);
  const tooManyTags = tags.length > MAX_COLLECTION_TAGS;
  const summary =
    tags.length === 0
      ? "Add at least one tag."
      : tooManyTags
        ? `A collection covers at most ${MAX_COLLECTION_TAGS} tags; remove ${tags.length - MAX_COLLECTION_TAGS}.`
        : `For ${tags.length === 1 ? "1 tag" : `${tags.length} tags`}, this will fetch every question` +
          `${filters.length > 0 ? ` ${filters.join(", ")}` : ""}` +
          ` with its answers and comments` +
          `${users ? ", and the profiles of the users involved" : ""}.`;
  const isReady = tags.length > 0 && !tooManyTags;

  return (
    <>
      <CollectWrapper>
        <CollectHeader
          title="Stack Overflow Collect"
          description="Choose the tags whose questions to collect."
          addButtonText="Add tags"
          onAddClick={() => setIsAddModalOpen(true)}
        />

        <CollectRoleNotice />

        <CollectTagsSection
          title="Tags"
          items={tags}
          onRemoveItem={(tag) =>
            setTags((current) => current.filter((t) => t !== tag))
          }
          emptyMessage='No tags added yet. Click "Add tags" above to get started.'
        />

        <section className="space-y-3">
          <div className="space-y-1">
            <h3 className="text-sm font-semibold text-(--color-secondary)">
              What to collect
            </h3>
            <p className="text-xs text-(--color-secondary-muted)">
              Questions are always collected with their answers and comments. A
              question with several of the tags is stored once. Running a
              collection again updates what changed.
            </p>
          </div>
          <div className="space-y-1 rounded-lg border border-(--color-secondary-soft) p-3">
            <SelectionButton
              size="sm"
              pressed={users}
              text="User profiles (reputation, badges, location)"
              onPressedChange={setUsers}
            />
            <p className="text-xs text-(--color-secondary-muted)">
              Without them, users have only the name and reputation shown on
              their posts. Costs one extra request per 100 new users.
            </p>
          </div>
        </section>

        {showKeyWarning ? (
          <MissingCredentialNotice text="There's no working Stack Overflow key yet, so the collection would fail." />
        ) : null}

        <section className="space-y-3">
          <div className="space-y-1">
            <h3 className="text-sm font-semibold text-(--color-secondary)">
              Limit by date{" "}
              <span className="font-normal text-(--color-secondary-muted)">
                (optional)
              </span>
            </h3>
            <p className="text-xs text-(--color-secondary-muted)">
              Leave it empty to collect every question. Each request returns 100
              questions, and a key has 10,000 requests a day.
            </p>
          </div>
          <StartEndDateFilter
            idPrefix="stackoverflow-collect-created"
            startDate={createdFrom}
            endDate={createdTo}
            onStartDateChange={setCreatedFrom}
            onEndDateChange={setCreatedTo}
            startLabel="Created from"
            endLabel="Created until"
          />
          <FormDateSelector
            id="stackoverflow-collect-updated-since"
            label="Only refresh questions bumped since"
            hint="A quick way to update tags you've collected before: only questions with a new answer or an edit since this day are fetched again. It misses new comments, votes, and deleted or accepted answers; run without it now and then to pick those up."
            value={updatedSince}
            onChange={(event) => setUpdatedSince(event.target.value)}
            wrapperClassName="max-w-sm"
          />
        </section>

        <p className="text-sm text-(--color-secondary)" aria-live="polite">
          {summary}
        </p>

        <CollectActions
          onCollect={() => void handleCollect()}
          isCollectPending={collectMutation.isPending}
          isCollectDisabled={
            !canCollect || collectMutation.isPending || !isReady
          }
        />
      </CollectWrapper>

      <StackOverflowCollectModal
        open={isAddModalOpen}
        tags={tags}
        knownTags={knownTags}
        isKnownTagsLoading={tagsQuery.isPending}
        knownTagsError={
          tagsQuery.isError
            ? getQueryErrorMessage(
                tagsQuery.error,
                "Couldn't load Stack Overflow tags already in Raise.",
              )
            : null
        }
        isRetryingKnownTags={tagsQuery.isFetching}
        onRetryKnownTags={() => void tagsQuery.refetch()}
        onClose={() => setIsAddModalOpen(false)}
        onAddTags={(newTags) => setTags((current) => [...current, ...newTags])}
      />
    </>
  );
}

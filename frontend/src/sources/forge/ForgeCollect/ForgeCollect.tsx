import { useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";

import { Button } from "@/components/button";
import {
  CollectActions,
  CollectHeader,
  CollectTagsSection,
  CollectWrapper,
} from "@/components/collect";
import { FormDateSelector } from "@/components/form";
import { StartEndDateFilter } from "@/components/start-end-datefilter";
import { toast } from "@/components/toast";
import { useStartCollectionMutation } from "@/data";
import { resolveSourceId } from "@/lib/source-section-resolver";
import { runCollectWithFeedback } from "@/sources/shared/CollectShared";
import {
  CollectRoleNotice,
  MissingCredentialNotice,
  useCollectAccess,
} from "@/sources/shared/CollectNotices";
import { forgeIds, forges, isForgeId, joinList, type ForgeId } from "../forges";
import {
  isSameRepository,
  repositoryLabel,
  type RepositoryRef,
} from "../parseRepositoryInput";
import { useForgeHosts } from "../useForgeHosts";
import ForgeCollectModal from "./ForgeCollectModal";
import { ForgeCollectTypesSection } from "./ForgeCollectTypesSection";
import {
  buildForgeCollectionParameters,
  hostsWithoutCredential,
  selectedResources,
  type ForgeCollectType,
} from "./forgeCollectParameters";

// Commits and repository details: a useful, cheap first collection.
const DEFAULT_TYPES: ForgeCollectType[] = ["git_commits", "metadata"];

function countRepositories(count: number, forgeLabel = "") {
  const noun = count === 1 ? "repository" : "repositories";
  return [count, forgeLabel, noun].filter(Boolean).join(" ");
}

// Collect for every forge. The URL's `source` picks the forge, and with it
// the repositories and options shown; adding a repository of another forge
// moves the URL to that one. GitHub and GitLab share this component in the
// registry, so what was entered for each survives switching between them.
// Each forge's repositories are collected on their own, since a collection
// can't mix forges.
export default function ForgeCollect() {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const source = resolveSourceId(searchParams.get("source"));
  const forge: ForgeId = isForgeId(source) ? source : "github";
  const { label: forgeLabel } = forges[forge];
  const hosts = useForgeHosts();

  const collectMutation = useStartCollectionMutation();
  // Starting collections needs the researcher role.
  const { canCollect, credentials } = useCollectAccess(forge);

  // Repositories added from the modal, of every forge.
  const [allRepositories, setAllRepositories] = useState<RepositoryRef[]>([]);
  const [typesByForge, setTypesByForge] = useState<
    Record<ForgeId, ForgeCollectType[]>
  >({ github: DEFAULT_TYPES, gitlab: DEFAULT_TYPES });
  // Optional date filters for the forge's dated resources.
  const [createdFrom, setCreatedFrom] = useState("");
  const [createdTo, setCreatedTo] = useState("");
  const [updatedSince, setUpdatedSince] = useState("");
  // Controls opening of the repository add modal.
  const [isAddModalOpen, setIsAddModalOpen] = useState(false);

  const repositories = allRepositories.filter((r) => r.forge === forge);
  // Another forge with repositories still to collect.
  const waitingForge = forgeIds.find(
    (id) => id !== forge && allRepositories.some((r) => r.forge === id),
  );
  const waitingCount = allRepositories.length - repositories.length;

  const selectedTypes = typesByForge[forge];
  const resources = selectedResources(forge, selectedTypes);
  const usesForge = resources.length > 0;
  const dated = resources.filter((r) => r.dated);
  const updatable = resources.filter((r) => r.updatable);

  // Without repositories yet, the forge's default host stands for them.
  const collectedHosts =
    repositories.length > 0
      ? [...new Set(repositories.map((r) => r.host))]
      : [hosts[forge][0]];
  const uncoveredHosts =
    usesForge && credentials
      ? hostsWithoutCredential(forge, collectedHosts, credentials)
      : [];

  function switchForge(next: ForgeId) {
    setSearchParams((current) => {
      const params = new URLSearchParams(current);
      params.set("source", next);
      return params;
    });
  }

  // Inserts the new repository already normalized/validated by the modal,
  // and moves to its forge.
  function handleAddRepository(repository: RepositoryRef) {
    setAllRepositories((current) => [...current, repository]);
    if (repository.forge === forge) return;
    switchForge(repository.forge);
    toast.info(undefined, {
      description: `${repository.path} is on ${forges[repository.forge].label}, so these are now the ${forges[repository.forge].label} options.`,
    });
  }

  // Removes a specific repository from the current list.
  function handleRemoveRepository(label: string) {
    const removed = repositories.find(
      (r) => repositoryLabel(r, hosts) === label,
    );
    if (!removed) return;
    setAllRepositories((current) =>
      current.filter((r) => !isSameRepository(r, removed)),
    );
  }

  // Builds the final payload and executes the collection mutation. If another
  // forge's repositories are waiting, goes on to those.
  async function handleCollect() {
    const parameters = buildForgeCollectionParameters(
      forge,
      repositories,
      selectedTypes,
      { createdFrom, createdTo, updatedSince },
    );

    await runCollectWithFeedback({
      execute: () =>
        collectMutation.mutateAsync({ platform: "git", parameters }),
      source: forge,
      navigate,
      ...(waitingForge
        ? {
            successDescription: `${forgeLabel} collection started. Next, the ${countRepositories(waitingCount, forges[waitingForge].label)} you added.`,
            onStarted: () => {
              setAllRepositories((current) =>
                current.filter((r) => r.forge !== forge),
              );
              switchForge(waitingForge);
            },
          }
        : {}),
    });
  }

  // A plain-language description of what the button will do.
  const summaryParts: string[] = [];
  if (selectedTypes.includes("git_diffs")) {
    summaryParts.push("mine the commit history with each file's diff");
  } else if (selectedTypes.includes("git_commits")) {
    summaryParts.push("mine the commit history");
  }
  if (usesForge) {
    let fetched = `fetch ${joinList(resources.map((r) => r.noun))} from ${forgeLabel}`;
    const filters: string[] = [];
    if (dated.length > 0 && (createdFrom || createdTo)) {
      filters.push(
        `created ${createdFrom ? `from ${createdFrom}` : ""}${createdFrom && createdTo ? " " : ""}${createdTo ? `until ${createdTo}` : ""}`,
      );
    }
    if (updatable.length > 0 && updatedSince) {
      filters.push(`updated since ${updatedSince}`);
    }
    if (filters.length > 0) fetched += ` (only items ${filters.join(", ")})`;
    summaryParts.push(fetched);
  }
  const summary =
    repositories.length === 0
      ? "Add at least one repository."
      : summaryParts.length === 0
        ? "Pick at least one thing to collect."
        : `For ${countRepositories(repositories.length)}, this will ${joinList(summaryParts)}.`;
  const isReady = repositories.length > 0 && summaryParts.length > 0;

  return (
    <>
      {/* Shared base structure for collect pages (header, tags, dates, submit). */}
      <CollectWrapper>
        {/* Main header with title, description, and add-item action. */}
        <CollectHeader
          title={`${forgeLabel} Collect`}
          description="Choose repositories, then what to collect from them. The options follow the repository's URL: GitHub or GitLab."
          addButtonText="Add repository"
          onAddClick={() => setIsAddModalOpen(true)}
        />

        <CollectRoleNotice />

        {/* List of added items (repositories/projects/tags). */}
        <CollectTagsSection
          title={`${forgeLabel} repositories`}
          items={repositories.map((r) => repositoryLabel(r, hosts))}
          onRemoveItem={handleRemoveRepository}
          emptyMessage='No repositories added yet. Click "Add repository" above to get started.'
        />

        {waitingForge ? (
          <div className="flex flex-wrap items-center gap-2 text-sm text-(--color-secondary-muted)">
            <p>
              You also added{" "}
              {countRepositories(waitingCount, forges[waitingForge].label)},
              collected separately.
            </p>
            <Button
              size="sm"
              fullWidth={false}
              text={`Switch to ${forges[waitingForge].label}`}
              onClick={() => switchForge(waitingForge)}
            />
          </div>
        ) : null}

        <ForgeCollectTypesSection
          forge={forge}
          selectedTypes={selectedTypes}
          onSelectedTypesChange={(types) =>
            setTypesByForge((current) => ({ ...current, [forge]: types }))
          }
        />

        {uncoveredHosts.length > 0 ? (
          <MissingCredentialNotice
            text={`There's no working ${forgeLabel} token for ${joinList(uncoveredHosts)} yet, so the ${forgeLabel} items would fail. Commits from public git repositories still work.`}
          />
        ) : null}

        {/* Date filters apply only to some of the forge's resources. */}
        {dated.length > 0 ? (
          <section className="space-y-3">
            <div className="space-y-1">
              <h3 className="text-sm font-semibold text-(--color-secondary)">
                Limit by date{" "}
                <span className="font-normal text-(--color-secondary-muted)">
                  (optional)
                </span>
              </h3>
              <p className="text-xs text-(--color-secondary-muted)">
                Applies to {forgeLabel}{" "}
                {joinList(
                  forges[forge].resources
                    .filter((r) => r.dated)
                    .map((r) => r.noun),
                )}
                . Leave it empty to collect everything. Commits are always
                collected in full.
              </p>
            </div>
            <StartEndDateFilter
              idPrefix="forge-collect-created"
              startDate={createdFrom}
              endDate={createdTo}
              onStartDateChange={setCreatedFrom}
              onEndDateChange={setCreatedTo}
              startLabel="Created from"
              endLabel="Created until"
            />
            {updatable.length > 0 ? (
              <FormDateSelector
                id="forge-collect-updated-since"
                label="Only refresh items updated since"
                hint={`A quick way to update repositories you've collected before: only ${joinList(
                  forges[forge].resources
                    .filter((r) => r.updatable)
                    .map((r) => r.noun),
                )} changed since this day are fetched again.`}
                value={updatedSince}
                onChange={(event) => setUpdatedSince(event.target.value)}
                wrapperClassName="max-w-sm"
              />
            ) : null}
          </section>
        ) : null}

        <p className="text-sm text-(--color-secondary)" aria-live="polite">
          {summary}
        </p>

        {/* Final action that starts collection. */}
        <CollectActions
          onCollect={() => void handleCollect()}
          isCollectPending={collectMutation.isPending}
          isCollectDisabled={
            !canCollect || collectMutation.isPending || !isReady
          }
        />
      </CollectWrapper>

      <ForgeCollectModal
        open={isAddModalOpen}
        forge={forge}
        repositories={allRepositories}
        onClose={() => setIsAddModalOpen(false)}
        onAddRepository={handleAddRepository}
      />
    </>
  );
}

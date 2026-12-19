import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";

import {
  CollectActions,
  CollectHeader,
  CollectTagsSection,
  CollectWrapper,
} from "@/components/collect";
import { FormDateSelector, FormInput } from "@/components/form";
import { InlineErrorAlert } from "@/components/inline-error-alert";
import { SelectionButton } from "@/components/selection-button";
import { StartEndDateFilter } from "@/components/start-end-datefilter";
import { WarningBox } from "@/components/warning-box";
import {
  getQueryErrorMessage,
  hasRole,
  useCredentialsQuery,
  useJiraProjectsQuery,
  useJiraSitesQuery,
  useMeQuery,
  useStartCollectionMutation,
} from "@/data";
import { runCollectWithFeedback } from "@/sources/shared/CollectShared";
import JiraCollectModal from "./JiraCollectModal";
import {
  buildJiraCollectionParameters,
  normalizeJiraSite,
  parseIssueTypes,
} from "./jiraCollectParameters";

// "a", "a and b", "a, b and c".
function joinList(items: string[]) {
  if (items.length <= 1) return items.join("");
  return `${items.slice(0, -1).join(", ")} and ${items[items.length - 1]}`;
}

// Starts a `jira` collection (backend-go architecture.md §4.4): the issues
// of one or more projects of one Jira Cloud site, with their comments,
// changelogs, worklogs, links and sprints, and optionally their
// development-panel commits.
export default function JiraCollect() {
  const navigate = useNavigate();
  const collectMutation = useStartCollectionMutation();
  const { data: currentUser } = useMeQuery();
  const canCollect = hasRole(currentUser?.role, "researcher");
  const isAdmin = hasRole(currentUser?.role, "admin");
  const credentialsQuery = useCredentialsQuery({ enabled: canCollect });
  const sitesQuery = useJiraSitesQuery();
  const projectsQuery = useJiraProjectsQuery();

  const [site, setSite] = useState("");
  const [projects, setProjects] = useState<string[]>([]);
  const [issueTypes, setIssueTypes] = useState("");
  const [commits, setCommits] = useState(false);
  const [createdFrom, setCreatedFrom] = useState("");
  const [createdTo, setCreatedTo] = useState("");
  const [updatedSince, setUpdatedSince] = useState("");
  const [isAddModalOpen, setIsAddModalOpen] = useState(false);

  const normalizedSite = normalizeJiraSite(site);
  const siteError =
    site.trim() && !normalizedSite
      ? "Type a site such as your-org.atlassian.net."
      : undefined;

  // Projects Raise already has on the chosen site, to pick without typing.
  const knownProjects = useMemo(() => {
    const siteId = sitesQuery.data?.find(
      (s) => s.base_url === normalizedSite,
    )?.id;
    if (siteId === undefined) return [];
    return (projectsQuery.data ?? [])
      .filter((p) => p.site_id === siteId)
      .map((p) => p.key);
  }, [sitesQuery.data, projectsQuery.data, normalizedSite]);

  const knownEntitiesError = sitesQuery.isError
    ? getQueryErrorMessage(
        sitesQuery.error,
        "Couldn't load Jira sites already in Raise.",
      )
    : projectsQuery.isError
      ? getQueryErrorMessage(
          projectsQuery.error,
          "Couldn't load Jira projects already in Raise.",
        )
      : null;

  function retryKnownEntities() {
    if (sitesQuery.isError) void sitesQuery.refetch();
    if (projectsQuery.isError) void projectsQuery.refetch();
  }

  const hasJiraToken = (credentialsQuery.data ?? []).some(
    (c) => c.platform === "jira" && c.status === "active",
  );
  const showTokenWarning = credentialsQuery.isSuccess && !hasJiraToken;

  function handleAddProject(key: string, fromSite?: string) {
    if (fromSite) setSite(fromSite);
    setProjects((current) => [...current, key]);
  }

  async function handleCollect() {
    const parameters = buildJiraCollectionParameters(site, projects, {
      issueTypes,
      commits,
      createdFrom,
      createdTo,
      updatedSince,
    });
    await runCollectWithFeedback({
      execute: () =>
        collectMutation.mutateAsync({ platform: "jira", parameters }),
      source: "jira",
      navigate,
    });
  }

  // A plain-language description of what the button will do.
  const types = parseIssueTypes(issueTypes);
  const filters: string[] = [];
  if (createdFrom || createdTo) {
    filters.push(
      `created ${createdFrom ? `from ${createdFrom}` : ""}${createdFrom && createdTo ? " " : ""}${createdTo ? `until ${createdTo}` : ""}`,
    );
  }
  if (updatedSince) filters.push(`updated since ${updatedSince}`);
  const projectCount =
    projects.length === 1 ? "1 project" : `${projects.length} projects`;
  const summary = !normalizedSite
    ? "Choose a Jira site."
    : projects.length === 0
      ? "Add at least one project."
      : `For ${projectCount} on ${normalizedSite.replace("https://", "")}, this will fetch ` +
        `${types.length > 0 ? `${joinList(types)} issues` : "every issue"}` +
        `${filters.length > 0 ? ` ${filters.join(", ")}` : ""}` +
        ` with their comments, changelogs, worklogs, links and sprints` +
        `${commits ? ", and their linked commits" : ""}.`;
  const isReady = Boolean(normalizedSite) && projects.length > 0;

  return (
    <>
      <CollectWrapper>
        <CollectHeader
          title="Jira Collect"
          description="Choose a Jira Cloud site and its projects, then what to collect."
          addButtonText="Add project"
          onAddClick={() => setIsAddModalOpen(true)}
        />

        {!canCollect && currentUser ? (
          <WarningBox
            variant="warning"
            text="Your role (viewer) can read data but not start collections. Ask an admin for the researcher role."
          />
        ) : null}

        <section className="space-y-2">
          <FormInput
            id="jira-collect-site"
            label="Site"
            hint="Your Jira Cloud site. A collection covers one site; pasting a project URL under Add project fills it in."
            placeholder="your-org.atlassian.net"
            list="jira-collect-known-sites"
            value={site}
            onChange={(event) => setSite(event.target.value)}
            error={siteError}
            wrapperClassName="max-w-xl"
          />
          <datalist id="jira-collect-known-sites">
            {(sitesQuery.data ?? []).map((s) => (
              <option key={s.id} value={s.base_url.replace("https://", "")} />
            ))}
          </datalist>
          {sitesQuery.isError ? (
            <InlineErrorAlert
              variant="compact"
              className="max-w-xl"
              message={`${getQueryErrorMessage(
                sitesQuery.error,
                "Couldn't load known Jira sites.",
              )} You can still type a site manually.`}
              onRetry={() => void sitesQuery.refetch()}
              isRetrying={sitesQuery.isFetching}
            />
          ) : null}
        </section>

        <CollectTagsSection
          title="Projects"
          items={projects}
          onRemoveItem={(key) =>
            setProjects((current) => current.filter((p) => p !== key))
          }
          emptyMessage='No projects added yet. Click "Add project" above to get started.'
        />

        <section className="space-y-3">
          <div className="space-y-1">
            <h3 className="text-sm font-semibold text-(--color-secondary)">
              What to collect
            </h3>
            <p className="text-xs text-(--color-secondary-muted)">
              Issues are always collected with their comments, changelogs,
              worklogs, links and sprints. Running a collection again updates
              what changed.
            </p>
          </div>
          <div className="grid gap-3 rounded-lg border border-(--color-secondary-soft) p-3 sm:grid-cols-2">
            <FormInput
              id="jira-collect-issue-types"
              label="Issue types (optional)"
              hint="Comma-separated, e.g. Bug, Story. Empty for every type."
              placeholder="Bug, Story"
              value={issueTypes}
              onChange={(event) => setIssueTypes(event.target.value)}
            />
            <div className="space-y-1 self-end">
              <SelectionButton
                size="sm"
                pressed={commits}
                text="Linked commits (development panel; slower)"
                onPressedChange={setCommits}
              />
              <p className="text-xs text-(--color-secondary-muted)">
                Costs one or more extra requests per issue that has commits.
              </p>
            </div>
          </div>
        </section>

        {showTokenWarning ? (
          <div className="space-y-1">
            <WarningBox
              variant="warning"
              text="There's no working Jira token yet, so the collection would fail."
            />
            <p className="text-xs text-(--color-secondary-muted)">
              {isAdmin ? (
                <>
                  Add one under{" "}
                  <Link
                    to="/credentials?source=jira"
                    className="font-semibold underline"
                  >
                    Credentials
                  </Link>
                  .
                </>
              ) : (
                "Ask an admin to add one under Credentials."
              )}
            </p>
          </div>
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
              Leave it empty to collect every issue.
            </p>
          </div>
          <StartEndDateFilter
            idPrefix="jira-collect-created"
            startDate={createdFrom}
            endDate={createdTo}
            onStartDateChange={setCreatedFrom}
            onEndDateChange={setCreatedTo}
            startLabel="Created from"
            endLabel="Created until"
          />
          <FormDateSelector
            id="jira-collect-updated-since"
            label="Only refresh issues updated since"
            hint="A quick way to update projects you've collected before: only issues changed since this day are fetched again."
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

      <JiraCollectModal
        open={isAddModalOpen}
        site={site}
        projects={projects}
        knownProjects={knownProjects}
        isKnownProjectsLoading={sitesQuery.isPending || projectsQuery.isPending}
        knownProjectsError={knownEntitiesError}
        isRetryingKnownProjects={sitesQuery.isFetching || projectsQuery.isFetching}
        onRetryKnownProjects={retryKnownEntities}
        onClose={() => setIsAddModalOpen(false)}
        onAddProject={handleAddProject}
      />
    </>
  );
}

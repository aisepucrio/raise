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
  useDeleteJiraProjectMutation,
  useDeleteJiraSiteMutation,
  useJiraProjectDataQuery,
  useJiraProjectsQuery,
  useJiraSiteUserCountQuery,
  useJiraSitesQuery,
  useRemoveJiraProjectDataMutation,
  type DataPart,
  type JiraProjectData,
  type JiraProjectRef,
  type JiraProjectRow,
  type JiraSite,
} from "@/data";
import {
  DataPartsTable,
  TypedDeleteModal,
  confirmRemovePart,
  formatCount,
  resolveDestructiveBlockReason,
} from "@/sources/shared/DataManagement";
import { platformLabel } from "@/sources";

// A project's ID in the URL and the Jira dashboard: `<site_id>:<jira_id>`.
function toProjectId({ siteId, jiraId }: JiraProjectRef) {
  return `${siteId}:${jiraId}`;
}

function parseProjectId(value: string | null): JiraProjectRef | null {
  const [site, ...rest] = (value ?? "").split(":");
  const siteId = Number(site);
  const jiraId = rest.join(":");
  return siteId > 0 && jiraId ? { siteId, jiraId } : null;
}

function hostOf(site: { base_url: string }) {
  return site.base_url.replace(/^https:\/\//, "");
}

// The Jira source's entities page (/entities?source=jira): mined projects,
// grouped by site, and what was mined for each (backend architecture.md
// §4.4). Admins remove a project with everything mined for it, one part of
// its data, or a whole site with its projects and users. Links and sprints
// that issues of other projects also have are kept for them.
export default function JiraProjects() {
  const [searchParams, setSearchParams] = useSearchParams();
  const [filter, setFilter] = useState("");
  const [siteToDelete, setSiteToDelete] = useState<JiraSite | null>(null);
  const sitesQuery = useJiraSitesQuery();
  const projectsQuery = useJiraProjectsQuery();

  // The selected project lives in the URL, so it survives reloads.
  const selected = parseProjectId(searchParams.get("project"));
  const selectedId = selected ? toProjectId(selected) : null;
  function select(project: JiraProjectRef | null) {
    setSearchParams(
      (current) => {
        const next = new URLSearchParams(current);
        if (project === null) next.delete("project");
        else next.set("project", toProjectId(project));
        return next;
      },
      { replace: true },
    );
  }

  // Sites with their projects, filtered by host, key or name. A site
  // matching the filter keeps all its projects.
  const allGroups = useMemo(() => {
    const term = filter.trim().toLowerCase();
    const projects = projectsQuery.data ?? [];
    return (sitesQuery.data ?? []).map((site) => {
      const own = projects.filter((p) => p.site_id === site.id);
      const siteMatches = !term || hostOf(site).includes(term);
      const shown = siteMatches
        ? own
        : own.filter(
            (p) =>
              p.key.toLowerCase().includes(term) ||
              p.name.toLowerCase().includes(term),
          );
      return {
        site,
        projects: own,
        shown,
        visible: siteMatches || shown.length > 0,
      };
    });
  }, [sitesQuery.data, projectsQuery.data, filter]);

  const groups = allGroups.filter((group) => group.visible);

  // Both lists are needed: without the projects, every site would look
  // empty. A failed refresh keeps the last lists on screen, but deleting a
  // site needs current site and project lists, since it deletes all of them.
  const hasLists =
    sitesQuery.data !== undefined && projectsQuery.data !== undefined;
  const isPending =
    !hasLists && (sitesQuery.isPending || projectsQuery.isPending);
  const loadError = sitesQuery.error ?? projectsQuery.error;
  const isRefreshingLists = sitesQuery.isFetching || projectsQuery.isFetching;
  const canDeleteSites =
    sitesQuery.isSuccess && projectsQuery.isSuccess && !isRefreshingLists;
  const siteGroup = allGroups.find((g) => g.site.id === siteToDelete?.id);

  function retry() {
    if (sitesQuery.isError) void sitesQuery.refetch();
    if (projectsQuery.isError) void projectsQuery.refetch();
  }

  return (
    <section className="flex min-h-0 flex-col gap-4">
      <div className="grid min-h-0 gap-4 xl:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
        <section className="space-y-2" aria-label="Project list">
          <div className="flex items-end justify-between gap-2">
            <FormInput
              id="jira-projects-filter"
              label="Filter"
              placeholder="Key, name or site"
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
              wrapperClassName="min-w-0 flex-1"
            />
            {hasLists && isRefreshingLists && !loadError ? (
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
                    "Failed to load Jira projects.",
                  )}
                  {hasLists
                    ? " Showing the last loaded list; sites can't be deleted until it reloads."
                    : ""}
                </>
              }
              onRetry={retry}
              isRetrying={sitesQuery.isFetching || projectsQuery.isFetching}
            />
          ) : null}
          <div className="overflow-auto rounded-xl border-2 border-(--color-secondary-soft) p-2">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Project</TableHead>
                  <TableHead>Last collected</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {isPending ? (
                  <TableRow>
                    <TableCell colSpan={2}>
                      <div className="h-12">
                        <Loader />
                      </div>
                    </TableCell>
                  </TableRow>
                ) : null}
                {hasLists && groups.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={2} className="py-6 text-center">
                      {filter
                        ? "No project matches the filter."
                        : "No Jira sites yet. Collections register them."}
                    </TableCell>
                  </TableRow>
                ) : null}
                {!hasLists && !isPending ? (
                  <TableRow>
                    <TableCell
                      colSpan={2}
                      className="py-6 text-center text-(--color-secondary-muted)"
                    >
                      The list couldn't be loaded.
                    </TableCell>
                  </TableRow>
                ) : null}
                {(hasLists ? groups : []).map(({ site, projects, shown }) => (
                  <SiteRows
                    key={site.id}
                    site={site}
                    projectCount={projects.length}
                    projects={shown}
                    selectedId={selectedId}
                    onSelect={(p) => {
                      const ref = { siteId: p.site_id, jiraId: p.jira_id };
                      select(toProjectId(ref) === selectedId ? null : ref);
                    }}
                    canDeleteSite={canDeleteSites}
                    onDeleteSite={() => setSiteToDelete(site)}
                  />
                ))}
              </TableBody>
            </Table>
          </div>
        </section>

        {selected === null ? (
          <p className="self-start rounded-xl border-2 border-dashed border-(--color-secondary-soft) p-6 text-center text-sm text-(--color-secondary-muted)">
            Select a project to see what was collected for it.
          </p>
        ) : (
          <ProjectDetail
            key={selectedId}
            project={selected}
            onDeleted={() => select(null)}
          />
        )}
      </div>

      {siteToDelete ? (
        <DeleteSiteModal
          site={siteToDelete}
          projects={siteGroup?.projects ?? []}
          projectsBlockedReason={
            canDeleteSites && siteGroup
              ? null
              : loadError || !siteGroup
                ? "Close this dialog and reload the site and project lists before deleting."
                : "Refreshing the site's projects…"
          }
          onClose={() => setSiteToDelete(null)}
          onDeleted={() => {
            if (selected?.siteId === siteToDelete.id) select(null);
          }}
        />
      ) : null}
    </section>
  );
}

function SiteRows({
  site,
  projectCount,
  projects,
  selectedId,
  onSelect,
  canDeleteSite,
  onDeleteSite,
}: {
  site: JiraSite;
  projectCount: number;
  projects: JiraProjectRow[];
  selectedId: string | null;
  onSelect: (project: JiraProjectRow) => void;
  canDeleteSite: boolean;
  onDeleteSite: () => void;
}) {
  return (
    <>
      <TableRow className="bg-(--color-secondary-subtle)/50">
        <TableCell colSpan={2}>
          <div className="flex items-center justify-between gap-2">
            <div className="min-w-0">
              <span className="font-semibold wrap-break-word">
                {hostOf(site)}
              </span>
              <span className="block text-xs text-(--color-secondary-muted)">
                {projectCount === 1 ? "1 project" : `${projectCount} projects`}
              </span>
            </div>
            <Button
              fullWidth={false}
              className="w-9 min-h-8.5 shrink-0 px-0 py-0"
              icon={<Trash2 />}
              aria-label={`Delete site ${hostOf(site)}`}
              title={
                canDeleteSite
                  ? "Delete site"
                  : "Available once the project list has loaded"
              }
              disabled={!canDeleteSite}
              onClick={onDeleteSite}
            />
          </div>
        </TableCell>
      </TableRow>
      {projectCount === 0 ? (
        <TableRow>
          <TableCell
            colSpan={2}
            className="pl-6 text-xs text-(--color-secondary-muted)"
          >
            No project collected on this site.
          </TableCell>
        </TableRow>
      ) : null}
      {projects.map((project) => {
        const isSelected =
          `${project.site_id}:${project.jira_id}` === selectedId;
        return (
          <TableRow
            key={project.jira_id}
            aria-selected={isSelected}
            className={
              isSelected ? "bg-(--color-secondary-subtle)" : "cursor-pointer"
            }
            onClick={() => onSelect(project)}
          >
            <TableCell className="max-w-72 pl-6 whitespace-normal wrap-break-word">
              <button
                type="button"
                className="text-left font-semibold underline-offset-2 hover:underline"
                onClick={(event) => {
                  event.stopPropagation();
                  onSelect(project);
                }}
              >
                {project.key}
              </button>
              <span className="block text-xs text-(--color-secondary-muted)">
                {project.name}
              </span>
            </TableCell>
            <TableCell>
              <FormatDateItem value={project.last_mined_at} />
            </TableCell>
          </TableRow>
        );
      })}
    </>
  );
}

function ProjectDetail({
  project,
  onDeleted,
}: {
  project: JiraProjectRef;
  onDeleted: () => void;
}) {
  const dataQuery = useJiraProjectDataQuery(project);
  const removeMutation = useRemoveJiraProjectDataMutation();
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
          "Failed to load the project's data.",
        )}
        onRetry={() => void dataQuery.refetch()}
        isRetrying={dataQuery.isFetching}
      />
    );
  }
  if (!dataQuery.data) return null;

  const { project: info, parts } = dataQuery.data;
  const projectLabel = `${info.key} (${hostOf(info)})`;

  async function handleRemove(part: DataPart) {
    if (destructiveBlockedReason) return;
    const cascadeNote =
      part.key === "issues"
        ? "Removing Jira issues also removes every other collected part of this project (comments, changelog, worklogs, issue links, sprints, and linked commits)."
        : undefined;
    if (
      !confirmRemovePart(
        part,
        projectLabel,
        "issues of other projects",
        cascadeNote,
      )
    ) {
      return;
    }
    try {
      await removeMutation.mutateAsync({ project, key: part.key });
      toast.success(undefined, {
        description: `Removed ${platformLabel(part.platform)} "${part.label}" from ${projectLabel}.`,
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
      aria-label={`Data of ${projectLabel}`}
    >
      {dataQuery.isError ? (
        <InlineErrorAlert
          message={`${getQueryErrorMessage(
            dataQuery.error,
            "Failed to refresh the project's data.",
          )} Showing the last loaded data; destructive actions are disabled until it reloads.`}
          onRetry={() => void dataQuery.refetch()}
          isRetrying={dataQuery.isFetching}
        />
      ) : null}

      <div className="flex flex-wrap items-start justify-between gap-3 rounded-xl border-2 border-(--color-secondary-soft) p-4">
        <div className="min-w-0 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-lg font-bold wrap-break-word">
              {info.key} · {info.name}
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
            href={`${info.base_url}/browse/${encodeURIComponent(info.key)}`}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1 text-sm break-all text-(--color-secondary-muted) hover:underline"
          >
            {hostOf(info)}
            <ExternalLink className="size-3.5 shrink-0" aria-hidden="true" />
          </a>
          <p className="text-xs text-(--color-secondary-muted)">
            First collected <FormatDateItem value={info.first_mined_at} />
          </p>
        </div>
        <Button
          fullWidth={false}
          text="Delete project"
          icon={<Trash2 />}
          title={destructiveBlockedReason ?? "Delete project"}
          disabled={
            removeMutation.isPending || Boolean(destructiveBlockedReason)
          }
          onClick={() => setIsDeleteOpen(true)}
        />
      </div>

      <DataPartsTable
        parts={parts}
        entityName={projectLabel}
        sharedTitle="Also had by issues of other projects; removing keeps them for those"
        isRemovePending={removeMutation.isPending}
        removeDisabledReason={destructiveBlockedReason}
        onRemove={(part) => void handleRemove(part)}
      />
      <p className="text-xs text-(--color-secondary-muted)">
        Jira users belong to the site, not to one project, so they aren't listed
        here; deleting the site removes them. Data can't be removed while a
        collection on the site is running.
      </p>

      <DeleteProjectModal
        open={isDeleteOpen}
        data={dataQuery.data}
        blockedReason={destructiveBlockedReason}
        onClose={() => setIsDeleteOpen(false)}
        onDeleted={onDeleted}
      />
    </section>
  );
}

function DeleteProjectModal({
  open,
  data,
  blockedReason,
  onClose,
  onDeleted,
}: {
  open: boolean;
  data: JiraProjectData;
  blockedReason: string | null;
  onClose: () => void;
  onDeleted: () => void;
}) {
  const deleteMutation = useDeleteJiraProjectMutation();
  const { project, parts } = data;
  const collected = parts.filter((p) => p.item_count > 0);

  function close() {
    deleteMutation.reset();
    onClose();
  }

  async function handleConfirm() {
    await deleteMutation.mutateAsync({
      siteId: project.site_id,
      jiraId: project.jira_id,
    });
    toast.success(undefined, {
      description: `Deleted ${project.key} and its data.`,
    });
    close();
    onDeleted();
  }

  return (
    <TypedDeleteModal
      open={open}
      title="Delete project"
      subtitle={`${project.key} · ${project.name} (${hostOf(project)})`}
      warning={
        collected.length > 0
          ? `This deletes ${project.key} (${hostOf(project)}) and everything collected for it: ${collected
              .map(
                (p) =>
                  `${platformLabel(p.platform)} ${p.label} (${formatCount(p.item_count)})`,
              )
              .join(
                ", ",
              )}. Links and sprints that issues of other projects also have are kept for them, and users stay with the site. It can't be undone.`
          : `Nothing but the project's details was collected for ${project.key} (${hostOf(project)}). Deleting it removes them. It can't be undone.`
      }
      blockedReason={blockedReason}
      confirmValue={project.key}
      inputId="delete-jira-project-confirm"
      submitText="Delete project"
      isPending={deleteMutation.isPending}
      error={
        deleteMutation.isError
          ? getQueryErrorMessage(
              deleteMutation.error,
              "Couldn't delete the project.",
            )
          : null
      }
      onConfirm={handleConfirm}
      onClose={close}
    />
  );
}

function DeleteSiteModal({
  site,
  projects,
  projectsBlockedReason,
  onClose,
  onDeleted,
}: {
  site: JiraSite;
  projects: JiraProjectRow[];
  // Set while the project list isn't current; deleting is then refused,
  // since the dialog couldn't say what would be deleted.
  projectsBlockedReason: string | null;
  onClose: () => void;
  onDeleted: () => void;
}) {
  const deleteMutation = useDeleteJiraSiteMutation();
  const usersQuery = useJiraSiteUserCountQuery(site.id);
  const host = hostOf(site);

  function close() {
    deleteMutation.reset();
    onClose();
  }

  async function handleConfirm() {
    await deleteMutation.mutateAsync(site.id);
    toast.success(undefined, { description: `Deleted ${host} and its data.` });
    close();
    onDeleted();
  }

  const users = usersQuery.isError
    ? "all of its users (user count unavailable)"
    : usersQuery.isFetching || usersQuery.data === undefined
      ? "all of its users (loading count…)"
      : usersQuery.data === 1
        ? "1 user"
        : `${formatCount(usersQuery.data)} users`;
  const projectList =
    projects.length === 0
      ? "no projects"
      : `${projects.length === 1 ? "1 project" : `${projects.length} projects`} (${projects
          .map((p) => p.key)
          .join(", ")})`;

  return (
    <TypedDeleteModal
      open
      title="Delete site"
      subtitle={site.base_url}
      warning={`This deletes the site with ${projectList}, everything collected for them, and ${users}. It can't be undone.`}
      blockedReason={projectsBlockedReason}
      confirmValue={host}
      inputId="delete-jira-site-confirm"
      submitText="Delete site"
      isPending={deleteMutation.isPending}
      error={
        deleteMutation.isError
          ? getQueryErrorMessage(
              deleteMutation.error,
              "Couldn't delete the site.",
            )
          : null
      }
      onConfirm={handleConfirm}
      onClose={close}
    />
  );
}

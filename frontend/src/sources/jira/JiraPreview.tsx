import type { ComponentType } from "react";

import type { SectionPreviewIdBySource } from "@/sources";
import {
  DatasetPreview,
  type DatasetEntityFilter,
} from "@/sources/shared/DatasetPreview";

type JiraPreviewSection = {
  dataset: string;
  // Plural noun for the pagination footer and messages.
  itemsLabel: string;
  // The dashboard's date range covers the time column: it spans the
  // issues' creation times only.
  dateBounds?: true;
};

// Every Jira dataset (backend architecture.md §4.4, §9.2); the section ID
// is the dataset's name.
const sections: Record<SectionPreviewIdBySource["jira"], JiraPreviewSection> = {
  projects: { dataset: "projects", itemsLabel: "projects" },
  issues: { dataset: "issues", itemsLabel: "issues", dateBounds: true },
  comments: { dataset: "comments", itemsLabel: "comments" },
  changelog: { dataset: "changelog", itemsLabel: "changed fields" },
  worklogs: { dataset: "worklogs", itemsLabel: "worklogs" },
  links: { dataset: "links", itemsLabel: "links" },
  sprints: { dataset: "sprints", itemsLabel: "sprints" },
  "issue-sprints": { dataset: "issue-sprints", itemsLabel: "memberships" },
  "issue-commits": { dataset: "issue-commits", itemsLabel: "commits" },
  users: { dataset: "users", itemsLabel: "users" },
  sites: { dataset: "sites", itemsLabel: "sites" },
};

// Datasets of rows that belong to an issue (or are issues) carry their
// project's `project_jira_id`; with `site_id`, it selects the project the
// Jira dashboard identifies as `<site_id>:<jira_id>`.
const projectFilter: DatasetEntityFilter = {
  label: "Project",
  allOptionLabel: "All projects",
  appliesTo: (columns) =>
    columns.has("project_jira_id") && columns.has("site_id"),
  toColumns: (id) => {
    const [siteId, ...rest] = id.split(":");
    return { site_id: siteId, project_jira_id: rest.join(":") };
  },
};

function sectionComponent(
  id: string,
  { dataset, itemsLabel, dateBounds }: JiraPreviewSection,
): ComponentType {
  // One component per section, so switching sections remounts the preview
  // with fresh filters, sort and cursors.
  function JiraPreviewSection() {
    return (
      <DatasetPreview
        idPrefix={`jira-preview-${id}`}
        platform="jira"
        dataset={dataset}
        entityFilter={projectFilter}
        dateBoundsFromDashboard={dateBounds}
        itemsLabel={itemsLabel}
        emptyStateMessage={`No ${itemsLabel} found for the selected filters.`}
        loadErrorMessage={`Failed to load ${itemsLabel}.`}
      />
    );
  }
  JiraPreviewSection.displayName = `JiraPreview(${id})`;
  return JiraPreviewSection;
}

export const jiraPreviewModules = Object.fromEntries(
  Object.entries(sections).map(([id, section]) => [
    id,
    sectionComponent(id, section),
  ]),
) as Record<SectionPreviewIdBySource["jira"], ComponentType>;

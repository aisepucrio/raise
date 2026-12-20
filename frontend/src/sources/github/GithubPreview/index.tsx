import type { ComponentType } from "react";

import type { SectionPreviewIdBySource } from "@/sources";
import {
  DatasetPreview,
  type DatasetEntityFilter,
} from "@/sources/shared/DatasetPreview";

type GithubPreviewSection = {
  // The API dataset behind the section: `git` for the repository's own
  // history, `github` for what GitHub adds.
  platform: "git" | "github";
  dataset: string;
  // Plural noun for the pagination footer and messages.
  itemsLabel: string;
  // The dashboard's date range covers the time column: git's spans commit
  // authoring times, GitHub's the creation of issues (pull requests
  // included) and releases.
  dateBounds?: true;
};

// Every git and GitHub dataset (backend README, Previews and exports).
const sections: Record<
  SectionPreviewIdBySource["github"],
  GithubPreviewSection
> = {
  repositories: {
    platform: "git",
    dataset: "repositories",
    itemsLabel: "repositories",
  },
  commits: {
    platform: "git",
    dataset: "commits",
    itemsLabel: "commits",
    dateBounds: true,
  },
  "commit-files": {
    platform: "git",
    dataset: "commit-files",
    itemsLabel: "files",
    dateBounds: true,
  },
  "commit-diffs": {
    platform: "git",
    dataset: "commit-diffs",
    itemsLabel: "diffs",
    dateBounds: true,
  },
  refs: { platform: "git", dataset: "refs", itemsLabel: "branches and tags" },
  "github-repositories": {
    platform: "github",
    dataset: "repositories",
    itemsLabel: "repositories",
  },
  issues: {
    platform: "github",
    dataset: "issues",
    itemsLabel: "issues",
    dateBounds: true,
  },
  "issue-comments": {
    platform: "github",
    dataset: "issue-comments",
    itemsLabel: "comments",
  },
  "issue-events": {
    platform: "github",
    dataset: "issue-events",
    itemsLabel: "events",
  },
  "pull-requests": {
    platform: "github",
    dataset: "pull-requests",
    itemsLabel: "pull requests",
    dateBounds: true,
  },
  "pull-request-commits": {
    platform: "github",
    dataset: "pull-request-commits",
    itemsLabel: "commits",
  },
  "pull-request-reviews": {
    platform: "github",
    dataset: "pull-request-reviews",
    itemsLabel: "reviews",
  },
  "pull-request-review-comments": {
    platform: "github",
    dataset: "pull-request-review-comments",
    itemsLabel: "review comments",
  },
  "github-commits": {
    platform: "github",
    dataset: "commits",
    itemsLabel: "commits",
  },
  releases: {
    platform: "github",
    dataset: "releases",
    itemsLabel: "releases",
    dateBounds: true,
  },
  "release-assets": {
    platform: "github",
    dataset: "release-assets",
    itemsLabel: "assets",
  },
  users: { platform: "github", dataset: "users", itemsLabel: "users" },
};

// git and GitHub datasets with a `repository_id` column can be scoped to a
// repository, by the ID their dashboards list.
const repositoryFilter: DatasetEntityFilter = {
  label: "Repository",
  allOptionLabel: "All repositories",
  appliesTo: (columns) => columns.has("repository_id"),
  toColumns: (id) => ({ repository_id: id }),
};

function sectionComponent(
  id: string,
  { platform, dataset, itemsLabel, dateBounds }: GithubPreviewSection,
): ComponentType {
  // One component per section, so switching sections remounts the preview
  // with fresh filters, sort and cursors.
  function GithubPreviewSection() {
    return (
      <DatasetPreview
        idPrefix={`github-preview-${id}`}
        platform={platform}
        dataset={dataset}
        entityFilter={repositoryFilter}
        dateBoundsFromDashboard={dateBounds}
        itemsLabel={itemsLabel}
        emptyStateMessage={`No ${itemsLabel} found for the selected filters.`}
        loadErrorMessage={`Failed to load ${itemsLabel}.`}
      />
    );
  }
  GithubPreviewSection.displayName = `GithubPreview(${id})`;
  return GithubPreviewSection;
}

export const githubPreviewModules = Object.fromEntries(
  Object.entries(sections).map(([id, section]) => [
    id,
    sectionComponent(id, section),
  ]),
) as Record<SectionPreviewIdBySource["github"], ComponentType>;

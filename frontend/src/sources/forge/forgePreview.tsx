import { useMemo, type ComponentType } from "react";

import type { SectionPreviewIdBySource } from "@/sources";
import {
  DatasetPreview,
  type DatasetEntityFilter,
} from "@/sources/shared/DatasetPreview";
import type { ForgeId } from "./forges";
import { useForgeHosts } from "./useForgeHosts";

type ForgePreviewSection = {
  // The API dataset behind the section: `git` for the repository's own
  // history, the forge (the default) for what it adds.
  platform?: "git";
  dataset: string;
  // Plural noun for the pagination footer and messages.
  itemsLabel: string;
  // The dashboard's date range covers the time column: git's spans commit
  // authoring times, a forge's the creation of issues, pull or merge requests
  // and releases.
  dateBounds?: true;
};

type GitSectionId =
  "repositories" | "commits" | "commit-files" | "commit-diffs" | "refs";

// Every git dataset, on the screens of every forge.
const gitSections: Record<GitSectionId, ForgePreviewSection> = {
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
};

// Every dataset of each forge (backend README, Previews and exports).
const forgeSections: {
  [F in ForgeId]: Record<
    Exclude<SectionPreviewIdBySource[F], GitSectionId>,
    ForgePreviewSection
  >;
} = {
  github: {
    "github-repositories": {
      dataset: "repositories",
      itemsLabel: "repositories",
    },
    issues: {
      dataset: "issues",
      itemsLabel: "issues",
      dateBounds: true,
    },
    "issue-comments": {
      dataset: "issue-comments",
      itemsLabel: "comments",
    },
    "issue-events": {
      dataset: "issue-events",
      itemsLabel: "events",
    },
    "pull-requests": {
      dataset: "pull-requests",
      itemsLabel: "pull requests",
      dateBounds: true,
    },
    "pull-request-commits": {
      dataset: "pull-request-commits",
      itemsLabel: "commits",
    },
    "pull-request-reviews": {
      dataset: "pull-request-reviews",
      itemsLabel: "reviews",
    },
    "pull-request-review-comments": {
      dataset: "pull-request-review-comments",
      itemsLabel: "review comments",
    },
    "github-commits": {
      dataset: "commits",
      itemsLabel: "commits",
    },
    releases: {
      dataset: "releases",
      itemsLabel: "releases",
      dateBounds: true,
    },
    "release-assets": {
      dataset: "release-assets",
      itemsLabel: "assets",
    },
    users: { dataset: "users", itemsLabel: "users" },
  },
  gitlab: {
    "gitlab-projects": { dataset: "projects", itemsLabel: "projects" },
    issues: { dataset: "issues", itemsLabel: "issues", dateBounds: true },
    comments: { dataset: "comments", itemsLabel: "comments" },
    "system-notes": { dataset: "system-notes", itemsLabel: "system notes" },
    "merge-requests": {
      dataset: "merge-requests",
      itemsLabel: "merge requests",
      dateBounds: true,
    },
    "merge-request-commits": {
      dataset: "merge-request-commits",
      itemsLabel: "commits",
    },
    users: { dataset: "users", itemsLabel: "users" },
  },
};

// git and forge datasets with a `repository_id` column can be scoped to a
// repository, by the ID their dashboards list.
const repositoryFilter: DatasetEntityFilter = {
  label: "Repository",
  allOptionLabel: "All repositories",
  appliesTo: (columns) => columns.has("repository_id"),
  toColumns: (id) => ({ repository_id: id }),
};

function sectionComponent(
  forge: ForgeId,
  id: string,
  { platform, dataset, itemsLabel, dateBounds }: ForgePreviewSection,
): ComponentType {
  // One component per section, so switching sections remounts the preview
  // with fresh filters, sort and cursors.
  function ForgePreviewSection() {
    // git holds every forge's repositories: show only this one's.
    const hosts = useForgeHosts()[forge];
    const scope = useMemo(
      () =>
        platform === "git"
          ? { entity: forge, columns: { host: [...hosts] } }
          : undefined,
      [hosts],
    );
    return (
      <DatasetPreview
        idPrefix={`${forge}-preview-${id}`}
        platform={platform ?? forge}
        dataset={dataset}
        entityFilter={repositoryFilter}
        scope={scope}
        dateBoundsFromDashboard={dateBounds}
        itemsLabel={itemsLabel}
        emptyStateMessage={`No ${itemsLabel} found for the selected filters.`}
        loadErrorMessage={`Failed to load ${itemsLabel}.`}
      />
    );
  }
  ForgePreviewSection.displayName = `ForgePreview(${forge}, ${id})`;
  return ForgePreviewSection;
}

export function forgePreviewModules<F extends ForgeId>(forge: F) {
  const sections: Record<string, ForgePreviewSection> = {
    ...gitSections,
    ...forgeSections[forge],
  };
  return Object.fromEntries(
    Object.entries(sections).map(([id, section]) => [
      id,
      sectionComponent(forge, id, section),
    ]),
  ) as Record<SectionPreviewIdBySource[F], ComponentType>;
}

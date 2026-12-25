import type { PlatformId } from "@/data";

// Sources available in the application.
export const sourceIds = ["github", "gitlab", "jira", "stackoverflow"] as const;

// Sections of preview available for each source, in the order of the sidebar.
// GitHub's and GitLab's are every dataset of git and of their own platform
// (backend architecture.md §9.2), grouped by platform
// (sectionPreviewGroupsBySource); Jira's and Stack Overflow's are every
// dataset of their platform.
export const sectionPreviewIdsBySource = {
  github: [
    "repositories",
    "commits",
    "commit-files",
    "commit-diffs",
    "refs",
    "github-repositories",
    "issues",
    "issue-comments",
    "issue-events",
    "pull-requests",
    "pull-request-commits",
    "pull-request-reviews",
    "pull-request-review-comments",
    "github-commits",
    "releases",
    "release-assets",
    "users",
  ],
  gitlab: [
    "repositories",
    "commits",
    "commit-files",
    "commit-diffs",
    "refs",
    "gitlab-projects",
    "issues",
    "merge-requests",
    "merge-request-commits",
    "comments",
    "system-notes",
    "users",
  ],
  jira: [
    "projects",
    "issues",
    "comments",
    "changelog",
    "worklogs",
    "links",
    "sprints",
    "issue-sprints",
    "issue-commits",
    "users",
    "sites",
  ],
  stackoverflow: ["questions", "answers", "comments", "tags", "users"],
} as const satisfies Record<SourceId, readonly string[]>;

// Type representing source IDs.
export type SourceId = (typeof sourceIds)[number];

// Type representing preview-section IDs for each source.
export type SectionPreviewIdBySource = {
  [S in SourceId]: (typeof sectionPreviewIdsBySource)[S][number];
};

// Labels for each source, used in the UI.
export const sourceLabels: Record<SourceId, string> = {
  github: "GitHub",
  gitlab: "GitLab",
  jira: "Jira",
  stackoverflow: "Stack Overflow",
};

// Labels for each backend platform, for data that names its platform (credentials,
// data parts). A source can read several platforms (GitHub: git and github).
export const platformLabels: Record<PlatformId, string> = {
  git: "Git",
  github: "GitHub",
  gitlab: "GitLab",
  jira: "Jira",
  stackoverflow: "Stack Overflow",
};

export function platformLabel(platform: string) {
  return platformLabels[platform as PlatformId] ?? platform;
}

// Labels for each source preview section, used in the UI.
export const sectionPreviewLabelsBySource: {
  [S in SourceId]: Record<SectionPreviewIdBySource[S], string>;
} = {
  github: {
    repositories: "Repositories",
    commits: "Commits",
    "commit-files": "Commit files",
    "commit-diffs": "Commit diffs",
    refs: "Branches and tags",
    "github-repositories": "Repository details",
    issues: "Issues",
    "issue-comments": "Issue comments",
    "issue-events": "Timeline events",
    "pull-requests": "Pull requests",
    "pull-request-commits": "PR commits",
    "pull-request-reviews": "PR reviews",
    "pull-request-review-comments": "PR review comments",
    "github-commits": "Commit authors and PR links",
    releases: "Releases",
    "release-assets": "Release assets",
    users: "Users",
  },
  gitlab: {
    repositories: "Repositories",
    commits: "Commits",
    "commit-files": "Commit files",
    "commit-diffs": "Commit diffs",
    refs: "Branches and tags",
    "gitlab-projects": "Project details",
    issues: "Issues",
    "merge-requests": "Merge requests",
    "merge-request-commits": "MR commits",
    comments: "Comments",
    "system-notes": "System notes",
    users: "Users",
  },
  jira: {
    projects: "Projects",
    issues: "Issues",
    comments: "Comments",
    changelog: "Changelog",
    worklogs: "Worklogs",
    links: "Issue links",
    sprints: "Sprints",
    "issue-sprints": "Issue sprints",
    "issue-commits": "Linked commits",
    users: "Users",
    sites: "Sites",
  },
  stackoverflow: {
    questions: "Questions",
    answers: "Answers",
    comments: "Comments",
    tags: "Tags",
    users: "Users",
  },
};

// Preview sections the sidebar folds under "Show N more" until asked: the
// detail tables most analyses don't start from. The rest are always shown.
export const foldedSectionPreviewIdsBySource: {
  [S in SourceId]?: readonly SectionPreviewIdBySource[S][];
} = {
  github: [
    "repositories",
    "commit-files",
    "commit-diffs",
    "refs",
    "issue-comments",
    "issue-events",
    "pull-request-commits",
    "pull-request-reviews",
    "pull-request-review-comments",
    "github-commits",
    "release-assets",
  ],
  gitlab: [
    "repositories",
    "commit-files",
    "commit-diffs",
    "refs",
    "merge-request-commits",
    "system-notes",
  ],
  jira: ["issue-sprints", "issue-commits", "sites"],
};

export function isSectionPreviewFolded<S extends SourceId>(
  source: S,
  section: SectionPreviewIdBySource[S],
) {
  const folded = foldedSectionPreviewIdsBySource[source] as
    readonly string[] | undefined;
  return folded?.includes(section) ?? false;
}

// Headings that group a source's preview sections in the sidebar: a section
// starts a group when its heading differs from the previous section's.
export const sectionPreviewGroupsBySource: {
  [S in SourceId]?: Record<SectionPreviewIdBySource[S], string>;
} = {
  github: {
    repositories: "Git",
    commits: "Git",
    "commit-files": "Git",
    "commit-diffs": "Git",
    refs: "Git",
    "github-repositories": "GitHub",
    issues: "GitHub",
    "issue-comments": "GitHub",
    "issue-events": "GitHub",
    "pull-requests": "GitHub",
    "pull-request-commits": "GitHub",
    "pull-request-reviews": "GitHub",
    "pull-request-review-comments": "GitHub",
    "github-commits": "GitHub",
    releases: "GitHub",
    "release-assets": "GitHub",
    users: "GitHub",
  },
  gitlab: {
    repositories: "Git",
    commits: "Git",
    "commit-files": "Git",
    "commit-diffs": "Git",
    refs: "Git",
    "gitlab-projects": "GitLab",
    issues: "GitLab",
    "merge-requests": "GitLab",
    "merge-request-commits": "GitLab",
    comments: "GitLab",
    "system-notes": "GitLab",
    users: "GitLab",
  },
};

// What each source mines from, as named on that platform. The Platform group
// of the sidebar lists them under this name (/entities), where admins see
// what was collected for each and remove it.
export const sourceEntityLabels: Record<
  SourceId,
  { title: string; description: string }
> = {
  github: {
    title: "Repositories",
    description:
      "Every registered GitHub repository and what was collected for it. Remove a repository with its data, or only part of it.",
  },
  gitlab: {
    title: "Repositories",
    description:
      "Every registered GitLab repository and what was collected for it. Remove a repository with its data, or only part of it.",
  },
  jira: {
    title: "Projects",
    description:
      "Every collected Jira project, by site, and what was collected for it. Remove a project or a whole site with its data, or only part of a project's data.",
  },
  stackoverflow: {
    title: "Tags",
    description:
      "Every collected Stack Overflow tag and what was collected for it. Remove a tag with its data, or only part of it.",
  },
};

// Default source used when the application starts.
export const defaultSourceId: SourceId = sourceIds[0];

// Default preview section for each source, used when no section is specified (for example when switching source).
export const defaultSectionPreviewIdBySource: {
  [S in SourceId]: SectionPreviewIdBySource[S];
} = {
  github: "issues",
  gitlab: "issues",
  jira: "issues",
  stackoverflow: "questions",
};

// maps id and label. useful for dropdowns and forms.
export const sourceOptions = sourceIds.map((id) => ({
  id,
  label: sourceLabels[id],
}));

// maps id, label and sidebar group for sections of preview of each source.
// useful for dropdowns and forms.
export const sectionPreviewOptionsBySource = Object.fromEntries(
  sourceIds.map((source) => {
    const groups = sectionPreviewGroupsBySource[source] as
      Record<string, string> | undefined;
    const labels = sectionPreviewLabelsBySource[source] as Record<
      string,
      string
    >;
    return [
      source,
      (sectionPreviewIdsBySource[source] as readonly string[]).map((id) => ({
        id,
        label: labels[id],
        group: groups?.[id],
      })),
    ];
  }),
  // Object.fromEntries loses the per-source key types the maps above check.
) as unknown as {
  [S in SourceId]: readonly {
    id: SectionPreviewIdBySource[S];
    label: string;
    group?: string;
  }[];
};

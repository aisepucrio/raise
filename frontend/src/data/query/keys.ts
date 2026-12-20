// Query keys are the identity of each query in the React Query cache.
// They are used to:
// - separate caches by screen/filters/pagination
// - avoid collisions between different queries
// - allow prefix-based invalidation/refetch (for example: ["collections"])
//
// Without a centralized definition, the code still works, but it becomes
// easier to make mistakes (for example: "date-range" vs "dateRange",
// "job" vs "jobs").

export const queryKeys = {
  auth: {
    me: () => ["auth", "me"] as const,
  },
  users: {
    all: ["users"] as const,
  },
  // Everything mined, under one prefix (`mined.all`) that is invalidated
  // when a collection settles or data is removed, so no list of platforms
  // has to be kept in step. Backend platform data is keyed by platform rather
  // than frontend source: the GitHub screens read both `git` and `github`.
  mined: { all: ["mined"] as const },
  dashboard: {
    all: ["mined", "dashboard"] as const,
    cards: (platform: string, params?: unknown) =>
      ["mined", "dashboard", platform, "cards", params ?? null] as const,
    graph: (platform: string, params?: unknown) =>
      ["mined", "dashboard", platform, "graph", params ?? null] as const,
    dateRange: (platform: string, params?: unknown) =>
      ["mined", "dashboard", platform, "date-range", params ?? null] as const,
  },
  datasets: {
    all: ["mined", "datasets"] as const,
    catalogue: (platform: string) =>
      ["mined", "datasets", platform, "catalogue"] as const,
    preview: (platform: string, dataset: string, params?: unknown) =>
      [
        "mined",
        "datasets",
        platform,
        "preview",
        dataset,
        params ?? null,
      ] as const,
  },
  collections: {
    // Prefix used to invalidate everything related to collections.
    all: ["collections"] as const,
    list: () => ["collections", "list"] as const,
    errors: (id: number) => ["collections", "errors", id] as const,
  },
  // Platform-specific lists and data-management views of mined data.
  repositories: {
    all: ["mined", "repositories"] as const,
    data: (id: number) => ["mined", "repositories", "data", id] as const,
  },
  jira: {
    all: ["mined", "jira"] as const,
    sites: () => ["mined", "jira", "sites"] as const,
    projects: () => ["mined", "jira", "projects"] as const,
    siteUsers: (siteId: number) =>
      ["mined", "jira", "site-users", siteId] as const,
    projectData: (siteId: number, jiraId: string) =>
      ["mined", "jira", "project-data", siteId, jiraId] as const,
  },
  stackoverflow: {
    all: ["mined", "stackoverflow"] as const,
    tags: () => ["mined", "stackoverflow", "tags"] as const,
    tagData: (tag: string) =>
      ["mined", "stackoverflow", "tag-data", tag] as const,
  },
  platforms: {
    all: ["platforms"] as const,
  },
  credentials: {
    all: ["credentials"] as const,
  },
};

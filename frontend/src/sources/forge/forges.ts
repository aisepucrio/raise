import type {
  ForgeResource,
  GithubResource,
  GitlabResource,
  PlatformId,
} from "@/data";

// The forges: the sources whose data enriches git repositories. They share
// every screen in this folder; what differs between them is declared here, so
// a repository is only ever offered what its own forge has.
export const forgeIds = ["github", "gitlab"] as const;

export type ForgeId = (typeof forgeIds)[number];

export function isForgeId(value: string): value is ForgeId {
  return (forgeIds as readonly string[]).includes(value);
}

export type ForgeResourceOption<R extends ForgeResource = ForgeResource> = {
  id: R;
  // On its button in Collect.
  label: string;
  // In the sentence that says what a collection will do.
  noun: string;
  // Whether the creation window applies to it, and whether `since` (updated
  // since) does (backend README, Mining repositories).
  dated?: true;
  updatable?: true;
};

// A dashboard card, from the forge's own platform or from git's.
export type ForgeCard = {
  platform: ForgeId | "git";
  key: string;
  title: string;
};

export type Forge = {
  id: ForgeId;
  label: string;
  // Hosts assumed until `GET /api/platforms` tells the configured ones.
  defaultHosts: readonly string[];
  // What a repository's path looks like, for inputs and messages.
  pathFormat: string;
  resources: readonly ForgeResourceOption[];
  // Overview cards for one repository, and for all of them.
  repositoryCards: readonly ForgeCard[];
  allCards: readonly ForgeCard[];
};

const commitsCard: ForgeCard = {
  platform: "git",
  key: "commits",
  title: "Commits",
};

const githubResources: readonly ForgeResourceOption<GithubResource>[] = [
  {
    id: "metadata",
    label: "Repository details (stars, languages, …)",
    noun: "repository details",
  },
  {
    id: "issues",
    label: "Issues",
    noun: "issues",
    dated: true,
    updatable: true,
  },
  {
    id: "pull_requests",
    label: "Pull requests",
    noun: "pull requests",
    dated: true,
    updatable: true,
  },
  {
    id: "commits",
    label: "Commit authors and PR links",
    noun: "commit authors and PR links",
  },
  { id: "releases", label: "Releases", noun: "releases", dated: true },
  { id: "users", label: "User profiles", noun: "user profiles" },
];

const gitlabResources: readonly ForgeResourceOption<GitlabResource>[] = [
  {
    id: "metadata",
    label: "Project details (stars, languages, …)",
    noun: "project details",
  },
  {
    id: "issues",
    label: "Issues",
    noun: "issues",
    dated: true,
    updatable: true,
  },
  {
    id: "merge_requests",
    label: "Merge requests",
    noun: "merge requests",
    dated: true,
    updatable: true,
  },
  { id: "users", label: "User profiles", noun: "user profiles" },
];

export const forges: Record<ForgeId, Forge> = {
  github: {
    id: "github",
    label: "GitHub",
    defaultHosts: ["github.com"],
    pathFormat: "owner/repo",
    resources: githubResources,
    repositoryCards: [
      commitsCard,
      { platform: "github", key: "issues", title: "Issues" },
      { platform: "github", key: "pull_requests", title: "Pull requests" },
      { platform: "github", key: "contributors", title: "Contributors" },
      { platform: "github", key: "forks", title: "Forks" },
      { platform: "github", key: "stars", title: "Stars" },
    ],
    allCards: [
      { platform: "github", key: "repositories", title: "Repositories" },
      { platform: "github", key: "issues", title: "Issues" },
      { platform: "github", key: "pull_requests", title: "Pull requests" },
      commitsCard,
      { platform: "github", key: "contributors", title: "Contributors" },
    ],
  },
  gitlab: {
    id: "gitlab",
    label: "GitLab",
    defaultHosts: ["gitlab.com"],
    pathFormat: "group/project",
    resources: gitlabResources,
    repositoryCards: [
      commitsCard,
      { platform: "gitlab", key: "issues", title: "Issues" },
      { platform: "gitlab", key: "merge_requests", title: "Merge requests" },
      { platform: "gitlab", key: "comments", title: "Comments" },
      { platform: "gitlab", key: "forks", title: "Forks" },
      { platform: "gitlab", key: "stars", title: "Stars" },
    ],
    allCards: [
      { platform: "gitlab", key: "repositories", title: "Repositories" },
      { platform: "gitlab", key: "issues", title: "Issues" },
      { platform: "gitlab", key: "merge_requests", title: "Merge requests" },
      commitsCard,
      { platform: "gitlab", key: "comments", title: "Comments" },
    ],
  },
};

// The hosts of each forge, its default first.
export type ForgeHosts = Record<ForgeId, readonly string[]>;

export function resolveForgeHosts(
  platforms:
    readonly { id: PlatformId; hosts?: readonly string[] }[] | undefined,
): ForgeHosts {
  const hostsOf = (id: ForgeId) => {
    const hosts = platforms?.find((p) => p.id === id)?.hosts;
    return hosts?.length ? hosts : forges[id].defaultHosts;
  };
  return { github: hostsOf("github"), gitlab: hostsOf("gitlab") };
}

// The forge whose screens list the repositories of a host. GitHub's, the
// default source, also take those on hosts that belong to no forge, so every
// registered repository can be managed somewhere.
export function forgeOfHost(host: string, hosts: ForgeHosts): ForgeId {
  return forgeIds.find((id) => hosts[id].includes(host)) ?? "github";
}

// "a", "a and b", "a, b and c".
export function joinList(items: readonly string[]) {
  if (items.length <= 1) return items.join("");
  return `${items.slice(0, -1).join(", ")} and ${items[items.length - 1]}`;
}

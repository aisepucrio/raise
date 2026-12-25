import { forgeIds, type ForgeHosts, type ForgeId } from "./forges";

// A repository on a forge: `https://${host}/${path}`.
export type RepositoryRef = {
  forge: ForgeId;
  host: string;
  path: string;
};

export function repositoryUrl({ host, path }: RepositoryRef) {
  return `https://${host}/${path}`;
}

// The path alone on the forge's default host, "host/path" elsewhere.
export function repositoryLabel(ref: RepositoryRef, hosts: ForgeHosts) {
  return ref.host === hosts[ref.forge][0]
    ? ref.path
    : `${ref.host}/${ref.path}`;
}

// Hosts and paths are case-insensitive on both forges.
export function isSameRepository(a: RepositoryRef, b: RepositoryRef) {
  return repositoryUrl(a).toLowerCase() === repositoryUrl(b).toLowerCase();
}

const GITHUB_OWNER_RE = /^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$/;
const GITHUB_REPO_RE = /^[A-Za-z0-9._-]+$/;
const GITLAB_SEGMENT_RE = /^[A-Za-z0-9_][A-Za-z0-9_.-]*$/;

// Top-level GitLab routes, which can't be groups.
const GITLAB_ROUTES = new Set([
  "-",
  "admin",
  "api",
  "dashboard",
  "explore",
  "groups",
  "help",
  "users",
]);

// owner/repo; whatever follows is a page of the repository.
function githubPath(segments: string[]): string | null {
  if (segments.length < 2) return null;
  const owner = segments[0];
  const repo = segments[1].replace(/\.git$/i, "");
  if (repo === "." || repo === "..") return null;
  return GITHUB_OWNER_RE.test(owner) && GITHUB_REPO_RE.test(repo)
    ? `${owner}/${repo}`
    : null;
}

// group(/subgroup…)/project; its pages follow "/-/".
function gitlabPath(segments: string[]): string | null {
  const page = segments.indexOf("-");
  const path = page === -1 ? [...segments] : segments.slice(0, page);
  if (path.length < 2 || GITLAB_ROUTES.has(path[0].toLowerCase())) return null;
  path.push(path.pop()!.replace(/\.git$/i, ""));
  return path.every((segment) => GITLAB_SEGMENT_RE.test(segment))
    ? path.join("/")
    : null;
}

const pathParsers: Record<ForgeId, (segments: string[]) => string | null> = {
  github: githubPath,
  gitlab: gitlabPath,
};

function refOnHost(
  rawHost: string,
  rawPath: string,
  hosts: ForgeHosts,
): RepositoryRef | null {
  const lower = rawHost.toLowerCase();
  for (const host of [lower, lower.replace(/^www\./, "")]) {
    const forge = forgeIds.find((id) => hosts[id].includes(host));
    if (!forge) continue;
    const path = pathParsers[forge](rawPath.split("/").filter(Boolean));
    return path ? { forge, host, path } : null;
  }
  return null;
}

/**
 * Finds the repository of a URL on any forge: HTTPS/HTTP repository URLs and
 * links to its pages (issues, merge requests, files), SSH/SCP clone URLs, and
 * URLs without a scheme. The host decides the forge. Returns null for other
 * hosts, including lookalikes (notgithub.com) and subdomains
 * (gist.github.com).
 */
export function parseRepositoryUrl(
  input: string,
  hosts: ForgeHosts,
): RepositoryRef | null {
  const trimmed = input.trim();

  // SCP-style SSH clone URL: git@github.com:owner/repo(.git)
  const scp = trimmed.match(/^git@([^:/\s]+):(.+)$/i);
  if (scp) return refOnHost(scp[1], scp[2], hosts);

  const hasScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(trimmed);
  // Without a scheme, a first segment with a dot is a host. GitHub owners
  // can't have one; a GitLab group with one needs its full URL.
  if (!hasScheme && !/^[^/\s:@]+\.[^/\s:@]+\//.test(trimmed)) return null;

  try {
    const url = new URL(hasScheme ? trimmed : `https://${trimmed}`);
    if (!["http:", "https:", "ssh:"].includes(url.protocol)) return null;
    return refOnHost(
      url.protocol === "ssh:" ? url.hostname : url.host,
      url.pathname,
      hosts,
    );
  } catch {
    return null;
  }
}

/**
 * Parses what is typed in Collect: a URL on any forge (parseRepositoryUrl),
 * or a bare path (owner/repo, group/subgroup/project), taken as one of
 * `forge` on its default host. What looks like a URL or a host never falls
 * back to being a path.
 */
export function parseRepositoryInput(
  input: string,
  forge: ForgeId,
  hosts: ForgeHosts,
): RepositoryRef | null {
  const trimmed = input.trim();
  const fromUrl = parseRepositoryUrl(trimmed, hosts);
  if (fromUrl) return fromUrl;

  if (/[:@\s]/.test(trimmed) || trimmed.startsWith("/")) return null;
  const segments = trimmed.replace(/\/+$/, "").split("/");
  if (segments[0].includes(".") || segments.includes("")) return null;
  if (forge === "github" && segments.length !== 2) return null;
  const path = pathParsers[forge](segments);
  return path ? { forge, host: hosts[forge][0], path } : null;
}
